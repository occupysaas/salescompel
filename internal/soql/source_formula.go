package soql

import (
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
)

// Formula field sources (Plan 61). A formula field has no table column. A
// query reads an object with formula fields from a source that adds one
// calculated column per field, so SELECT, WHERE, ORDER BY and parent paths
// treat it like any other field. The database evaluates only the columns a
// query uses.

// FormulaEnv is what a formula needs besides the row: the catalog its
// parent paths resolve in, the query's instant and the running user's zone.
type FormulaEnv struct {
	Catalog *metadata.Snapshot
	Now     time.Time
	Zone    *time.Location
	// User is the running user's id, which user globals ($User, $Profile,
	// $UserRole) read. A formula that reads one reads as null without it.
	User string
	// foreign marks a principal of another tenant than the catalog's: a
	// global or VLOOKUP then reads as null rather than across tenants.
	foreign bool
}

// formulaEnv is one environment for the whole statement, so every formula
// in it sees the same instant.
func (b *binder) formulaEnv() *FormulaEnv {
	if b.env == nil {
		b.env = &FormulaEnv{Catalog: &b.snap, Now: b.now(), Zone: b.p.Location, User: b.p.User}
		if b.p.Tenant != b.snap.Tenant {
			b.env.User, b.env.foreign = "", true
		}
	}
	return b.env
}

func hasFormulas(o metadata.Object) bool {
	for _, f := range o.Fields {
		if f.Formula != nil {
			return true
		}
	}
	return false
}

func formulaKey(object, field string) string { return strings.ToLower(object + "." + field) }

// usedFormulaFields lists the formula fields a bound statement names, in
// its select list, filters, grouping, ordering, child subqueries and
// semi-joins, as object.field keys.
func usedFormulaFields(b *Bound) map[string]bool {
	used := map[string]bool{}
	var walk func(*Bound)
	value := func(b *Bound, path []PathStep, f metadata.Field) {
		if f.Formula == nil {
			return
		}
		object := b.Object.Name
		if len(path) > 0 {
			object = path[len(path)-1].Object.Name
		}
		used[formulaKey(object, f.Name)] = true
	}
	var expr func(*Bound, BoundExpr)
	expr = func(b *Bound, e BoundExpr) {
		switch x := e.(type) {
		case *BoundAnd:
			for _, item := range x.Items {
				expr(b, item)
			}
		case *BoundOr:
			for _, item := range x.Items {
				expr(b, item)
			}
		case *BoundNot:
			expr(b, x.Expr)
		case *BoundCmp:
			value(b, x.Left.Path, x.Left.Field)
		case *BoundIn:
			value(b, x.Left.Path, x.Left.Field)
			walk(x.Semi)
		case *BoundIncludes:
			value(b, x.Left.Path, x.Left.Field)
		}
	}
	walk = func(b *Bound) {
		if b == nil {
			return
		}
		for _, col := range b.Columns {
			value(b, col.Path, col.Field)
		}
		for _, v := range b.GroupBy {
			value(b, v.Path, v.Field)
		}
		for _, o := range b.Order {
			value(b, o.Value.Path, o.Value.Field)
		}
		expr(b, b.Where)
		expr(b, b.Having)
		for _, child := range b.Children {
			walk(child.Query)
		}
	}
	walk(b)
	return used
}

// formulaSource wraps base with the calculated columns of o's formula
// fields. Only the fields the statement names are calculated; the others
// are null columns, so a query pays for the formulas it uses. A formula
// that can't be compiled here also reads as null: the catalog only lists
// formulas the engine accepted, so that is a query compiled without a
// formula environment.
func (c *compiler) formulaSource(o metadata.Object, base string) string {
	r := &formulaResolver{c: c, aliases: map[string]string{}}
	cols := []string{"sc_f.*"}
	for _, f := range o.Fields {
		if f.Formula == nil {
			continue
		}
		value := formulaNull[f.Kind()]
		if c.usedFormulas == nil || c.usedFormulas[formulaKey(o.Name, f.Name)] {
			value = r.value(o, f)
		}
		cols = append(cols, value+" AS "+pgx.Identifier{f.Column}.Sanitize())
	}
	return "(SELECT " + strings.Join(cols, ",") + " FROM " + base + " sc_f" + r.joins.String() + ")"
}

