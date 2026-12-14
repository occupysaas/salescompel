package records

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// hierarchy is a self-lookup (ParentId) that must stay acyclic: Campaign
// (campaign.go, at most five levels) and Account (account_hierarchy.go, any
// depth). Its writes take one advisory lock per tenant and object, before any
// row lock: shared by child inserts under a depth limit and by Account
// deletes, exclusive for reparents and restores.
type hierarchy struct {
	object, table string
	lock          string // advisory lock name, joined with the tenant
	levels        int    // most levels allowed; 0 for no limit
	cycle, deep   func() error
}

func (h hierarchy) lockSQL(fn string) string {
	return "SELECT " + fn + "(hashtextextended('" + h.lock + ":' || $1, 0))"
}

// before is the Before hook. A reparent excludes other hierarchy walks;
// concurrent child inserts may collect the same stable path and share its
// row locks.
func (h hierarchy) before(ctx context.Context, db database, p Principal, op, id string, data, extra map[string]any) error {
	parent, _ := data["ParentId"].(string)
	if parent == "" {
		return nil
	}
	if err := checkLookups(ctx, db, p, h.object, map[string]any{"ParentId": parent}); err != nil {
		return err
	}
	if op == "create" && h.levels == 0 {
		// A new record has no descendants, so it can't close a cycle, and
		// with no depth limit there is no path to keep stable: the foreign
		// key holds the parent. Locking ancestors here would deadlock with
		// a delete above them, whose ON DELETE SET NULL updates their rows.
		return nil
	}
	hierarchyLock := "pg_advisory_xact_lock_shared"
	rowLock := "FOR SHARE"
	var ancestors []string
	if op == "update" {
		hierarchyLock = "pg_advisory_xact_lock"
		rowLock = "FOR NO KEY UPDATE"
		ancestors = append(ancestors, id)
	}
	if _, err := db.Exec(ctx, h.lockSQL(hierarchyLock), p.Tenant); err != nil {
		return dbError(err)
	}
	depth := 1
	seen := map[string]bool{}
	for parent != "" {
		// seen stops a walk through a cycle that does not include id; the
		// write path never stores one.
		if parent == id || seen[parent] {
			return h.cycle()
		}
		seen[parent] = true
		ancestors = append(ancestors, parent)
		depth++
		if h.levels > 0 && depth > h.levels {
			return h.deep()
		}
		var next *string
		err := db.QueryRow(ctx, "SELECT parent_id FROM "+h.table+" WHERE tenant_id=$1 AND id=$2", p.Tenant, parent).Scan(&next)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid("INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
		}
		if err != nil {
			return dbError(err)
		}
		if next == nil {
			break
		}
		parent = *next
	}
	locked, err := db.Exec(ctx, "SELECT id FROM "+h.table+" WHERE tenant_id=$1 AND id=ANY($2) ORDER BY id "+rowLock, p.Tenant, ancestors)
	if err != nil {
		return dbError(err)
	}
	if locked.RowsAffected() != int64(len(ancestors)) {
		return invalid("INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
	}
	if op == "update" && h.levels > 0 {
		var deepest int
		err := db.QueryRow(ctx, `WITH RECURSIVE descendants(id,depth) AS (
 SELECT id,1 FROM `+h.table+` WHERE tenant_id=$1 AND parent_id=$2
 UNION ALL SELECT c.id,d.depth+1 FROM descendants d JOIN `+h.table+` c ON c.tenant_id=$1 AND c.parent_id=d.id
 ) SELECT coalesce(max(depth),0) FROM descendants`, p.Tenant, id).Scan(&deepest)
		if err != nil {
			return dbError(err)
		}
		if depth+deepest > h.levels {
			return h.deep()
		}
	}
	return nil
}

// beforeDelete takes the shared hierarchy lock before a delete locks any
// row. Deleting a record clears ParentId on its children (ON DELETE SET NULL),
// and a reparent row-locks the record as an ancestor after taking the
// exclusive lock; taking the lock first orders the two. Deletes share it, so
// they never wait on each other here.
func (h hierarchy) beforeDelete(ctx context.Context, db database, p Principal, _ string) error {
	if _, err := db.Exec(ctx, h.lockSQL("pg_advisory_xact_lock_shared"), p.Tenant); err != nil {
		return dbError(err)
	}
	return nil
}

// lockRestoredHierarchies takes the exclusive lock of each hierarchy an
// undelete touches, before the restore locks or writes any row: restored
// records of the object, or a ParentId a restore link sets back. A reparent
// takes the same lock before its ancestor row locks, so the restore can't
// hold a child row while it waits for the lock (restored takes it again,
// which an advisory lock allows within one transaction).
func lockRestoredHierarchies(ctx context.Context, db database, p Principal, set binSet, links []Link) error {
	for _, h := range []hierarchy{accountTree, campaignTree} {
		touched := len(set[h.object]) > 0
		for _, l := range links {
			touched = touched || (l.Object == h.object && l.Field == "ParentId")
		}
		if !touched {
			continue
		}
		if _, err := db.Exec(ctx, h.lockSQL("pg_advisory_xact_lock"), p.Tenant); err != nil {
			return dbError(err)
		}
	}
	return nil
}

// restored keeps the hierarchy valid after an undelete. A ParentId set back
// by a restore link is checked first, then the restored records' own
// ParentId; one that would close a cycle or exceed the depth is left null.
// It takes the exclusive hierarchy lock that reparenting takes.
func (h hierarchy) restored(ctx context.Context, db database, p Principal, s *restoreState) error {
	var candidates []string
	for _, l := range s.links {
		if l.Object == h.object && l.Field == "ParentId" {
			candidates = append(candidates, l.ID)
		}
	}
	candidates = append(sortedUnique(candidates), s.set[h.object]...)
	if len(candidates) == 0 {
		return nil
	}
	if _, err := db.Exec(ctx, h.lockSQL("pg_advisory_xact_lock"), p.Tenant); err != nil {
		return dbError(err)
	}
	for _, id := range candidates {
		ok, err := h.placementValid(ctx, db, p, id)
		if err != nil {
			return err
		}
		if !ok {
			if _, err = db.Exec(ctx, "UPDATE "+h.table+" SET parent_id=NULL,last_modified_date=now(),system_modstamp=now() WHERE tenant_id=$1 AND id=$2", p.Tenant, id); err != nil {
				return dbError(err)
			}
		}
	}
	return nil
}

// placementValid walks up from id's parent and, when the hierarchy has a
// depth limit, down to its deepest descendant: false when the walk returns
// to id or the levels exceed the limit.
func (h hierarchy) placementValid(ctx context.Context, db database, p Principal, id string) (bool, error) {
	depth, current := 1, id
	seen := map[string]bool{}
	for {
		var parent *string
		err := db.QueryRow(ctx, "SELECT parent_id FROM "+h.table+" WHERE tenant_id=$1 AND id=$2", p.Tenant, current).Scan(&parent)
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err != nil {
			return false, dbError(err)
		}
		if parent == nil {
			break
		}
		if *parent == id || seen[*parent] || (h.levels > 0 && depth >= h.levels) {
			return false, nil // a cycle, or id would sit below the last level
		}
		seen[*parent] = true
		depth, current = depth+1, *parent
	}
	if h.levels == 0 {
		return true, nil
	}
	var deepest int
	// The guard bounds the walk; the upward walk proved there is no cycle
	// through id, and the live hierarchy has none elsewhere.
	err := db.QueryRow(ctx, `WITH RECURSIVE descendants(id,depth) AS (
 SELECT id,1 FROM `+h.table+` WHERE tenant_id=$1 AND parent_id=$2
 UNION ALL SELECT c.id,d.depth+1 FROM descendants d JOIN `+h.table+` c ON c.tenant_id=$1 AND c.parent_id=d.id WHERE d.depth<$3
 ) SELECT coalesce(max(depth),0) FROM descendants`, p.Tenant, id, h.levels+1).Scan(&deepest)
	if err != nil {
		return false, dbError(err)
	}
	return depth+deepest <= h.levels, nil
}
