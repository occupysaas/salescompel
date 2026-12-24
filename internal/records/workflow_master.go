package records

import (
	"context"
	"maps"
	"slices"
	"strings"

	"salescompel/internal/fieldtype"
	"salescompel/internal/workflow"
)

// masterUpdate is what one round's field updates write to one master. row is
// the master as stored when the round started.
type masterUpdate struct {
	ref  masterRef
	row  map[string]any
	data map[string]any
}

// workflowTarget is the field an update writes: one of object's, which is the
// rule's object or, when master is set, the master that field names.
type workflowTarget struct {
	object Object
	field  Field
	master *Field
}

// updateTarget resolves the field u writes when a rule of o runs it. ok is
// false for a field no update may write; the deploy refuses those.
func updateTarget(p Principal, o Object, u workflow.FieldUpdate) (workflowTarget, bool) {
	t := workflowTarget{object: o}
	if u.TargetObject != "" && !strings.EqualFold(u.TargetObject, o.Name) {
		f, ok := workflowField(o, u.TargetObject)
		if !ok || f.Kind() != fieldtype.MasterDetail || len(f.ReferenceTo) != 1 {
			return t, false
		}
		master, err := p.Catalog.Object(f.ReferenceTo[0])
		if err != nil {
			return t, false
		}
		t.object, t.master = master, &f
	}
	var ok bool
	t.field, ok = workflowField(t.object, u.Field)
	return t, ok && t.field.Updateable && !t.field.Calculated && t.field.Kind() != fieldtype.MasterDetail
}

// same reports whether t and u are one field of one record. Two master fields
// of row can name the same master.
func (t workflowTarget) same(u workflowTarget, row map[string]any) bool {
	if t.object.Name != u.object.Name || t.field.Name != u.field.Name || (t.master == nil) != (u.master == nil) {
		return false
	}
	return t.master == nil || t.master.Name == u.master.Name || row[t.master.Name] == row[u.master.Name]
}

// masterFields names, by master object, the fields that updates may set there.
type masterFields map[string]map[string]any

// workflowReach lists the masters that the active rules of o can make a save
// of o write to: those an update targets, and those with a roll-up over a
// field an update sets. This stage runs after the record is written, so the
// save locks them before it. The fields set on the masters come with them.
// An object without rules, or without masters, costs no query.
func workflowReach(ctx context.Context, db database, p Principal, o Object) ([]rollupKey, masterFields, error) {
	// Without a unit no rule runs.
	ctx = transactionContext(ctx, db)
	if !o.HasWorkflow || p.Load || unit(ctx) == nil ||
		!slices.ContainsFunc(o.Fields, func(f Field) bool { return f.Options.Kind == fieldtype.MasterDetail }) {
		return nil, nil, nil
	}
	set, _, err := workflowSet(ctx, db, p, o)
	if err != nil {
		return nil, nil, err
	}
	var keys []rollupKey
	own, above := map[string]any{}, masterFields{}
	for _, r := range set.Rules {
		if r.Active {
			keys = updateReach(p, o, workflowUpdates(set, r), keys, own, above)
		}
	}
	summarized, err := relevantKeys(p, o, own)
	return addKeys(keys, summarized...), above, err
}

// updateReach adds what updates write when they run on a record of o: the
// fields of o to own, and the masters they target to keys, with the fields
// set there to above.
func updateReach(p Principal, o Object, updates []workflow.FieldUpdate, keys []rollupKey, own map[string]any, above masterFields) []rollupKey {
	for _, u := range updates {
		t, ok := updateTarget(p, o, u)
		switch {
		case !ok:
		case t.master == nil:
			own[t.field.Name] = nil
		default:
			keys = addKeys(keys, rollupKey{field: *t.master, master: t.object.Name})
			if above[t.object.Name] == nil {
				above[t.object.Name] = map[string]any{}
			}
			above[t.object.Name][t.field.Name] = nil
		}
	}
	return keys
}

// add merges the fields of more into f.
func (f masterFields) add(more masterFields) {
	for master, names := range more {
		if f[master] == nil {
			f[master] = map[string]any{}
		}
		maps.Copy(f[master], names)
	}
}

// relevantKeys lists the foreign keys of the roll-ups over o when a write of
// data can change one of them.
func relevantKeys(p Principal, o Object, data map[string]any) ([]rollupKey, error) {
	rollups := p.Catalog.RollupsOver(o.Name)
	if len(rollups) == 0 || len(data) == 0 {
		return nil, nil
	}
	keys, err := rollupKeys(o, rollups)
	if err != nil || !rollupRelevant(p, o, rollups, keys, data) {
		return nil, err
	}
	return keys, nil
}

func addKeys(keys []rollupKey, more ...rollupKey) []rollupKey {
	for _, k := range more {
		if !slices.ContainsFunc(keys, func(old rollupKey) bool { return old.field.Name == k.field.Name }) {
			keys = append(keys, k)
		}
	}
	return keys
}

// mastersAbove adds to masters, at every level, the masters of masters that
// this transaction may write later: a master's own save can run its workflow
// rules, and fields says what the detail's updates set on it. It locks
// nothing. recheck, called once all are locked, refuses a master that moved
// to another one in between.
func mastersAbove(ctx context.Context, db database, p Principal, masters map[string][]string, fields masterFields) (all map[string][]string, recheck func() error, err error) {
	type reading struct {
		object Object
		keys   []rollupKey
		id     string
		values []string
	}
	var readings []reading
	recheck = func() error {
		for _, r := range readings {
			now, found, err := readRollupKeys(ctx, db, p, r.object, r.keys, r.id)
			if err != nil {
				return err
			}
			if found && !slices.Equal(now, r.values) {
				return errRollupMasterMoved
			}
		}
		return nil
	}
	all = map[string][]string{}
	for len(masters) > 0 {
		above, next := map[string][]string{}, masterFields{}
		for name, ids := range masters {
			all[name] = slices.Concat(all[name], ids)
			if p.Catalog == nil {
				continue // sortedMasters reports it, and an unknown object
			}
			o, err := p.Catalog.Object(name)
			if err != nil {
				continue
			}
			keys, set, err := workflowReach(ctx, db, p, o)
			if err != nil {
				return nil, nil, err
			}
			next.add(set)
			written, err := flowReach(ctx, db, p, o, fields[o.Name])
			if err != nil {
				return nil, nil, err
			}
			summarized, err := relevantKeys(p, o, written)
			if err != nil {
				return nil, nil, err
			}
			if keys = addKeys(keys, summarized...); len(keys) == 0 {
				continue
			}
			for _, id := range ids {
				if id, err = normalizeID(p, o.Name, id); err != nil {
					continue // empty, or sortedMasters reports it
				}
				values, found, err := readRollupKeys(ctx, db, p, o, keys, id)
				if err != nil {
					return nil, nil, err
				}
				if !found {
					continue
				}
				readings = append(readings, reading{o, keys, id, values})
				for i, k := range keys {
					addMaster(above, k.master, values[i])
				}
			}
		}
		masters, fields = above, next
	}
	return all, recheck, nil
}
