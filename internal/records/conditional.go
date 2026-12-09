package records

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/soql"
)

// Stamps are the change markers of one record row, as stored.
type Stamps struct {
	ID       string // the 18-character id
	Modified time.Time
	System   time.Time
}

// Precondition decides a conditional request from the row's stamps; it
// returns the API error to answer with, or nil.
type Precondition func(Stamps) error

// rowStamps reads the stamps of a live row; ok is false for an unknown id,
// a row in the bin, or an object without audit columns. With lock the row is
// held FOR UPDATE until the transaction ends.
func rowStamps(ctx context.Context, db database, p Principal, object, id string, lock bool) (Stamps, bool, error) {
	o, err := p.Catalog.Object(object)
	if err != nil || !metadata.Recyclable(o) {
		return Stamps{}, false, nil
	}
	nid, err := normalizeID(p, o.Name, id)
	if err != nil {
		return Stamps{}, false, nil
	}
	sql := "SELECT id,last_modified_date,system_modstamp FROM " + o.TableSQL() + " WHERE tenant_id=$1 AND id=$2"
	if lock {
		sql += " FOR UPDATE"
	}
	var st Stamps
	err = db.QueryRow(ctx, sql, p.Tenant, nid).Scan(&st.ID, &st.Modified, &st.System)
	if errors.Is(err, pgx.ErrNoRows) {
		return Stamps{}, false, nil
	}
	return st, err == nil, dbError(err)
}

// Stamps returns the stamps of a record.
func (t *Tx) Stamps(ctx context.Context, object, id string) (Stamps, bool, error) {
	return rowStamps(ctx, t.db, t.principal, object, id, false)
}

// UpdateIf is Update with a precondition: the row is locked, and when the
// caller may edit it, check decides before anything is written. A caller who
// may not edit gets Update's own error, never a precondition answer.
func (t *Tx) UpdateIf(ctx context.Context, object, id string, data map[string]any, check Precondition) error {
	p := t.principal
	o, err := writeAccess(p, object, "update", data)
	if err == nil && check != nil && metadata.Recyclable(o) {
		var st Stamps
		var ok bool
		if st, ok, err = rowStamps(ctx, t.db, p, o.Name, id, true); err != nil {
			return err
		}
		if ok {
			read, edit, aerr := recordAccess(ctx, t.db, p, o, st.ID, soql.LevelEdit)
			if aerr != nil {
				return aerr
			}
			if read && edit {
				if err = check(st); err != nil {
					return err
				}
			}
		}
	}
	return update(ctx, t.db, p, object, id, data)
}
