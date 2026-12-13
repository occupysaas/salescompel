package formula

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

type Env struct {
	Now  time.Time
	Zone *time.Location
}
type Result struct {
	Value any
	Err   bool
}

// Eval evaluates transient root rows in the caller's transaction.
func Eval(ctx context.Context, tx pgx.Tx, snap *metadata.Snapshot, c *Checked, object string, env Env, rows []map[string]any) ([]Result, error) {
	if len(rows) == 0 {
		return []Result{}, nil
	}
	obj, err := snap.Object(object)
	if err != nil {
		return nil, err
	}
	fields := evalFields(c)
	// Validate all input before running even the first batch.
	types := make(map[string]Type, len(obj.Fields))
	for _, f := range obj.Fields {
		if typ, ok := fieldTypes[f.Kind()]; ok {
			types[f.Name] = typ
		}
	}
	for i, row := range rows {
		for name, v := range row {
			if typ, known := types[name]; known && !validCell(typ, v) {
				return nil, fmt.Errorf("row %d field %s: unexpected %T", i, name, v)
			}
		}
	}
	r := NewTableResolver("r", env.Now, env.Zone, 1)
	r.Snapshot = snap
	expr, err := c.SQL(r)
	if err != nil {
		return nil, err
	}
	cols := []string{"ord", "tenant_id"}
	for _, f := range fields {
		cols = append(cols, pgx.Identifier{f.Column}.Sanitize())
	}
	value := "(x).v"
	switch c.Type {
	case TNumber:
		value = "trim_scale((x).v)::text"
	case TDate:
		value = "to_char((x).v,'YYYY-MM-DD')"
	}
	results := make([]Result, 0, len(rows))
	for batch := range slices.Chunk(rows, 500) {
		args := slices.Clone(r.Args())
		tuples := make([]string, len(batch))
		bind := func(v any, typ string) string {
			args = append(args, v)
			return "$" + strconv.Itoa(len(args)) + "::" + typ
		}
		for i, row := range batch {
			cells := []string{bind(i, "integer"), bind(snap.Tenant, "text")}
			for _, f := range fields {
				typ := fieldTypes[f.Kind()]
				v := row[f.Name]
				if dt, ok := v.(time.Time); ok && typ == TDate {
					v = dt.Format(time.DateOnly)
				}
				cells = append(cells, bind(v, scalarTypes[typ]))
			}
			tuples[i] = "(" + strings.Join(cells, ",") + ")"
		}
		query := "SELECT " + value + ",(x).e FROM (SELECT r.ord," + expr + " AS x FROM (VALUES " + strings.Join(tuples, ",") + ") AS r(" + strings.Join(cols, ",") + ")" + r.Joins() + " OFFSET 0) q ORDER BY ord"
		data, err := tx.Query(ctx, query, append([]any{pgx.QueryExecModeExec}, args...)...)
		if err != nil {
			return nil, err
		}
		results, err = pgx.AppendRows(results, data, func(row pgx.CollectableRow) (Result, error) {
			var res Result
			err := row.Scan(&res.Value, &res.Err)
			if dt, ok := res.Value.(time.Time); ok {
				res.Value = dt.UTC()
			}
			return res, err
		})
		if err != nil {
			return nil, err
		}
	}
	return results, nil
}

func evalFields(c *Checked) []metadata.Field {
	var fields []metadata.Field
	seen := map[string]bool{}
	for _, ref := range c.Reads {
		f := ref.Field
		if len(ref.Path) > 0 {
			f = ref.Path[0]
		}
		if f.Column != "" && !seen[f.Column] {
			fields = append(fields, f)
			seen[f.Column] = true
		}
	}
	return fields
}

func validCell(typ Type, v any) bool {
	switch v.(type) {
	case nil:
		return true
	case string:
		return typ != TBool
	case bool:
		return typ == TBool
	case time.Time:
		return typ == TDate || typ == TDateTime
	default:
		return false
	}
}
