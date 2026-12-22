package load

import (
	"context"
	"slices"
	"time"

	"salescompel/internal/canonical"
	"salescompel/internal/records"
)

func changedSince(st records.Stamps, written time.Time, known bool) bool {
	return known && st.System.After(written)
}

// Compare only the columns supplied by the source. Both maps contain
// canonical text, so differences in CSV and database formatting disappear.
func sameValues(current, data map[string]any) bool {
	for name, value := range data {
		if current[name] != value {
			return false
		}
	}
	return true
}

func conflictColumns(current, data map[string]any) []string {
	var names []string
	for name, value := range data {
		if current[name] != value {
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

// An overlap repeat stays unchanged even when a tenant edit moved the stamp.
func (l *Loader) decideUpdate(ctx context.Context, b *rowBuilder, st records.Stamps, current, want map[string]any, out *Outcome) error {
	if sameValues(current, want) {
		out.Kind = kindUnchanged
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
