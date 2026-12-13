package formula

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

type Env struct {
	Now  time.Time
	Zone *time.Location
}

// Result represents Date values as YYYY-MM-DD strings and DateTime values as UTC time.Time.
type Result struct {
	Value any
	Err   bool
}

// Eval evaluates transient root rows in the caller's transaction. Unknown row keys are ignored.
func Eval(ctx context.Context, tx pgx.Tx, snap *metadata.Snapshot, c *Checked, object string, env Env, rows []map[string]any) ([]Result, error) {
	if c == nil {
		return nil, fmt.Errorf("missing checked formula")
	}
	if !strings.EqualFold(c.Object, object) {
		return nil, fmt.Errorf("formula compiled for %s, cannot evaluate on %s", c.Object, object)
	}
	r := NewTableResolver(snap, "r", env.Now, env.Zone, 1)
	if r.err != nil {
		return nil, r.err
	}
	if len(rows) == 0 {
		return []Result{}, nil
	}
	obj, err := snap.Object(object)
	if err != nil {
		return nil, err
	}
	fields := evalFields(c)
	// Validate all input before running even the first batch.
	normalized := make([]map[string]*string, len(rows))
	for i, row := range rows {
		cells := make(map[string]*string, len(row))
		for name, v := range row {
			for _, f := range obj.Fields {
				if !strings.EqualFold(name, f.Name) {
					continue
				}
				if typ, known := fieldTypes[f.Kind()]; known {
					if _, duplicate := cells[f.Name]; duplicate {
						return nil, fmt.Errorf("row %d field %s supplied twice", i, f.Name)
					}
					cell, ok := cellText(typ, v)
					if !ok {
						return nil, fmt.Errorf("row %d field %s: invalid value", i, f.Name)
					}
					cells[f.Name] = cell
				}
				break
			}
		}
		normalized[i] = cells
	}
	expr, err := c.SQL(r)
	if err != nil {
		return nil, err
	}
	value := "(x).v"
	switch c.Type {
	case TNumber:
		value = "trim_scale((x).v)::text"
	case TDate:
		value = "to_char((x).v,'YYYY-MM-DD')"
	}
	results := make([]Result, 0, len(rows))
	for batch := range slices.Chunk(normalized, 500) {
		source, args := batchSource(r.Args(), snap.Tenant, fields, batch)
		query := "SELECT " + value + ",(x).e FROM (SELECT " + r.rootSQL + ".ord," + expr + " AS x FROM " + source + " AS " + r.rootSQL + r.Joins() + " OFFSET 0) q ORDER BY ord"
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

// batchSource binds one array per field. The ordinal array also drives batches
// for constant expressions that read no fields.
func batchSource(initial []any, tenant string, fields []metadata.Field, rows []map[string]*string) (string, []any) {
	args := append(slices.Clone(initial), tenant)
	tenantArg := fmt.Sprintf("$%d::text", len(args))
	ord := make([]int32, len(rows))
	for i := range ord {
		ord[i] = int32(i)
	}
	args = append(args, ord)
	arrays := []string{fmt.Sprintf("$%d::integer[]", len(args))}
	cols := []string{"ord"}
	for _, f := range fields {
		values := make([]*string, len(rows))
		for i, row := range rows {
			values[i] = row[f.Name]
		}
		args = append(args, values)
		arrays = append(arrays, fmt.Sprintf("$%d::text[]::%s[]", len(args), scalarTypes[fieldTypes[f.Kind()]]))
		cols = append(cols, pgx.Identifier{f.Column}.Sanitize())
	}
	return "(SELECT " + tenantArg + " AS tenant_id,u.* FROM unnest(" + strings.Join(arrays, ",") + ") AS u(" + strings.Join(cols, ",") + "))", args
}

var decimalCell = regexp.MustCompile(`^[+-]?([0-9]{1,40}(\.[0-9]{0,40})?|\.[0-9]{1,40})$`)

func cellText(typ Type, value any) (*string, bool) {
	var text string
	switch v := value.(type) {
	case nil:
		return nil, true
	case json.Number:
		if typ != TNumber {
			return nil, false
		}
		return cellText(typ, v.String())
	case string:
		if !utf8.ValidString(v) || strings.IndexByte(v, 0) >= 0 {
			return nil, false
		}
		text = v
		switch typ {
		case TNumber:
			if !decimalCell.MatchString(v) {
				return nil, false
			}
		case TDate:
			d, err := time.Parse(time.DateOnly, v)
			if err != nil || d.Year() == 0 {
				return nil, false
			}
		case TDateTime:
			dt, err := time.Parse(time.RFC3339Nano, v)
			if err != nil {
				return nil, false
			}
			return cellText(typ, dt)
		case TBool:
			return nil, false
		}
	case bool:
		if typ != TBool {
			return nil, false
		}
		text = strconv.FormatBool(v)
	case time.Time:
		switch typ {
		case TDate:
			text = v.Format(time.DateOnly)
		case TDateTime:
			v = v.UTC()
			text = v.Format(time.RFC3339Nano)
		default:
			return nil, false
		}
		if v.Year() < 1 || v.Year() > 9999 {
			return nil, false
		}
	default:
		return nil, false
	}
	return &text, true
}
