package formula

import (
	"context"

	"salescompel/internal/metadata"
)

// EvalFields calculates formula fields of object over rows that needn't be in
// its table, such as a record's prior values. The results, by row and field,
// are the values a query of the same record shows. Parent records are read as
// they are stored now.
func EvalFields(ctx context.Context, q Querier, snap *metadata.Snapshot, object string, fields []metadata.Field, env Env, rows []map[string]any) ([][]any, error) {
	out := make([][]any, len(rows))
	for i := range out {
		out[i] = make([]any, len(fields))
	}
	var checks []*Checked
	var stored []metadata.Field
	var at []int
	for i, f := range fields {
		// The catalog lists only formulas that compile. A query shows any other as blank.
		if c, problems := Compile(snap, object, f.Formula.Source, FieldOptions(f)); c != nil && len(problems) == 0 {
			checks, stored, at = append(checks, c), append(stored, f), append(at, i)
		}
	}
	if len(checks) == 0 {
		return out, nil
	}
	read := map[string]bool{}
	for _, c := range checks {
		for _, ref := range c.Reads {
			f := ref.Field
			if len(ref.Path) > 0 {
				f = ref.Path[0]
			}
			read[f.Name] = true
		}
	}
	writes := make([]WriteRow, len(rows))
	for i, row := range rows {
		writes[i].New = make(map[string]any, len(read))
		for name := range read {
			writes[i].New[name] = row[name]
		}
	}
	results, err := evalAll(ctx, q, snap, checks, stored, object, env, writes)
	if err != nil {
		return nil, err
	}
	for i, row := range results {
		for j, r := range row {
			out[i][at[j]] = r.Value
		}
	}
	return out, nil
}
