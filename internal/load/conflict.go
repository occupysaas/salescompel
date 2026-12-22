package load

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/canonical"
	"salescompel/internal/records"
)

func changedSince(st records.Stamps, written time.Time, known bool) bool {
	return known && st.System.After(written)
}

// Every SalesCompel edit moves the last-modified stamps, so they say
// nothing about whether the record's values differ from the source.
var auditStamps = map[string]bool{"LastModifiedDate": true, "LastModifiedById": true}

// Compare only the columns supplied by the source. Both maps contain
// canonical text, so differences in CSV and database formatting disappear.
// withAudit includes the last-modified stamps.
func sameValues(current, data map[string]any, withAudit bool) bool {
	for name, value := range data {
		if current[name] != value && (withAudit || !auditStamps[name]) {
			return false
		}
	}
	return true
}

func conflictColumns(current, data map[string]any) []string {
	var names []string
	for name, value := range data {
		if current[name] != value && !auditStamps[name] {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// compareValues keeps deferred lookups out of the update but includes them
// in the decision. A lookup alone may have changed or been cleared.
func (d *deltaShape) compareValues(ctx context.Context, b *rowBuilder, r sourceRow, current, data map[string]any) (map[string]any, error) {
	want := make(map[string]any, len(data))
	for _, c := range d.cols {
		f := c.Field
		v, set := data[f.Name]
		if b.shape.deferred[f.Name] {
			raw := cell(r.cells, c.Index)
			if raw != "" {
				id, ok, err := b.resolve(ctx, f, raw)
				if err != nil {
					return nil, err
				}
				if !ok {
					// A later chunk may still supply this ID. Pass two decides.
					// The marker never equals a canonical ID, even for a
					// malformed cell, so the row counts as changed.
					want[f.Name] = "unresolved:" + raw
					continue
				}
				v = id
			}
		} else if !set {
			continue
		}
		var err error
		current[f.Name], err = canonical.Canonical(f, current[f.Name])
		if err != nil {
			return nil, err
		}
		want[f.Name], err = canonical.Canonical(f, v)
		if err != nil {
			return nil, err
		}
	}
	return want, nil
}

// decideRestore treats a record deleted in SalesCompel after the load last
// wrote it like an edit: kept in the bin, or restored with
// --on-conflict overwrite. The load's own delete moved written_at with the
// bin row's stamp, so a Salesforce undelete after a delta's delete passes.
func (l *Loader) decideRestore(ctx context.Context, b *rowBuilder, st records.Stamps, out *Outcome) error {
	written, known, err := b.ids.WrittenAt(ctx, b.tx, out.SourceID)
	if err != nil || !changedSince(st, written, known) {
		return err
	}
	out.TargetID, out.EditedAt, out.Fields = st.ID, &st.System, []string{"IsDeleted"}
	if l.opts.OnConflict != "overwrite" {
		out.Kind, out.Code = kindSkipped, codeConflictKept
		return nil
	}
	out.Code = codeConflictOverwritten
	return nil
}

// touchWritten follows one row's write: first the rows it restamped besides
// (filtered by TouchClean), then the records the load wrote itself.
func touchWritten(ctx context.Context, tx pgx.Tx, ids *IDMap, ops *records.Tx, targets ...string) error {
	if err := ids.TouchClean(ctx, tx, ops.TakeStamped()); err != nil {
		return err
	}
	return ids.Touch(ctx, tx, targets...)
}

// An overlap repeat stays unchanged even when a tenant edit moved the stamp.
// A tenant edit that matches the source is no conflict: only Salesforce's
// last-modified stamps are applied.
func (l *Loader) decideUpdate(ctx context.Context, b *rowBuilder, st records.Stamps, current, want map[string]any, out *Outcome) error {
	if sameValues(current, want, false) {
		if sameValues(current, want, true) {
			out.Kind = kindUnchanged
		}
		return nil
	}
	written, known, err := b.ids.WrittenAt(ctx, b.tx, out.SourceID)
	if err != nil {
		return err
	}
	if changedSince(st, written, known) {
		out.TargetID, out.EditedAt = st.ID, &st.System
		out.Fields = conflictColumns(current, want)
		if l.opts.OnConflict != "overwrite" {
			out.Kind, out.Code = kindSkipped, codeConflictKept
			return nil
		}
		out.Code = codeConflictOverwritten
	}
	return nil
}
