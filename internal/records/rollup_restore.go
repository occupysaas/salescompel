package records

import (
	"context"

	"salescompel/internal/metadata"
)

// An undelete and a load's derived phase keep roll-ups right through the one
// lock helper, lockRollupMasters, and the one calculation, calculateMasters.

// rollupsRestored is the roll-up step of a restore (departure 10). It runs
// once the rows are back and the links are set, after the opportunity and
// quote work and before the campaign counts. Its masters are the live
// masters of restored detail rows (cascadeMasters leaves out masters that
// came back in the same restore) and every restored row of an object that
// carries roll-ups: a bin copy may predate a roll-up created while it was in
// the bin, or hold a value that drifted. It locks them in lock order, then
// calculates all their roll-ups. In load mode under a collector it would hand
// the masters to the derived phase instead, as a write does; no undelete runs
// under a collector today (Tx.Undelete takes no loadContext).
//
// The restore's INSERTs took only KEY SHARE on their live masters (the
// foreign key check), which no detail writer's FOR NO KEY UPDATE conflicts
// with, and the restored rows stay invisible to other transactions until
// commit. But this step runs after applyLinks (which updates live rows), the
// restore's opportunity locks and the opportunity and quote work, so it can
// lock a master after a row of its; a writer that locks that master and then
// the row can deadlock with it. That is a known exception of the plan's lock
// order (G63-10): PostgreSQL ends one transaction, which rolls back, and
// values stay right.
func rollupsRestored(ctx context.Context, db database, p Principal, s *restoreState) error {
	if p.Catalog == nil || !catalogHasRollups(p) {
		return nil
	}
	masters, err := cascadeMasters(ctx, db, p, s.set, "")
	if err != nil {
		return err
	}
	for _, name := range s.set.objects() {
		o, err := p.Catalog.Object(name)
		if err != nil {
			return err
		}
		if len(metadata.RollupsOn(o)) == 0 {
			continue
		}
		for _, id := range s.set[name] {
			addMaster(masters, o.Name, id)
		}
	}
	if len(masters) == 0 || deferRollupMasters(ctx, p, masters) {
		return nil
	}
	if err = lockRollupMasters(ctx, db, p, masters, nil); err != nil {
		return err
	}
	return calculateAndQueue(ctx, db, p, masters, "")
}

// recomputeRollups is the roll-up part of a load's derived phase: it locks
// the masters ids of object in lock order (lockRollupMasters) and calculates
// every roll-up they carry. has is false, with no query, when the catalog
// has no such object or the object carries no roll-up. An id with no row (a
// write that rolled back) is skipped: lockRollupMasters locks no row for it
// and calculateRollups's UPDATE joins on the master's id, so it writes none.
func recomputeRollups(ctx context.Context, db database, p Principal, object string, ids []string) (has bool, err error) {
	if p.Catalog == nil {
		return false, nil
	}
	o, err := p.Catalog.Object(object)
	if err != nil || len(metadata.RollupsOn(o)) == 0 {
		return false, nil
	}
	masters := map[string][]string{o.Name: ids}
	if err = lockRollupMasters(ctx, db, p, masters, nil); err != nil {
		return true, err
	}
	return true, calculateMasters(ctx, db, p, masters, "")
}
