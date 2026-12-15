package records

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
)

// A delete keeps right the roll-ups of the masters it leaves behind: the
// root's own masters (a detail deleted alone) and the surviving masters of
// every row its cascade removes (a junction row whose second master stays).
// The lock step runs after checkDelete and before hookDelete (departure 21),
// in the plan's "Lock order"; fx.run calculates the masters once the rows
// are gone (departure 9).

// rollupDelete is the delete's lock step (departure 21). It reads, without
// locks, the root's masters, the rows the cascade will reach and their
// surviving masters; locks them in the order "Lock order" gives; then reads
// the root's masters again (a change is errRollupMasterMoved).
type rollupDelete struct {
	masters map[string][]string
	// deferred: load mode under a collector. Nothing is locked; collect
	// hands the locked set's surviving masters to the derived phase.
	deferred bool
}

// beginRollupDelete is the lock step of the delete of the record id of o. id
// is checkDelete's normalized id. It returns nil, with no query, when the
// catalog holds no roll-up or id is empty (a malformed id, which the delete
// reports later). Otherwise it returns a plan, so collect always checks the
// locked set: a deferred one in load mode; one with no masters, and no lock,
// when the delete reaches no master (also when the root was missing at the
// read: a root restored after it then fails the delete in collect).
// The test seam rollupAfterRead runs between the unlocked reads and the
// locks.
func beginRollupDelete(ctx context.Context, db database, p Principal, o Object, id string) (*rollupDelete, error) {
	if p.Catalog == nil || id == "" || !catalogHasRollups(p) {
		return nil, nil
	}
	own := map[string][]string{}
	var keys []rollupKey
	var old []string
	if rollups := p.Catalog.RollupsOver(o.Name); len(rollups) > 0 {
		var err error
		if keys, err = rollupKeys(o, rollups); err != nil {
			return nil, err
		}
		// A root missing here keeps old nil, so the read after the locks
		// fails the delete if the root has appeared by then.
		if old, _, err = readRollupKeys(ctx, db, p, o, keys, id); err != nil {
			return nil, err
		}
		for i := range old {
			k := keys[i]
			addMaster(own, k.master, old[i])
		}
	}
	preview, err := cascadeFrom(ctx, db, p, binSet{o.Name: {id}}, false)
	if err != nil {
		return nil, err
	}
	surviving, err := cascadeMasters(ctx, db, p, preview, id)
	if err != nil {
		return nil, err
	}
	if rollupAfterRead != nil {
		rollupAfterRead()
	}
	if len(own) == 0 && len(surviving) == 0 {
		if loadCollecting(ctx, p) {
			return &rollupDelete{deferred: true}, nil
		}
		// Nothing to lock, but collect still checks the locked set: a row
		// that arrives under the root and a surviving master after this
		// read must fail the delete, not leave that master stale.
		return &rollupDelete{masters: map[string][]string{}}, nil
	}
	all := map[string][]string{}
	for _, masters := range []map[string][]string{own, surviving} {
		for name, ids := range masters {
			for _, mid := range ids {
				if !slices.Contains(all[name], mid) {
					addMaster(all, name, mid)
				}
			}
		}
	}
	if deferRollupMasters(ctx, p, all) {
		return &rollupDelete{deferred: true}, nil
	}
	// The root's own masters first, then the root FOR UPDATE at its sorted
	// place among the surviving masters. The second call runs also without
	// surviving masters, so the root is always locked after its masters.
	if err = lockRollupMasters(ctx, db, p, own, nil); err != nil {
		return nil, err
	}
	if err = lockRollupMasters(ctx, db, p, surviving, &masterRef{Object: o, ID: id}); err != nil {
		return nil, err
	}
	if len(keys) > 0 {
		now, found, err := readRollupKeys(ctx, db, p, o, keys, id)
		if err != nil {
			return nil, err
		}
		// A root deleted meanwhile (found false) is left to cascadeSet,
		// which reports it as before (404 ENTITY_IS_DELETED). A root that
		// moved, or that was missing at the first read, fails here.
		if found && !slices.Equal(now, old) {
			return nil, errRollupMasterMoved
		}
	}
	return &rollupDelete{masters: all}, nil
}

// collect compares the locked cascade set's surviving masters with the plan:
// one that was not locked is errRollupMasterMoved; the rest go to fx.rollups.
// set is cascadeSet's locked set. Masters the plan locked that no row names
// any more stay in fx.rollups: they are locked, and calculating them is
// harmless. A nil d does nothing.
func (d *rollupDelete) collect(ctx context.Context, db database, p Principal, set binSet, fx *cascadeEffects) error {
	if d == nil {
		return nil
	}
	now, err := cascadeMasters(ctx, db, p, set, "")
	if err != nil {
		return err
	}
	if d.deferred {
		deferRollupMasters(ctx, p, now)
		return nil
	}
	for name, ids := range now {
		for _, id := range ids {
			if !slices.Contains(d.masters[name], id) {
				return errRollupMasterMoved // a row arrived after the preview
			}
		}
	}
	for name, ids := range d.masters {
		gone := set.of(name)
		for _, id := range ids {
			if !slices.Contains(gone, id) {
				if fx.rollups == nil {
					fx.rollups = map[string][]string{}
				}
				addMaster(fx.rollups, name, id)
			}
		}
	}
	return nil
}

// catalogHasRollups reports whether any object of p's catalog has a roll-up
// over it.
func catalogHasRollups(p Principal) bool {
	for _, o := range p.Catalog.Objects {
		if len(p.Catalog.RollupsOver(o.Name)) > 0 {
			return true
		}
	}
	return false
}

// cascadeMasters reads, without a lock, the masters that the rows of set
// name through the foreign keys of roll-ups over their objects, one query per
// object and key, and drops masters that are themselves in set. The row skip
// (the root, in the preview) is left out; "" leaves out none.
func cascadeMasters(ctx context.Context, db database, p Principal, set binSet, skip string) (map[string][]string, error) {
	masters := map[string][]string{}
	for _, name := range set.objects() {
		rollups := p.Catalog.RollupsOver(name)
		if len(rollups) == 0 {
			continue
		}
		o, err := p.Catalog.Object(name)
		if err != nil {
			return nil, err
		}
		keys, err := rollupKeys(o, rollups)
		if err != nil {
			return nil, err
		}
		ids := slices.DeleteFunc(slices.Clone(set[name]), func(id string) bool { return id == skip })
		if len(ids) == 0 {
			continue
		}
		for _, k := range keys {
			col := pgx.Identifier{k.field.Column}.Sanitize()
			rows, err := db.Query(ctx, "SELECT DISTINCT "+col+"::text FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=ANY($2) AND "+col+" IS NOT NULL", p.Tenant, ids)
			if err != nil {
				return nil, dbError(err)
			}
			found, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return nil, dbError(err)
			}
			gone := set.of(k.master)
			for _, id := range found {
				if !slices.Contains(gone, id) && !slices.Contains(masters[k.master], id) {
					addMaster(masters, k.master, id)
				}
			}
		}
	}
	return masters, nil
}

// loadCollecting reports whether p writes in load mode under a collector,
// where deferDerived records masters instead of calculating them.
func loadCollecting(ctx context.Context, p Principal) bool {
	_, ok := ctx.Value(touchKey{}).(*touchSet)
	return p.Load && ok
}
