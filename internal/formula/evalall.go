package formula

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"slices"
	"strings"
	"time"
)

// Querier runs a formula batch in the caller's database context.
type Querier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// WriteRow holds current and prior record values. EvalAll reads Old only for fields in Checked.Prior.
type WriteRow struct {
	New, Old map[string]any
	IsNew    bool
}

type batchResolver struct {
	*TableResolver
	prior map[string]string
}

func (r batchResolver) PriorColumn(path []metadata.Field, f metadata.Field) (string, error) {
	alias, ok := r.prior[f.Name]
	if len(path) > 0 || !ok {
		return "", fmt.Errorf("missing prior column for %s", f.Name)
	}
	return r.rootSQL + "." + pgx.Identifier{alias}.Sanitize(), nil
}
func (r batchResolver) IsNewColumn() string { return r.rootSQL + "." + writeNewColumn }

func normalizeCells(i int, row map[string]any, fields []metadata.Field, prefix string, cells map[string]*string) error {
	for name, v := range row {
		for _, f := range fields {
			if !strings.EqualFold(name, f.Name) {
				continue
			}
			if typ, known := cellKind(f.Kind()); known {
				if _, duplicate := cells[prefix+f.Name]; duplicate {
					return fmt.Errorf("row %d field %s supplied twice", i, f.Name)
				}
				cell, ok := cellText(typ, v)
				if !ok {
					return fmt.Errorf("row %d field %s: invalid value", i, f.Name)
				}
				cells[prefix+f.Name] = cell
			}
			break
		}
	}
	return nil
}

// EvalAll returns a matrix indexed by input row and then by check (results[row][check]).
func EvalAll(ctx context.Context, q Querier, snap *metadata.Snapshot, checks []*Checked, object string, env Env, rows []WriteRow) ([][]Result, error) {
	return evalAll(ctx, q, snap, checks, nil, object, env, rows)
}

// evalAll is EvalAll. With stored, the formula fields that checks belong to, a
// result is the field's stored form, as a query shows it, and an error is blank.
func evalAll(ctx context.Context, q Querier, snap *metadata.Snapshot, checks []*Checked, stored []metadata.Field, object string, env Env, rows []WriteRow) ([][]Result, error) {
	var reads []FieldRef
	var prior []metadata.Field
	r := batchResolver{NewTableResolver(snap, "r", env.Now, env.Zone, 1), map[string]string{}}
	if env.User != "" {
		r.BindUser(env.User)
	}
	for _, c := range checks {
		if c == nil {
			return nil, fmt.Errorf("missing checked formula")
		}
		if !strings.EqualFold(c.Object, object) {
			return nil, fmt.Errorf("formula compiled for %s, cannot evaluate on %s", c.Object, object)
		}
		reads = append(reads, c.Reads...)
		for _, f := range c.Prior {
			if _, ok := r.prior[f.Name]; !ok {
				r.prior[f.Name] = fmt.Sprintf("prior %d", len(prior))
				prior = append(prior, f)
			}
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	results := make([][]Result, 0, len(rows))
	if len(rows) == 0 {
		return results, nil
	}
	obj, err := snap.Object(object)
	if err != nil {
		return nil, err
	}
	fields := evalFields(reads)
	for _, f := range prior {
		f.Column = r.prior[f.Name]
		f.Name = "prior " + f.Name
		fields = append(fields, f)
	}
	normalized := make([]map[string]*string, len(rows))
	flags := make([]bool, len(rows))
	for i, row := range rows {
		cells := map[string]*string{}
		if err := normalizeCells(i, row.New, obj.Fields, "", cells); err != nil {
			return nil, err
		}
		if err := normalizeCells(i, row.Old, prior, "prior ", cells); err != nil {
			return nil, err
		}
		normalized[i] = cells
		flags[i] = row.IsNew
	}
	if len(checks) == 0 {
		for range rows {
			results = append(results, []Result{})
		}
		return results, nil
	}
	projections := []string{r.rootSQL + ".ord"}
	var outputs []string
	for i, c := range checks {
		expr, err := c.SQL(r)
		if err != nil {
			return nil, err
		}
		alias := fmt.Sprintf("x%d", i)
		projections = append(projections, expr+" AS "+alias)
		value := "(" + alias + ").v"
		if stored != nil {
			value = StoredSQL(stored[i], "(CASE WHEN ("+alias+").e THEN NULL ELSE "+value+" END)")
		}
		switch c.Type {
		case TNumber:
			value = "trim_scale(" + value + ")::text"
		case TDate:
			value = "to_char(" + value + ",'YYYY-MM-DD')"
		}
		outputs = append(outputs, value, "("+alias+").e")
	}
	// batchSource binds the tenant, ordinals, create flags, and one array per field.
	if len(r.Args())+3+len(fields) > 65535 {
		return nil, fmt.Errorf("formula batch has too many parameters")
	}
	for batch := range slices.Chunk(normalized, 500) {
		source, args := batchSource(r.Args(), snap.Tenant, fields, batch, flags[:len(batch)])
		flags = flags[len(batch):]
		sql := "SELECT " + strings.Join(outputs, ",") + " FROM (SELECT " + strings.Join(projections, ",") + " FROM " + source + " AS " + r.rootSQL + r.Joins() + " OFFSET 0) q ORDER BY ord"
		data, err := q.Query(ctx, sql, append([]any{pgx.QueryExecModeExec}, args...)...)
		if err != nil {
			return nil, err
		}
		results, err = pgx.AppendRows(results, data, func(row pgx.CollectableRow) ([]Result, error) {
			out := make([]Result, len(checks))
			dest := make([]any, 0, 2*len(out))
			for i := range out {
				dest = append(dest, &out[i].Value, &out[i].Err)
			}
			if err := row.Scan(dest...); err != nil {
				return nil, err
			}
			for i, res := range out {
				if dt, ok := res.Value.(time.Time); ok {
					out[i].Value = dt.UTC()
				}
			}
			return out, nil
		})
		if err != nil {
			return nil, err
		}
	}
	return results, nil
}

// cellKind is the type of a supplied cell. A multi-select picklist has no
// formula type of its own; its text value reaches INCLUDES as a picklist.
func cellKind(k fieldtype.Kind) (Type, bool) {
	if k == fieldtype.MultiselectPicklist {
		return TPicklist, true
	}
	typ, ok := fieldTypes[k]
	return typ, ok
}

// cellType is cellKind without the flag: an unknown kind reads as Number.
func cellType(k fieldtype.Kind) Type {
	typ, _ := cellKind(k)
	return typ
}
