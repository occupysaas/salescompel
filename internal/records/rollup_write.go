package records

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// A detail write keeps the roll-ups of its masters right in its own
// transaction: it locks the masters (lockRollupMasters, in lock order) before
// it touches the detail row, and calculates them once the row is written.

// rollupWrite is one detail write's roll-up work: the masters it locked.
type rollupWrite struct {
	detail  Object
	masters map[string][]string
}

// errRollupMasterMoved answers a write whose row was moved to another master
// between the unlocked read of its masters and their locks.
var errRollupMasterMoved = &APIError{Status: 409, Code: "UNABLE_TO_LOCK_ROW",
	Message: "The record's master record changed while this write was waiting for it. Retry the write."}

// rollupAfterRead runs between the unlocked read of a row's masters and their
// locks, in beginRollupUpdate, lockUpsertRollup and beginRollupDelete. It is nil in production;
// only tests set it, to change the row from another connection in between.
var rollupAfterRead func()

// rollupKey is a master-detail field of a detail object that a roll-up uses,
// and the master object that carries the roll-up.
type rollupKey struct {
	field  Field
	master string
}

// rollupKeys lists the foreign keys the roll-ups over detail use, each once,
// in the order the roll-ups come. A foreign key the detail lacks fails the
// write rather than leaving its master unlocked.
func rollupKeys(detail Object, rollups []metadata.Rollup) ([]rollupKey, error) {
	var keys []rollupKey
	for _, r := range rollups {
		name := r.Field.Options.Summary.ForeignKey
		f, ok := rollupDetailField(detail, name)
		if !ok {
			return nil, fmt.Errorf("roll-up foreign key %q is not a field of %s", name, detail.Name)
		}
		if !slices.ContainsFunc(keys, func(k rollupKey) bool { return k.field.Name == f.Name }) {
			keys = append(keys, rollupKey{field: f, master: r.Master})
		}
	}
	return keys, nil
}

// rollupRelevant reports whether an update of detail with data can change a
// roll-up over it: data names a foreign key, a summarized field or a filter
// field, or CurrencyIsoCode while a roll-up converts a currency field.
func rollupRelevant(p Principal, detail Object, rollups []metadata.Rollup, keys []rollupKey, data map[string]any) bool {
	named := func(name string) bool {
		f, ok := rollupDetailField(detail, name)
		if !ok {
			return false
		}
		_, ok = data[f.Name]
		return ok
	}
	for _, k := range keys {
		if _, ok := data[k.field.Name]; ok {
			return true
		}
	}
	_, currency := data[metadata.CurrencyField]
	for _, r := range rollups {
		s := r.Field.Options.Summary
		if s.Field != "" && named(s.Field) {
			return true
		}
		for _, filter := range s.Filters {
			if named(filter.Field) {
				return true
			}
		}
		if currency && p.Catalog.MultiCurrency && s.Field != "" {
			if f, ok := rollupDetailField(detail, s.Field); ok && f.Kind() == fieldtype.Currency {
				return true
			}
		}
	}
	return false
}

// addMaster adds a non-empty master id under its object.
func addMaster(masters map[string][]string, object, id string) {
	if id != "" {
		masters[object] = append(masters[object], id)
	}
}

// deferRollupMasters hands the masters to a load's derived phase and reports
// true when p is in load mode under a collector; the write then locks and
// calculates nothing.
func deferRollupMasters(ctx context.Context, p Principal, masters map[string][]string) bool {
	names := make([]string, 0, len(masters))
	for name := range masters {
		names = append(names, name)
	}
	sort.Strings(names)
	deferred := false
	for _, name := range names {
		if deferDerived(ctx, p, name, masters[name]...) {
			deferred = true
		}
	}
	return deferred
}

// readRollupKeys reads the current values of keys on the row id of o, ""
// for a null, without a lock. found is false when the row does not exist.
func readRollupKeys(ctx context.Context, db database, p Principal, o Object, keys []rollupKey, id string) (values []string, found bool, err error) {
	cols := make([]string, len(keys))
	values = make([]string, len(keys))
	dest := make([]any, len(keys))
	for i, k := range keys {
		cols[i] = "coalesce(" + pgx.Identifier{k.field.Column}.Sanitize() + "::text,'')"
		dest[i] = &values[i]
	}
	err = db.QueryRow(ctx, "SELECT "+strings.Join(cols, ",")+" FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(dest...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, dbError(err)
	}
	return values, true, nil
}

// beginRollupInsert locks the masters a new detail row names. It runs after
// checkLookups, so a missing or hidden master keeps its own error and a
// hidden one is never waited for. nil when no roll-up summarizes o. With
// rules, it also locks the masters the object's workflow rules may write.
func beginRollupInsert(ctx context.Context, db database, p Principal, o Object, data map[string]any, rules bool) (*rollupWrite, error) {
	if p.Catalog == nil {
		return nil, nil
	}
	keys, err := rollupKeys(o, p.Catalog.RollupsOver(o.Name))
	if err != nil {
		return nil, err
	}
	summarized := len(keys) > 0
	var fields masterFields
	if rules {
		reach, set, err := workflowReach(ctx, db, p, o)
		if err != nil {
			return nil, err
		}
		keys, fields = addKeys(keys, reach...), set
	}
	masters := map[string][]string{}
	for _, k := range keys {
		id, _ := data[k.field.Name].(string)
		addMaster(masters, k.master, id)
	}
	if len(masters) == 0 || deferRollupMasters(ctx, p, masters) {
		return nil, nil
	}
	if err = lockMasters(ctx, db, p, masters, nil, fields); err != nil || !summarized {
		return nil, err
	}
	return &rollupWrite{detail: o, masters: masters}, nil
}

