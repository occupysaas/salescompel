package records

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// lockUpsertRollup keeps the roll-up lock order for an upsert (a row's
// masters before the row): matchKey locks the matched row before update()
// would lock its masters. It reads the masters of the rows the key matches
// without a lock (keyRows, LIMIT 2), adds the masters data names, and locks
// them all before matchKey runs. recheck, called with matchKey's locked ids,
// reads the locked row's masters again: a changed master, or a match that
// arrived after the read, is errRollupMasterMoved. The masters the object's
// workflow rules may write are locked here too. Without those, and with no
// roll-ups over o or nothing in data a roll-up reads: a no-op recheck.
//
// The masters data names pass checkLookups first. One the caller can't use
// is never locked, since waiting for it would tell that it exists: when
// checkLookups refuses one, no master data names is locked here (the write
// itself then refuses it before any master lock), but the matched row's own
// masters still are and keep the lock order. A sent master the caller may use
// only after this check is locked after the row (a G63-10 exception).
func lockUpsertRollup(ctx context.Context, db database, p Principal, o Object, byID bool, key Field, value, canonical string, data map[string]any) (recheck func(locked []string) error, err error) {
	none := func([]string) error { return nil }
	if p.Catalog == nil {
		return none, nil
	}
	rollups := p.Catalog.RollupsOver(o.Name)
	reach, fields, err := workflowReach(ctx, db, p, o)
	if err != nil {
		return nil, err
	}
	if len(rollups) == 0 && len(reach) == 0 {
		return none, nil
	}
	keys, err := rollupKeys(o, rollups)
	if err != nil {
		return nil, err
	}
	// The write itself reports values that don't normalize.
	if data, err = canonicalFields(p, o.Name, data); err != nil {
		return none, nil
	}
	if data, err = normalizeReferences(p, o.Name, data); err != nil {
		return none, nil
	}
	// A currency change can convert a filter field later (updateCurrency),
	// so it counts here whatever the roll-ups read.
	if _, currency := data[metadata.CurrencyField]; !currency && !rollupRelevant(p, o, rollups, keys, data) {
		keys = nil
	}
	if keys = addKeys(keys, reach...); len(keys) == 0 {
		return none, nil
	}
	masters := map[string][]string{}
	sent := map[string]any{}
	for _, k := range keys {
		if v, ok := data[k.field.Name]; ok {
			sent[k.field.Name] = v
			id, _ := v.(string)
			addMaster(masters, k.master, id)
		}
	}
	if len(sent) > 0 {
		if err = checkLookups(ctx, db, p, o.Name, sent); err != nil {
			var refused *APIError
			if errors.As(err, &refused) && refused.Status < 500 {
				// The write refuses it; the matched row's own masters
				// below are still locked before matchKey.
				masters = map[string][]string{}
			} else {
				return nil, err
			}
		}
	}
	type match struct {
		id   string
		keys []string
	}
	var found []match
	if !byID || value != "" {
		from, access, args, err := keyRows(p, o, byID, key, value, canonical)
		if err != nil {
			return nil, err
		}
		cols := make([]string, len(keys))
		for i, k := range keys {
			cols[i] = "coalesce(r." + pgx.Identifier{k.field.Column}.Sanitize() + "::text,'')"
		}
		rows, err := db.Query(ctx, "SELECT r.id,"+strings.Join(cols, ",")+from+access+" LIMIT 2", args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			m := match{keys: make([]string, len(keys))}
			dest := []any{&m.id}
			for i := range m.keys {
				dest = append(dest, &m.keys[i])
			}
			if err = rows.Scan(dest...); err != nil {
				rows.Close()
				return nil, err
			}
			found = append(found, m)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	// The masters of every row read, so a match that is the one left to
	// update when the other one went away has its masters locked too.
	for _, m := range found {
		for i, k := range keys {
			addMaster(masters, k.master, m.keys[i])
		}
	}
	if deferRollupMasters(ctx, p, masters) {
		return none, nil
	}
	if rollupAfterRead != nil {
		rollupAfterRead()
	}
	if err = lockMasters(ctx, db, p, masters, nil, fields); err != nil {
		return nil, err
	}
	return func(locked []string) error {
		if len(locked) != 1 {
			return nil // nothing to update: a create, or several matches
		}
		i := slices.IndexFunc(found, func(m match) bool { return m.id == locked[0] })
		if i < 0 {
			return errRollupMasterMoved // it came after the read, so its masters aren't locked
		}
		now, ok, err := readRollupKeys(ctx, db, p, o, keys, locked[0])
		if err != nil {
			return err
		}
		if !ok || !slices.Equal(now, found[i].keys) {
			return errRollupMasterMoved
		}
		return nil
	}, nil
}
