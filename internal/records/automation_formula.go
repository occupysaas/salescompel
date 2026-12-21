package records

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"salescompel/internal/formula"
)

// CalculateFormulas sets the named formula fields in rows of object's stored
// values. The table has no column for them, so StoredRecord leaves them null.
// It runs one query for all rows, outside the governor limits, and none
// without formula fields. Other names are ignored.
func (a *Automation) CalculateFormulas(ctx context.Context, object string, names []string, now time.Time, rows []map[string]any) error {
	o, err := a.principal.Catalog.Object(object)
	if err != nil {
		return err
	}
	var fields []Field
	for _, f := range o.Fields {
		if f.Formula == nil {
			continue
		}
		for _, name := range names {
			if strings.EqualFold(name, f.Name) {
				fields = append(fields, f)
				break
			}
		}
	}
	if len(fields) == 0 || len(rows) == 0 {
		return nil
	}
	env := formula.Env{Now: now, Zone: a.principal.Location, User: a.principal.User}
	results, err := formula.EvalFields(ctx, a.db, a.principal.Catalog, o.Name, fields, env, rows)
	if err != nil {
		return dbError(err)
	}
	for i, row := range rows {
		for j, f := range fields {
			v := results[i][j]
			// The form that the stored fields of a row have.
			switch x := v.(type) {
			case time.Time:
				v = x.Format(time.RFC3339Nano)
			case string:
				if f.Kind().Numeric() {
					v = json.Number(x)
				}
			}
			row[f.Name] = v
		}
	}
	return nil
}
