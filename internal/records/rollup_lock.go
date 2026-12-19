package records

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"

	"salescompel/internal/fieldtype"
	"salescompel/internal/recordid"
)

// This file holds the only code that takes roll-up locks. The order is the
// object's level (a master is always above its details), then the plan's "Lock
// order": the string Object.TableSQL(), then the record id, both in byte order
// (sort.Strings). The level keeps one order for saves that also lock the
// masters of a master (Plan 73). Ids are mixed case and a plain ORDER BY id
// follows the database collation, so every statement here orders by
// id COLLATE "C", which is byte order.

// masterRef is one master record: its object, its id and its object's level.
type masterRef struct {
	Object Object
	ID     string
	level  int
}

// masterLevel is the length of the longest chain of masters above o, through
// its master-detail fields and the foreign keys of the roll-ups over it: 0 for
// an object without a master.
func masterLevel(p Principal, o Object) int { return levelBelow(p, o, nil) }

func levelBelow(p Principal, o Object, below []string) int {
	level := 0
	above := func(name string) {
		// A chain never comes back to an object; a catalog where it did must
		// still give an answer.
		if name == o.Name || slices.Contains(below, name) {
			return
		}
		if master, err := p.Catalog.Object(name); err == nil {
			level = max(level, 1+levelBelow(p, master, append(slices.Clone(below), o.Name)))
		}
	}
	for _, f := range o.Fields {
		if f.Kind() == fieldtype.MasterDetail {
			for _, name := range f.ReferenceTo {
				above(name)
			}
		}
	}
	for _, r := range p.Catalog.RollupsOver(o.Name) {
		above(r.Master)
	}
	return level
}

// sortedMasters orders masters by level, the string Object.TableSQL(), then
// id, in byte order, and drops empty and duplicate ids. Keys are object names in
// any case, resolved through p.Catalog. Each id is normalized to its stored
// 18-character form with the object's prefix; an id that is not one fails,
// so no master is ever left unlocked by its spelling.
func sortedMasters(p Principal, masters map[string][]string) ([]masterRef, error) {
	if len(masters) == 0 {
		return nil, nil
	}
	if p.Catalog == nil {
		return nil, errors.New("roll-up masters need the tenant catalog")
	}
	seen := map[[2]string]bool{}
	var out []masterRef
	for name, ids := range masters {
		o, err := p.Catalog.Object(name)
		if err != nil {
			return nil, fmt.Errorf("roll-up master object %q: %w", name, err)
		}
		table, level := o.TableSQL(), masterLevel(p, o)
		for _, id := range ids {
			if id == "" {
				continue
			}
			if id, err = recordid.Normalize(o.Prefix, id); err != nil {
				return nil, fmt.Errorf("roll-up master id of %s: %w", o.Name, err)
			}
			key := [2]string{table, id}
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, masterRef{o, id, level})
		}
	}
	sortMasterRefs(out)
	return out, nil
}

// sortMasterRefs sorts refs in lock order.
func sortMasterRefs(refs []masterRef) {
	sort.Slice(refs, func(i, j int) bool { return lockBefore(refs[i], refs[j]) })
}

// lockBefore reports whether a comes before b in lock order.
func lockBefore(a, b masterRef) bool {
	if a.level != b.level {
		return a.level < b.level
	}
	ta, tb := a.Object.TableSQL(), b.Object.TableSQL()
	if ta != tb {
		return ta < tb
	}
	return a.ID < b.ID
}

// rollupLockTrace sees each statement lockRollupMasters issues; only tests set it.
var rollupLockTrace func(table, strength string, ids []string)

// rollupLock is one row to lock and whether it is the delete's root.
type rollupLock struct {
	masterRef
	root bool
}

// lockRollupMasters locks masters in lock order, each table's ids with
// ORDER BY id COLLATE "C": masters FOR NO KEY UPDATE, and root, when not nil,
// FOR UPDATE at its sorted place (the delete's lock step). A root id that is
// also listed as a master is locked once, FOR UPDATE. Each run of
// consecutive rows of one table and one strength is one statement, so a root
// in the middle of its table splits that table into three statements.
// Missing rows are not an error.
func lockRollupMasters(ctx context.Context, db database, p Principal, masters map[string][]string, root *masterRef) error {
	return lockMasters(ctx, db, p, masters, root, nil)
}

// lockMasters is lockRollupMasters for a write whose workflow rules set fields
// on the masters. It also locks the masters of a master that this transaction
// may write for a workflow rule, in the same sort; without such rules that
// costs nothing.
func lockMasters(ctx context.Context, db database, p Principal, masters map[string][]string, root *masterRef, fields masterFields) error {
	masters, recheck, err := mastersAbove(ctx, db, p, masters, fields)
	if err != nil {
		return err
	}
	refs, err := sortedMasters(p, masters)
	if err != nil {
		return err
	}
	list := make([]rollupLock, 0, len(refs)+1)
	for _, r := range refs {
		list = append(list, rollupLock{masterRef: r})
	}
	if root != nil && root.ID != "" {
		id, err := recordid.Normalize(root.Object.Prefix, root.ID)
		if err != nil {
			return fmt.Errorf("roll-up root id of %s: %w", root.Object.Name, err)
		}
		root = &masterRef{root.Object, id, masterLevel(p, root.Object)}
		table, merged := root.Object.TableSQL(), false
		for i := range list {
			if list[i].Object.TableSQL() == table && list[i].ID == root.ID {
				list[i].root, merged = true, true
				break
			}
		}
		if !merged {
			list = append(list, rollupLock{masterRef: *root, root: true})
			sort.Slice(list, func(i, j int) bool { return lockBefore(list[i].masterRef, list[j].masterRef) })
		}
	}
	for i := 0; i < len(list); {
		table, strong := list[i].Object.TableSQL(), list[i].root
		ids := []string{}
		j := i
		for ; j < len(list) && list[j].Object.TableSQL() == table && list[j].root == strong; j++ {
			ids = append(ids, list[j].ID)
		}
		strength := "FOR NO KEY UPDATE"
		if strong {
			strength = "FOR UPDATE"
		}
		if rollupLockTrace != nil {
			rollupLockTrace(table, strength, ids)
		}
		if _, err := db.Exec(ctx, "SELECT id FROM "+table+` WHERE tenant_id=$1 AND id=ANY($2) ORDER BY id COLLATE "C" `+strength, p.Tenant, ids); err != nil {
			return dbError(err)
		}
		i = j
	}
	return recheck()
}
