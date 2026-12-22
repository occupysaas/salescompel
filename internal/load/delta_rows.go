package load

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

type deltaShape struct {
	personContactCol int
	cols             []Column
	query            string
	kept             map[int64]bool
}

// Select exactly the updateable columns and the conflict stamp. PostgreSQL's
// JSON scalar text preserves numeric precision and gives ISO dates and times.
func newDeltaShape(o metadata.Object, header []string, personAccounts bool) *deltaShape {
	d := &deltaShape{personContactCol: colIndex(header, "PersonContactId")}
	selects := []string{"system_modstamp"}
	for _, f := range o.Fields {
		if !records.LoadUpdateable(o.Name, f) || f.Compound() {
			continue
		}
		i := colIndex(header, f.Name)
		// A person account supplies its mapped type even without this column.
		if i < 0 && !(personAccounts && o.Name == "Account" && f.Name == "RecordTypeId") {
			continue
		}
		d.cols = append(d.cols, Column{i, f})
		selects = append(selects, "to_json("+pgx.Identifier{f.Column}.Sanitize()+")#>>'{}'")
	}
	d.query = "SELECT " + strings.Join(selects, ",") + " FROM " + o.TableSQL() + " WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE"
	return d
}

// The identical manifest fixes row numbers. Read the retry set once per
// chunk, before any row looks up its mapping.
func (d *deltaShape) loadKept(ctx context.Context, tx pgx.Tx, l *Loader, object string, after, through int64) error {
	rows, err := tx.Query(ctx, `SELECT row_no FROM sc_load.row_outcomes
		WHERE tenant_id=$1 AND run_id=$2 AND object=$3 AND row_no>$4 AND row_no<=$5
		AND outcome='skipped' AND code=$6`, l.run.Tenant, l.delta.BaseRun, object, after, through, codeConflictKept)
	if err != nil {
		return err
	}
	defer rows.Close()
	d.kept = map[int64]bool{}
	for rows.Next() {
		var n int64
		if err := rows.Scan(&n); err != nil {
			return err
		}
		d.kept[n] = true
	}
	return rows.Err()
}

// Hold the row from comparison through the write so a concurrent edit
// cannot be silently overwritten.
func (d *deltaShape) current(ctx context.Context, tx pgx.Tx, tenant, target string) (map[string]any, records.Stamps, error) {
	st := records.Stamps{ID: target}
	dest := []any{&st.System}
	values := make([]any, len(d.cols))
	for i := range values {
		dest = append(dest, &values[i])
	}
	if err := tx.QueryRow(ctx, d.query, tenant, target).Scan(dest...); err != nil {
		return nil, st, err
	}
	current := make(map[string]any, len(values))
	for i, c := range d.cols {
		current[c.Field.Name] = values[i]
	}
	return current, st, nil
}

func (ol *objectLoad) deltaRow(ctx context.Context, tx pgx.Tx, ops *records.Tx, b *rowBuilder, r sourceRow, key, target string) (Outcome, []warning, error) {
	out := Outcome{Row: r.n, SourceID: key}
	if _, err := tx.Exec(ctx, "SAVEPOINT load_row"); err != nil {
		return out, nil, err
	}
	warns, err := ol.applyDelta(ctx, tx, ops, b, r, target, &out)
	if err == nil {
		_, err = tx.Exec(ctx, "RELEASE SAVEPOINT load_row")
		return out, warns, err
	}
	if re := rollbackRow(ctx, tx); re != nil {
		return out, nil, errors.Join(err, re)
	}
	var api *contract.APIError
	if errors.As(err, &api) && api.Status < 500 {
		out.Kind, out.Code, out.Fields = kindFailed, api.Code, api.Fields
		return out, nil, nil
	}
	return out, nil, err
}

func (ol *objectLoad) applyDelta(ctx context.Context, tx pgx.Tx, ops *records.Tx, b *rowBuilder, r sourceRow, target string, out *Outcome) ([]warning, error) {
	o := b.shape.object
	current, st, err := ol.delta.current(ctx, tx, b.tenantID, target)
	out.Kind = kindUpdated
	if errors.Is(err, pgx.ErrNoRows) {
		inBin := false
		if metadata.Recyclable(o) {
			err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM "+metadata.BinTableSQL(o)+" WHERE tenant_id=$1 AND id=$2)", b.tenantID, target).Scan(&inBin)
			if err != nil {
				return nil, err
			}
		}
		if inBin {
			out.Kind = kindRestored
		} else {
			out.Kind = kindLoaded
		}
	} else if err != nil {
		return nil, err
	}

	data, warns, fault, err := ol.buildRecord(ctx, b, r, out.Kind != kindLoaded)
	if err != nil {
		return nil, err
	}
	if fault != nil {
		out.Kind, out.Code, out.Fields = kindFailed, fault.Code, fault.Fields
		return nil, nil
	}
	switch out.Kind {
	case kindLoaded:
		data["Id"] = target
		if _, err := ops.Create(ctx, o.Name, data); err != nil {
			return nil, err
		}
		// Pass two must see the new insert, while loaded_at stays the first load.
		if _, err := tx.Exec(ctx, `UPDATE sc_load.id_map SET run_id=$4
			WHERE tenant_id=$1 AND source_org=$2 AND target_id=$3`, b.tenantID, b.ids.sourceOrg, target, b.ids.runID); err != nil {
			return nil, err
		}
	case kindRestored:
		results, err := ops.Undelete(ctx, []string{target})
		if err != nil {
			return nil, err
		}
		if !results[0].Success {
			return nil, results[0].Err
		}
	case kindUpdated:
		want, err := ol.compareValues(ctx, b, r, current, data)
		if err != nil {
			return nil, err
		}
		if sameValues(current, want) {
			out.Kind = kindUnchanged
			return nil, nil
		}
		written, known, err := b.ids.WrittenAt(ctx, tx, out.SourceID)
		if err != nil {
			return nil, err
		}
		if changedSince(st, written, known) {
			out.Fields = conflictColumns(current, want)
			if ol.l.opts.OnConflict != "overwrite" {
				out.Kind, out.Code = kindSkipped, codeConflictKept
				return nil, nil
			}
			out.Code = codeConflictOverwritten
		}
	}
	if out.Kind != kindLoaded {
		if err := ops.Update(ctx, o.Name, target, data); err != nil {
			return nil, err
		}
	}
	ids := []string{target}
	if o.Name == "Account" && personRow(r.cells, ol.personCol) {
		contact, err := ol.writtenPersonContact(ctx, b, r, target, out.Kind == kindLoaded)
		if err != nil {
			return nil, err
		}
		if contact != "" {
			ids = append(ids, contact)
		}
	}
	return warns, b.ids.Touch(ctx, tx, ids...)
}
