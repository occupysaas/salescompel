package soql

import (
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// Statement is a parameterized SQL query safe to log: SQL contains $n
// placeholders, never literal values.
type Statement struct {
	SQL  string
	Args []any
}

// Plan is a compiled query with the metadata the shaper needs.
// Compile returns *Plan (rather than bare Statement) because the shaper
// needs JoinIDs, PathAlias and Compound alongside the SQL.
type Plan struct {
	Stmt      Statement
	Columns   []BoundColumn
	JoinIDs   map[string]int           // join alias -> SQL result index of hidden id
	PathAlias map[string]string        // path key -> join alias
	Compound  map[int][]metadata.Field // column index -> compound component fields
	LimitArg  int                      // index into Stmt.Args of the LIMIT parameter
	RootID    *int                     // hidden root id for child grouping or FOR VIEW
}

type joinSpec struct {
	alias string
	table string
	on    string
}

type compiler struct {
	joins   []joinSpec
	joinMap map[string]string
	args    []any
	nJoin   int
	access  *policy.Principal // nil compiles without sharing (catalog-only callers)
	// formulas is nil for a query bound without a catalog: its formula
	// fields read as null (source_formula.go).
	formulas *FormulaEnv
	// usedFormulas are the formula fields the statement names; nil
	// calculates every formula field of each object read.
	usedFormulas map[string]bool
}

// Compile turns a bound query into a parameterized SQL statement.
// spec: soql-01
func Compile(b *Bound) (*Plan, error) {
	if b == nil {
		return nil, malformed("empty bound query")
	}
	c := &compiler{joinMap: map[string]string{}, access: b.Access, formulas: b.Formulas, usedFormulas: usedFormulaFields(b)}
	return c.compile(b)
}

func (c *compiler) compile(b *Bound) (*Plan, error) {
	root := "r"
	tenantArg := c.addArg(b.Object.Tenant)
	pageArg := c.pageArg(b)

	// Compile WHERE and ORDER BY first so ensureJoin runs before FROM is built.
	// Locator pages use captured IDs, never the re-evaluated user WHERE. spec: page-01
	where := fmt.Sprintf("%s.tenant_id=$%d", root, tenantArg)
	if b.Where != nil && b.PageIDs == nil {
		w, err := c.compileExpr(b.Where, root, b.Object)
		if err != nil {
			return nil, err
		}
		where += " AND (" + w + ")"
	}
	if b.PageIDs != nil {
		where += fmt.Sprintf(" AND %s.id = ANY($%d::text[])", root, pageArg)
	}
	if b.RestrictIDs != nil {
		where += fmt.Sprintf(" AND %s.id = ANY($%d::text[])", root, c.addArg(b.RestrictIDs))
	}
	if b.RestrictSQL != nil {
		restriction, err := c.compileRestriction(root, b.RestrictSQL)
		if err != nil {
			return nil, err
		}
		where += " AND " + restriction
	}
	// Locator pages re-apply sharing too: a record hidden since capture is
	// dropped (fail closed, D34 spec Enforcement).
	where += c.shareAnd(root, b.Object)
	var order string
	if b.PageIDs != nil {
		// Stored membership order wins; the binder already validated ORDER BY,
		// so a page must not compile (and discard) expression parameters.
		order = fmt.Sprintf("array_position($%d::text[], %s.id::text)", pageArg, root)
	} else {
		var err error
		order, err = c.compileOrder(b.Order, root, b.Object, b.GroupBy, b.Aggregate)
		if err != nil {
			return nil, err
		}
	}
	group, err := c.compileGroupBy(b.GroupBy, root)
	if err != nil {
		return nil, err
	}
	having := ""
	if b.Having != nil {
		having, err = c.compileExpr(b.Having, root, b.Object)
		if err != nil {
			return nil, err
		}
	}

	selParts, compound, joinIDs, err := c.compileSelection(b, root)
	if err != nil {
		return nil, err
	}
	var rootID *int
	if len(b.Children) > 0 || (b.ForView && !b.Aggregate && !b.CountOnly) {
		idx := len(selParts)
		rootID = &idx
		selParts = append(selParts, root+".id")
	}

	from := c.sourceFor(b.Object, b.IncludeDeleted) + " " + root
	for _, js := range c.joins {
		from += " LEFT JOIN " + js.table + " " + js.alias + " ON " + js.on
	}

	sql := "SELECT " + strings.Join(selParts, ",") + " FROM " + from + " WHERE " + where
	if group != "" {
		sql += " GROUP BY " + group
	}
	if having != "" {
		sql += " HAVING " + having
	}
	if order != "" {
		sql += " ORDER BY " + order
	} else if !b.Aggregate {
		sql += " ORDER BY " + root + ".id"
	}

	limit := 2000
	if b.Aggregate {
		limit = maxAggregateGroups
	}
	if b.Limit != nil {
		limit = *b.Limit
	}
	limitArg := c.addArg(limit)
	sql += fmt.Sprintf(" LIMIT $%d", limitArg)
	if b.Offset != nil {
		sql += fmt.Sprintf(" OFFSET $%d", c.addArg(*b.Offset))
	}

	pathAlias := map[string]string{}
	for k, v := range c.joinMap {
		pathAlias[k] = v
	}
	return &Plan{
		Stmt:      Statement{SQL: sql, Args: c.args},
		Columns:   b.Columns,
		JoinIDs:   joinIDs,
		PathAlias: pathAlias,
		Compound:  compound,
		LimitArg:  limitArg - 1, // zero-based index into Args
		RootID:    rootID,
	}, nil
}

func (c *compiler) compileSelection(b *Bound, root string) ([]string, map[int][]metadata.Field, map[string]int, error) {
	var parts []string
	compound := map[int][]metadata.Field{}
	for i, col := range b.Columns {
		ownerObj := b.Object
		owner := root
		if len(col.Path) > 0 {
			alias, err := c.ensureJoin(root, col.Path)
			if err != nil {
				return nil, nil, nil, err
			}
			owner = alias
			ownerObj = col.Path[len(col.Path)-1].Object
		}
		if col.Field.Compound() {
			comps, exprs, err := c.compoundExprs(owner, ownerObj, col.Field)
			if err != nil {
				return nil, nil, nil, err
			}
			compound[i] = comps
			parts = append(parts, exprs...)
			continue
		}
		parts = append(parts, c.selectFieldExpr(owner, BoundValue{
			Path: col.Path, Field: col.Field, Agg: col.Agg, Func: col.Func, Label: col.Label, To: col.To, Corporate: col.Corporate,
		}))
	}
	joinIDs := map[string]int{}
	base := len(parts)
	for i, js := range c.joins {
		if b.Aggregate {
			// MIN(id) is legal under GROUP BY and stays NULL when the left
			// join missed, preserving null parent paths in the shaper.
			parts = append(parts, "MIN("+js.alias+".id)")
		} else {
			parts = append(parts, js.alias+".id")
		}
		joinIDs[js.alias] = base + i
	}
	return parts, compound, joinIDs, nil
}

type childPlan struct {
	stmt Statement
	plan *Plan
}

// CompileChild compiles one child query for all parent IDs on a parent page.
// ROW_NUMBER applies LIMIT independently to each parent and leaves one extra
// row at the candidate ceiling so the executor can reject overflow.
// spec: child-01
func CompileChild(child BoundChild, parentIDs []string) (Statement, error) {
	plan, err := compileChildPlan(child, parentIDs)
	if err != nil {
		return Statement{}, err
	}
	return plan.stmt, nil
}

func compileChildPlan(child BoundChild, parentIDs []string) (*childPlan, error) {
	b := child.Query
	if b == nil {
		return nil, malformed("empty child query")
	}
	var refField metadata.Field
	for _, field := range b.Object.Fields {
		if strings.EqualFold(field.Name, child.Relationship.Field) {
			refField = field
			break
		}
	}
	if refField.Column == "" {
		return nil, contract.FieldProblem("INVALID_FIELD", "Field is unavailable", child.Relationship.Field)
	}
	root := "r"
	c := &compiler{joinMap: map[string]string{}, access: b.Access, formulas: b.Formulas, usedFormulas: usedFormulaFields(b)}
	tenantArg := c.addArg(b.Object.Tenant)
	parentsArg := c.addArg(parentIDs)
	ref := root + "." + pgx.Identifier{refField.Column}.Sanitize()
	where := fmt.Sprintf("%s.tenant_id=$%d AND %s = ANY($%d::text[])", root, tenantArg, ref, parentsArg)
	where += c.shareAnd(root, b.Object)
	if b.Where != nil {
		w, err := c.compileExpr(b.Where, root, b.Object)
		if err != nil {
			return nil, err
		}
		where += " AND (" + w + ")"
	}
	order, err := c.compileOrder(b.Order, root, b.Object, nil, false)
	if err != nil {
		return nil, err
	}
	if order == "" {
		order = root + ".id"
	}
	parts, compound, joinIDs, err := c.compileSelection(b, root)
	if err != nil {
		return nil, err
	}
	baseParts := append([]string{ref + " AS __parent_id"}, parts...)
	baseParts = append(baseParts, "ROW_NUMBER() OVER (PARTITION BY "+ref+" ORDER BY "+order+") AS __child_rank")

	from := c.sourceFor(b.Object, b.IncludeDeleted) + " " + root
	for _, js := range c.joins {
		from += " LEFT JOIN " + js.table + " " + js.alias + " ON " + js.on
	}
	baseSQL := "SELECT " + strings.Join(baseParts, ",") + " FROM " + from + " WHERE " + where
	fetch := maxChildRows + 1
	if b.Limit != nil && *b.Limit <= maxChildRows {
		fetch = *b.Limit
	}
	rankArg := c.addArg(fetch)
	sql := "SELECT * FROM (" + baseSQL + ") __children WHERE __child_rank <= $" + itoa(rankArg) +
		" ORDER BY __parent_id,__child_rank"
	return &childPlan{
		stmt: Statement{SQL: sql, Args: c.args},
		plan: &Plan{Columns: b.Columns, JoinIDs: joinIDs, PathAlias: c.joinMap, Compound: compound},
	}, nil
}

func (c *compiler) compoundExprs(owner string, obj metadata.Object, f metadata.Field) ([]metadata.Field, []string, error) {
	var comps []metadata.Field
	var exprs []string
	for _, name := range f.Options.Components {
		var cf metadata.Field
		found := false
		for _, cand := range obj.Fields {
			if strings.EqualFold(cand.Name, name) {
				cf, found = cand, true
				break
			}
		}
		if !found {
			return nil, nil, contract.FieldProblem("INVALID_FIELD", "Field is unavailable", name)
		}
		comps = append(comps, cf)
		exprs = append(exprs, SelectExpression(owner, cf))
	}
	return comps, exprs, nil
}

// fieldExpr renders an ORDER BY value. Plain fields use the SELECT projection
// form, while aggregates and functions stay raw so ordering and grouping are
// exact.
func (c *compiler) fieldExpr(owner string, v BoundValue) string {
	if v.Agg != "" {
		return aggExpr(owner, v)
	}
	if v.Func != "" {
		return c.funcExpr(owner, v)
	}
	return SelectExpression(owner, v.Field)
}

// selectFieldExpr renders a SELECT-list value. Numeric aggregates are cast to
// text so WireValue can encode them exactly with DecimalJSON; predicates keep
// the raw numeric expression. spec: soql-05
func (c *compiler) selectFieldExpr(owner string, v BoundValue) string {
	if v.Agg != "" {
		expr := aggExpr(owner, v)
		if numericAggregate(v) {
			return "(" + expr + ")::text"
		}
		return expr
	}
	if v.Func != "" {
		return c.funcExpr(owner, v)
	}
	return SelectExpression(owner, v.Field)
}

func aggExpr(owner string, v BoundValue) string {
	col := owner + "." + pgx.Identifier{v.Field.Column}.Sanitize()
	switch v.Agg {
	case "COUNT":
		if v.Field.Name == "" {
			return "COUNT(*)"
		}
		return "COUNT(" + col + ")"
	case "COUNT_DISTINCT":
		return "COUNT(DISTINCT " + col + ")"
	default:
		if v.Corporate {
			col = corporateSQL(owner, v.Field)
		}
		return v.Agg + "(" + col + ")"
	}
}

// funcExpr renders a toLabel or date-function result. spec: soql-02, soql-05
func (c *compiler) funcExpr(owner string, v BoundValue) string {
	col := owner + "." + pgx.Identifier{v.Field.Column}.Sanitize()
	if v.Func == ConvertCurrency {
		return c.convertSQL(owner, v)
	}
	if v.Label {
		return c.labelExpr(col, v.Field)
	}
	if v.Field.Kind() == fieldtype.Date {
		// A Date value is already a calendar day; a time-zone round trip would
		// depend on the session TimeZone.
		return dateFuncSQLDate(v.Func, col)
	}
	return dateFuncSQL(v.Func, col)
}

// labelExpr maps picklist API values to their tenant labels. Values and labels
// are metadata, not query text, but stay parameters so no literal is inlined.
func (c *compiler) labelExpr(col string, f metadata.Field) string {
	if len(f.PicklistValues) == 0 {
		return col
	}
	if f.Kind() == fieldtype.MultiselectPicklist {
		return c.multiLabelExpr(col, f)
	}
	var b strings.Builder
	b.WriteString("CASE ")
	b.WriteString(col)
	for _, pv := range f.PicklistValues {
		label := pv.Label
		if label == "" {
			label = pv.Value
		}
		b.WriteString(" WHEN $")
		b.WriteString(itoa(c.addArg(pv.Value)))
		b.WriteString(" THEN $")
		b.WriteString(itoa(c.addArg(label)))
	}
	b.WriteString(" ELSE ")
	b.WriteString(col)
	b.WriteString(" END")
	return b.String()
}

// multiLabelExpr maps every element of a semicolon-joined multi-select value,
// preserving order and falling back to the API value for unlisted elements.
func (c *compiler) multiLabelExpr(col string, f metadata.Field) string {
	var values strings.Builder
	for i, pv := range f.PicklistValues {
		label := pv.Label
		if label == "" {
			label = pv.Value
		}
		if i > 0 {
			values.WriteString(",")
		}
		values.WriteString("($")
		values.WriteString(itoa(c.addArg(pv.Value)))
		values.WriteString("::text,$")
		values.WriteString(itoa(c.addArg(label)))
		values.WriteString("::text)")
	}
	return "(SELECT string_agg(COALESCE(m.label,u.e),';' ORDER BY u.ord) FROM unnest(string_to_array(" +
		col + ",';')) WITH ORDINALITY AS u(e,ord) LEFT JOIN (VALUES " + values.String() +
		") AS m(value,label) ON m.value=u.e)"
}

func (c *compiler) ensureJoin(root string, path []PathStep) (string, error) {
	if len(path) == 0 {
		return root, nil
	}
	key := pathKeyOf(path)
	if alias, ok := c.joinMap[key]; ok {
		return alias, nil
	}
	prev := root
	for i, step := range path {
		prefix := pathKeyOf(path[:i+1])
		if alias, ok := c.joinMap[prefix]; ok {
			prev = alias
			continue
		}
		c.nJoin++
		alias := fmt.Sprintf("p%d", c.nJoin)
		refCol := pgx.Identifier{step.Via.Column}.Sanitize()
		on := fmt.Sprintf("%s.tenant_id = %s.tenant_id AND %s.id = %s.%s", alias, root, alias, prev, refCol)
		// A parent the user can't read joins as null (D34-26).
		var table string
		if step.Object.Name == "Name" {
			table = "LATERAL " + c.polySource(step.Via, root+".tenant_id", prev+"."+refCol)
			on = "TRUE" // each branch holds the condition
		} else {
			table = c.source(step.Object)
			on += c.shareAnd(alias, step.Object)
		}
		c.joins = append(c.joins, joinSpec{alias: alias, table: table, on: on})
		c.joinMap[prefix] = alias
		prev = alias
	}
	return c.joinMap[key], nil
}

func (c *compiler) addArg(v any) int {
	c.args = append(c.args, v)
	return len(c.args)
}