// formulaResolver binds a formula's columns to the source's row (sc_f) and
// its parent rows, and its literals to the query's parameters.
type formulaResolver struct {
	c       *compiler
	aliases map[string]string
	joins   strings.Builder
	err     error // a user global with no user bound; value reads null
}

func (r *formulaResolver) Arg(v any) string { return "$" + itoa(r.c.addArg(v)) }
func (r *formulaResolver) Now() string      { return r.Arg(r.c.formulas.Now.UTC()) + "::timestamptz" }
func (r *formulaResolver) Zone() string {
	zone := r.c.formulas.Zone
	if zone == nil {
		zone = time.UTC
	}
	return r.Arg(zone.String()) + "::text"
}

// Tenant binds the catalog's tenant, which globals filter on.
func (r *formulaResolver) Tenant() string {
	if r.c.formulas.foreign {
		if r.err == nil {
			r.err = fmt.Errorf("formula reads the tenant, but the principal is of another tenant")
		}
		return "NULL::text"
	}
	return r.Arg(r.c.formulas.Catalog.Tenant) + "::text"
}

// User binds the running user, or records a configuration error.
func (r *formulaResolver) User() string {
	if r.c.formulas.User == "" {
		if r.err == nil {
			r.err = fmt.Errorf("formula reads the running user, but no user is bound")
		}
		return "NULL::text"
	}
	return r.Arg(r.c.formulas.User) + "::text"
}

func (r *formulaResolver) Column(path []metadata.Field, f metadata.Field) (string, error) {
	prev, key := "sc_f", ""
	for _, step := range path {
		key += "." + strings.ToLower(step.Name)
		if alias, ok := r.aliases[key]; ok {
			prev = alias
			continue
		}
		if len(step.ReferenceTo) != 1 {
			return "", fmt.Errorf("ambiguous relationship %s", step.Name)
		}
		parent, err := r.c.formulas.Catalog.Object(step.ReferenceTo[0])
		if err != nil {
			return "", err
		}
		alias := "sc_f" + itoa(len(r.aliases)+1)
		fmt.Fprintf(&r.joins, " LEFT JOIN %s %s ON %s.tenant_id=sc_f.tenant_id AND %s.id=%s.%s", parent.TableSQL(), alias, alias, alias, prev, pgx.Identifier{step.Column}.Sanitize())
		r.aliases[key] = alias
		prev = alias
	}
	return prev + "." + pgx.Identifier{f.Column}.Sanitize(), nil
}

var formulaNull = map[fieldtype.Kind]string{
	fieldtype.Number: "NULL::numeric", fieldtype.Currency: "NULL::numeric", fieldtype.Percent: "NULL::numeric",
	fieldtype.Text: "NULL::text", fieldtype.Date: "NULL::date", fieldtype.DateTime: "NULL::timestamptz", fieldtype.Checkbox: "false",
}

// value is the SQL of one formula field's stored form: what a column of the
// field's type would hold. A runtime error reads as blank, and as false for
// a checkbox (docs/compat D60-01). A number is rounded to the field's
// scale, half away from zero; a percent is held as shown (0.25 is 25).
func (r *formulaResolver) value(o metadata.Object, f metadata.Field) string {
	null := formulaNull[f.Kind()]
	if r.c.formulas == nil || r.c.formulas.Catalog == nil {
		return null
	}
	checked, problems := formula.Compile(r.c.formulas.Catalog, o.Name, f.Formula.Source, formula.FieldOptions(f))
	if len(problems) > 0 {
		return null
	}
	r.err = nil
	bound := len(r.c.args)
	expr, err := checked.SQL(r)
	if err == nil {
		err = r.err
	}
	if err != nil {
		// Drop the arguments the failed formula bound: the statement no
		// longer refers to them.
		r.c.args = r.c.args[:bound]
		return null
	}
	// OFFSET 0 keeps the composite from being expanded into one evaluation
	// per attribute.
	v := "(SELECT CASE WHEN (sc_x.c).e THEN NULL ELSE (sc_x.c).v END FROM (SELECT " + expr + " AS c OFFSET 0) sc_x)"
	switch k := f.Kind(); {
	case k == fieldtype.Percent:
		return "round(" + v + "*100," + itoa(f.Scale) + ")"
	case k.Numeric():
		return "round(" + v + "," + itoa(f.Scale) + ")"
	case k == fieldtype.Checkbox:
		return "COALESCE(" + v + ",false)"
	case k == fieldtype.Text:
		return "NULLIF(" + v + ",'')"
	}
	return v
}
