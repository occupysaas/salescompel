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

// Env holds the inputs a formula reads besides the row. User is the running
// user's id, which user globals ($User, $Profile, $UserRole) read.
type Env struct {
	Now  time.Time
	Zone *time.Location
	User string
}

// Result represents Date values as YYYY-MM-DD strings and DateTime values as UTC time.Time.
type Result struct {
	Value any
	Err   bool
}

// Eval evaluates transient root rows in the caller's transaction. Unknown row keys are ignored.
func Eval(ctx context.Context, tx pgx.Tx, snap *metadata.Snapshot, c *Checked, object string, env Env, rows []map[string]any) ([]Result, error) {
	writes := make([]WriteRow, len(rows))
	for i, row := range rows {
		writes[i].New = row
	}
	matrix, err := EvalAll(ctx, tx, snap, []*Checked{c}, object, env, writes)
	if err != nil {
		return nil, err
	}
	results := make([]Result, len(matrix))
	for i, row := range matrix {
		results[i] = row[0]
	}
	return results, nil
}

func evalFields(reads []FieldRef) []metadata.Field {
	var fields []metadata.Field
	seen := map[string]bool{}
	for _, ref := range reads {
		f := ref.Field
		if len(ref.Path) > 0 {
			f = ref.Path[0]
		}
		if f.Column != "" && f.Formula == nil && !seen[f.Column] {
			fields = append(fields, f)
			seen[f.Column] = true
		}
	}
	return fields
}

const writeNewColumn = `"write new"`

// batchSource binds one array per field. The ordinal array also drives batches
// for constant expressions that read no fields.
func batchSource(initial []any, tenant string, fields []metadata.Field, rows []map[string]*string, isNew []bool) (string, []any) {
	args := append(slices.Clone(initial), tenant)
	tenantArg := fmt.Sprintf("$%d::text", len(args))
	ord := make([]int32, len(rows))
	for i := range ord {
		ord[i] = int32(i)
	}
	args = append(args, ord)
	arrays := []string{fmt.Sprintf("$%d::integer[]", len(args))}
	cols := []string{"ord"}
	args = append(args, isNew)
	arrays = append(arrays, fmt.Sprintf("$%d::boolean[]", len(args)))
	cols = append(cols, writeNewColumn)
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