// beginRollupUpdate locks the old and new masters of the detail row id before
// the update touches the row. It reads the row's masters without a lock,
// locks them with the masters data names, then reads them again: a row moved
// to another master in between is errRollupMasterMoved, as the activity
// parents are (activity.go). nil, with no query, when no roll-up summarizes o
// or data changes nothing a roll-up reads; nil when the row does not exist,
// which the UPDATE then reports. With rules, it also locks the masters the
// object's workflow rules may write, whatever data names.
func beginRollupUpdate(ctx context.Context, db database, p Principal, o Object, id string, data map[string]any, rules bool) (*rollupWrite, error) {
	if p.Catalog == nil {
		return nil, nil
	}
	keys, err := relevantKeys(p, o, data)
	if err != nil {
		return nil, err
	}
	return lockUpdateMasters(ctx, db, p, o, id, data, rules, keys, nil)
}

// lockUpdateMasters locks the masters of keys, those of the workflow rules
// with rules, and the masters above them that a change of fields there
// reaches.
func lockUpdateMasters(ctx context.Context, db database, p Principal, o Object, id string, data map[string]any, rules bool, keys []rollupKey, fields masterFields) (*rollupWrite, error) {
	summarized := len(keys) > 0
	if rules {
		reach, set, err := workflowReach(ctx, db, p, o)
		if err != nil {
			return nil, err
		}
		keys = addKeys(keys, reach...)
		if len(set) > 0 {
			all := masterFields{}
			all.add(fields)
			all.add(set)
			fields = all
		}
	}
	if len(keys) == 0 {
		return nil, nil
	}
	old, found, err := readRollupKeys(ctx, db, p, o, keys, id)
	if err != nil || !found {
		return nil, err
	}
	masters := map[string][]string{}
	for i, k := range keys {
		addMaster(masters, k.master, old[i])
		if v, sent := data[k.field.Name]; sent {
			next, _ := v.(string)
			addMaster(masters, k.master, next)
		}
	}
	if len(masters) == 0 || deferRollupMasters(ctx, p, masters) {
		return nil, nil
	}
	if rollupAfterRead != nil {
		rollupAfterRead()
	}
	if err = lockMasters(ctx, db, p, masters, nil, fields); err != nil {
		return nil, err
	}
	now, found, err := readRollupKeys(ctx, db, p, o, keys, id)
	if err != nil || !found {
		return nil, err
	}
	if !slices.Equal(now, old) {
		return nil, errRollupMasterMoved
	}
	if !summarized {
		return nil, nil
	}
	return &rollupWrite{detail: o, masters: masters}, nil
}

// finish calculates the roll-ups over the detail on the masters the write
// locked. Precondition: the detail row is written. A nil w does nothing.
// It locks the masters again first: a lock the transaction holds does not
// wait, and a master that was not yet committed at the lock step (so that
// lockRollupMasters skipped it) is locked now, before its calculation.
func (w *rollupWrite) finish(ctx context.Context, db database, p Principal) error {
	if w == nil {
		return nil
	}
	if err := lockRollupMasters(ctx, db, p, w.masters, nil); err != nil {
		return err
	}
	return calculateAndQueue(ctx, db, p, w.masters, w.detail.Name)
}

// masterCurrencyChanged calculates the roll-ups of the master record id of o
// after its own UPDATE, when data changes its currency, the tenant has several
// currencies and a roll-up of o has a currency result. The UPDATE is the
// earlier statement that locked the row. Otherwise it runs no query.
func masterCurrencyChanged(ctx context.Context, db database, p Principal, o Object, id string, data map[string]any) error {
	if _, sent := data[metadata.CurrencyField]; !sent || p.Catalog == nil || !p.Catalog.MultiCurrency {
		return nil
	}
	if !slices.ContainsFunc(metadata.RollupsOn(o), func(f Field) bool { return f.Kind() == fieldtype.Currency }) {
		return nil
	}
	if deferDerived(ctx, p, o.Name, id) {
		return nil
	}
	return calculateAndQueue(ctx, db, p, map[string][]string{o.Name: {id}}, "")
}

// finishRollupUpdate is the roll-up step after a row's UPDATE: w.finish, then
// masterCurrencyChanged.
func finishRollupUpdate(ctx context.Context, db database, p Principal, w *rollupWrite, o Object, id string, data map[string]any) error {
	if err := w.finish(ctx, db, p); err != nil {
		return err
	}
	return masterCurrencyChanged(ctx, db, p, o, id, data)
}
