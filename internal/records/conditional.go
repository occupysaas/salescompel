package records

import (
	"context"
	"errors"
	"strings"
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
// held FOR NO KEY UPDATE until the transaction ends.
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
		sql += " FOR NO KEY UPDATE"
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

// preconditionKey carries a pending precondition through the update path.
type preconditionKey struct{}

type pendingCheck struct {
	object, id string
	check      Precondition
	refused    error // what check answered, kept for the caller
}

// UpdateIf is Update with a precondition. The check does not run here: the
// update path runs it (runPrecondition) once the row's own lock is held, in
// the order every other write takes its locks (parents first, then the row),
// so a conditional PATCH cannot deadlock with a write to a parent. A caller
// who may not edit gets Update's own error, never a precondition answer, and
// nothing is written when the check fails.
func (t *Tx) UpdateIf(ctx context.Context, object, id string, data map[string]any, check Precondition) error {
	if check != nil {
		ctx = context.WithValue(ctx, preconditionKey{}, &pendingCheck{object: object, id: id, check: check})
	}
	return update(ctx, t.db, t.principal, object, id, data)
}

// runPrecondition runs the pending precondition when it names this row: it
// locks the row FOR NO KEY UPDATE (what the UPDATE takes anyway) and, when
// the caller may edit it, lets check decide from the stamps.
func runPrecondition(ctx context.Context, db database, p Principal, object, id string) error {
	if err := checkProcessSource(ctx, db, p, object, id, true); err != nil {
		return err
	}
	pc, _ := ctx.Value(preconditionKey{}).(*pendingCheck)
	if pc == nil || pc.check == nil || !strings.EqualFold(pc.object, object) {
		return nil
	}
	if nid, err := normalizeID(p, object, pc.id); err != nil || nid != id {
		return nil
	}
	check := pc.check
	pc.check = nil // once, however many hooks update this row
	st, ok, err := rowStamps(ctx, db, p, object, id, true)
	if err != nil || !ok {
		return err
	}
	o, err := p.Catalog.Object(object)
	if err != nil {
		return nil
	}
	read, edit, err := recordAccess(ctx, db, p, o, st.ID, soql.LevelEdit)
	if err != nil {
		return err
	}
	if read && edit {
		pc.refused = check(st)
		return pc.refused
	}
	return nil
}
