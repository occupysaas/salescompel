package platform

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"salescompel/internal/fieldtype"
	gql "salescompel/internal/graphql"
	"salescompel/internal/metadata"
	soqleng "salescompel/internal/soql"
)

// gqlPage is one record connection compiled from its arguments and selection:
// the SOQL statement plus what the response needs beyond the rows.
type gqlPage struct {
	first           int
	offset          int
	query           *soqleng.Query
	wantsTotal      bool
	wantsAggregate  bool
	aggregateFields map[string][]string // field name to sum/avg/min/max
}

// gqlFields flattens a selection set for a named type.
func gqlFields(ctx *gql.Context, selections []gql.Selection, typeName string) ([]*gql.CollectedField, error) {
	return ctx.CollectFields(selections, typeName)
}

// gqlFind returns a collected field by name, or nil.
func gqlFind(fields []*gql.CollectedField, name string) *gql.CollectedField {
	for _, f := range fields {
		if f.Field.Name == name {
			return f
		}
	}
	return nil
}

// planPage compiles a connection's arguments and node selection into SOQL.
func (b *gqlBuilder) planPage(ctx *gql.Context, o metadata.Object, args map[string]any, sel []gql.Selection) (*gqlPage, error) {
	if err := chargeQuery(ctx); err != nil {
		return nil, err
	}
	page := &gqlPage{aggregateFields: map[string][]string{}}
	page.first = gqlFirst(args)
	if after, ok := args["after"].(string); ok && after != "" {
		n, err := gqlDecodeCursor(after)
		if err != nil {
			return nil, gqlErr("INVALID_CURSOR", "The after cursor is not valid")
		}
		page.offset = n
	}
	connFields, err := gqlFields(ctx, sel, b.connection(o).Name())
	if err != nil {
		return nil, err
	}
	nodeSelections := []gql.Selection(nil)
	if edge := gqlFind(connFields, "edges"); edge != nil {
		edgeFields, err := gqlFields(ctx, edge.Selections, b.edges[o.Name].Name())
		if err != nil {
			return nil, err
		}
		if node := gqlFind(edgeFields, "node"); node != nil {
			nodeSelections = node.Selections
		}
	}
	if gqlFind(connFields, "totalCount") != nil {
		page.wantsTotal = true
	}
	if agg := gqlFind(connFields, "aggregate"); agg != nil {
		page.wantsAggregate = true
		if err := b.planAggregate(page, ctx, o, agg.Selections); err != nil {
			return nil, err
		}
	}

	q := &soqleng.Query{From: soqleng.Name(o.Name)}
	limit := page.first + 1
	q.Limit = &limit
	if page.offset > 0 {
		offset := page.offset
		q.Offset = &offset
	}
	if q.Where, err = b.whereExpr(ctx, o, args["where"]); err != nil {
		return nil, err
	}
	if q.OrderBy, err = b.orderItems(ctx, o, args["orderBy"]); err != nil {
		return nil, err
	}
	if page.offset > 0 && len(q.OrderBy) == 0 {
		// Offset paging needs a stable order.
		q.OrderBy = []soqleng.OrderItem{{Value: &soqleng.FieldRef{Path: []string{"Id"}}}}
	}
	count := 0
	items, err := b.selectItems(ctx, o, nodeSelections, nil, 0, &count)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		items = []soqleng.SelectItem{&soqleng.FieldRef{Path: []string{"Id"}}}
	}
	q.Select = items
	page.query = q
	return page, nil
}

// gqlFirst reads the page size, clamped to the supported bounds.
func gqlFirst(args map[string]any) int {
	n, _ := args["first"].(int)
	if n <= 0 {
		return gqlDefaultPageSize
	}
	if n > gqlMaxPageSize {
		return gqlMaxPageSize
	}
	return n
}

// selectItems maps node fields to SOQL select items, following relationship
// selections into parent paths and, at the top level, child subqueries.
func (b *gqlBuilder) selectItems(ctx *gql.Context, o metadata.Object, sels []gql.Selection, prefix []string, depth int, count *int) ([]soqleng.SelectItem, error) {
	if depth > gqlMaxFieldDepth {
		return nil, gqlErr("QUERY_TOO_COMPLEX", "The query is too deep")
	}
	fields, err := gqlFields(ctx, sels, b.nodeType(o).Name())
	if err != nil {
		return nil, err
	}
	var items []soqleng.SelectItem
	seen := map[string]bool{}
	add := func(path []string) {
		key := strings.Join(path, ".")
		if seen[key] {
			return
		}
		seen[key] = true
		items = append(items, &soqleng.FieldRef{Path: path})
	}
	for _, cf := range fields {
		*count = *count + 1
		if *count > gqlMaxSelections {
			return nil, gqlErr("QUERY_TOO_COMPLEX", "The query selects too many fields")
		}
		name := cf.Field.Name
		if name == "__typename" {
			continue
		}
		if f, ok := fieldNamed(o, name); ok {
			if !f.Kind().Reference() {
				add(append(append([]string{}, prefix...), f.Name))
				continue
			}
			if f.RelationshipName == nil || len(f.ReferenceTo) == 0 {
				return nil, gqlErr("INVALID_FIELD", "The field "+name+" cannot be followed")
			}
			target, lookupErr := b.account.Catalog.Object(f.ReferenceTo[0])
			if lookupErr != nil {
				return nil, gqlErr("INVALID_TYPE", "Unsupported object")
			}
			sub, err := b.selectItems(ctx, target, cf.Selections, append(append([]string{}, prefix...), *f.RelationshipName), depth+1, count)
			if err != nil {
				return nil, err
			}
			items = append(items, sub...)
			continue
		}
		if depth == 0 {
			if rel, ok := b.childRelationship(o, name); ok {
				sub, err := b.childQuery(ctx, rel, cf)
				if err != nil {
					return nil, err
				}
				items = append(items, &soqleng.SubQuery{Query: sub})
				continue
			}
		}
		return nil, gqlErr("INVALID_FIELD", "The field "+name+" does not exist on "+o.Name)
	}
	return items, nil
}

// childRelationship finds a child relationship of an object by name.
func (b *gqlBuilder) childRelationship(o metadata.Object, name string) (metadata.ChildRelationship, bool) {
	for _, rel := range b.account.Catalog.ChildRelationships(o.Name) {
		if strings.EqualFold(rel.RelationshipName, name) {
			return rel, true
		}
	}
	return metadata.ChildRelationship{}, false
}

// childQuery compiles one child-relationship connection into a subquery.
func (b *gqlBuilder) childQuery(ctx *gql.Context, rel metadata.ChildRelationship, cf *gql.CollectedField) (*soqleng.Query, error) {
	if err := chargeQuery(ctx); err != nil {
		return nil, err
	}
	child, err := b.account.Catalog.Object(rel.ChildSObject)
	if err != nil {
		return nil, gqlErr("INVALID_TYPE", "Unsupported object")
	}
	args, err := gql.CoerceArguments(b.connectionArgs(child), cf.Field.Arguments, ctx.Variables)
	if err != nil {
		return nil, gqlErr("BAD_REQUEST", err.Error())
	}
	first, offset, err := gqlPageArgs(args)
	if err != nil {
		return nil, gqlErr("INVALID_CURSOR", "The after cursor is not valid")
	}
	limit := first + 1
	q := &soqleng.Query{From: soqleng.Name(rel.RelationshipName), Limit: &limit}
	if offset > 0 {
		q.Offset = &offset
	}
	connFields, err := gqlFields(ctx, cf.Selections, b.connection(child).Name())
	if err != nil {
		return nil, err
	}
	var nodeSelections []gql.Selection
	if edge := gqlFind(connFields, "edges"); edge != nil {
		edgeFields, err := gqlFields(ctx, edge.Selections, b.edges[child.Name].Name())
		if err != nil {
			return nil, err
		}
		if node := gqlFind(edgeFields, "node"); node != nil {
			nodeSelections = node.Selections
		}
	}
	if q.Where, err = b.whereExpr(ctx, child, args["where"]); err != nil {
		return nil, err
	}
	if q.OrderBy, err = b.orderItems(ctx, child, args["orderBy"]); err != nil {
		return nil, err
	}
	count := 0
	items, err := b.selectItems(ctx, child, nodeSelections, nil, 1, &count)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		items = []soqleng.SelectItem{&soqleng.FieldRef{Path: []string{"Id"}}}
	}
	q.Select = items
	return q, nil
}

// whereExpr compiles a where input into a SOQL expression tree.
func (b *gqlBuilder) whereExpr(ctx *gql.Context, o metadata.Object, raw any) (soqleng.Expr, error) {
	input, ok := raw.(map[string]any)
	if !ok || len(input) == 0 {
		return nil, nil
	}
	keys := make([]string, 0, len(input))
	for k := range input {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var items []soqleng.Expr
	for _, key := range keys {
		value := input[key]
		switch key {
		case "AND", "OR":
			list, _ := value.([]any)
			var parts []soqleng.Expr
			for _, item := range list {
				sub, err := b.whereExpr(ctx, o, item)
				if err != nil {
					return nil, err
				}
				if sub != nil {
					parts = append(parts, sub)
				}
			}
			if len(parts) == 0 {
				continue
			}
			if key == "AND" {
				items = append(items, &soqleng.And{Items: parts})
			} else {
				items = append(items, &soqleng.Or{Items: parts})
			}
			continue
		}
		f, ok := fieldNamed(o, key)
		if !ok {
			return nil, gqlErr("INVALID_FIELD", "The filter field "+key+" does not exist on "+o.Name)
		}
		cmp, ok := value.(map[string]any)
		if !ok {
			return nil, gqlErr("BAD_REQUEST", "The filter on "+key+" is not an input object")
		}
		ops := make([]string, 0, len(cmp))
		for op := range cmp {
			ops = append(ops, op)
		}
		sort.Strings(ops)
		for _, op := range ops {
			expr, err := gqlCompare(f, op, cmp[op])
			if err != nil {
				return nil, err
			}
			items = append(items, expr)
		}
	}
	if len(items) == 0 {
		return nil, nil
	}
	if len(items) == 1 {
		return items[0], nil
	}
	return &soqleng.And{Items: items}, nil
}

// gqlCompare builds one field comparison.
func gqlCompare(f metadata.Field, op string, operand any) (soqleng.Expr, error) {
	left := &soqleng.FieldRef{Path: []string{f.Name}}
	lit := func() (soqleng.Literal, error) { return gqlLiteral(f, operand) }
	switch op {
	case "eq", "ne":
		l, err := lit()
		if err != nil {
			return nil, err
		}
		sqlOp := "="
		if op == "ne" {
			sqlOp = "!="
		}
		return &soqleng.Compare{Left: left, Op: sqlOp, Right: l}, nil
	case "lt", "lte", "gt", "gte":
		l, err := lit()
		if err != nil {
			return nil, err
		}
		ops := map[string]string{"lt": "<", "lte": "<=", "gt": ">", "gte": ">="}
		return &soqleng.Compare{Left: left, Op: ops[op], Right: l}, nil
	case "like":
		text, ok := operand.(string)
		if !ok {
			return nil, gqlErr("INVALID_FIELD", "like expects a string on "+f.Name)
		}
		pattern := strings.ReplaceAll(text, `\`, `\\`)
		return &soqleng.Compare{Left: left, Op: "LIKE", Right: soqleng.Literal{Kind: soqleng.LitString, Text: pattern, Pattern: pattern}}, nil
	case "in", "nin":
		list, ok := operand.([]any)
		if !ok {
			return nil, gqlErr("INVALID_FIELD", op+" expects a list on "+f.Name)
		}
		values := make([]soqleng.Literal, 0, len(list))
		for _, item := range list {
			l, err := gqlLiteral(f, item)
			if err != nil {
				return nil, err
			}
			values = append(values, l)
		}
		expr := soqleng.Expr(&soqleng.In{Left: left, Values: values})
		if op == "nin" {
			expr = &soqleng.Not{Expr: expr}
		}
		return expr, nil
	case "includes", "excludes":
		text, ok := operand.(string)
		if !ok {
			return nil, gqlErr("INVALID_FIELD", op+" expects a string on "+f.Name)
		}
		return &soqleng.Includes{Left: left, Exclude: op == "excludes", Values: []soqleng.Literal{{Kind: soqleng.LitString, Text: text}}}, nil
	}
	return nil, gqlErr("INVALID_FIELD", "The filter operator "+op+" is not supported")
}

// gqlLiteral types a GraphQL input value for a SOQL literal.
func gqlLiteral(f metadata.Field, v any) (soqleng.Literal, error) {
	if v == nil {
		return soqleng.Literal{Kind: soqleng.LitNull}, nil
	}
	switch f.Kind() {
	case fieldtype.Number, fieldtype.Currency, fieldtype.Percent:
		n, ok := gqlNumber(v)
		if !ok {
			return soqleng.Literal{}, gqlErr("INVALID_FIELD", "A number is required for "+f.Name)
		}
		return soqleng.Literal{Kind: soqleng.LitNumber, Text: strconv.FormatFloat(n, 'f', -1, 64)}, nil
	case fieldtype.Checkbox:
		b, ok := v.(bool)
		if !ok {
			return soqleng.Literal{}, gqlErr("INVALID_FIELD", "A boolean is required for "+f.Name)
		}
		return soqleng.Literal{Kind: soqleng.LitBool, Text: strconv.FormatBool(b)}, nil
	case fieldtype.Date:
		s, _ := v.(string)
		return soqleng.Literal{Kind: soqleng.LitDate, Text: s}, nil
	case fieldtype.DateTime:
		s, _ := v.(string)
		return soqleng.Literal{Kind: soqleng.LitDateTime, Text: s}, nil
	}
	s, ok := v.(string)
	if !ok {
		s = fmt.Sprint(v)
	}
	return soqleng.Literal{Kind: soqleng.LitString, Text: s, Pattern: s}, nil
}

// gqlNumber reads a GraphQL number value, or a database numeric result.
func gqlNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}

// orderItems compiles an orderBy input list to SOQL ordering.
func (b *gqlBuilder) orderItems(ctx *gql.Context, o metadata.Object, raw any) ([]soqleng.OrderItem, error) {
	list, ok := raw.([]any)
	if !ok || len(list) == 0 {
		return nil, nil
	}
	var out []soqleng.OrderItem
	for _, entry := range list {
		order, ok := entry.(map[string]any)
		if !ok {
			return nil, gqlErr("BAD_REQUEST", "orderBy entries are input objects")
		}
		keys := make([]string, 0, len(order))
		for k := range order {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, key := range keys {
			f, ok := fieldNamed(o, key)
			if !ok {
				return nil, gqlErr("INVALID_FIELD", "The order field "+key+" does not exist on "+o.Name)
			}
			item := soqleng.OrderItem{Value: &soqleng.FieldRef{Path: []string{f.Name}}}
			if spec, ok := order[key].(map[string]any); ok {
				if dir, _ := spec["order"].(string); dir == "DESC" {
					item.Desc = true
				}
				switch spec["nulls"] {
				case "FIRST":
					item.Nulls = soqleng.NullFirst
				case "LAST":
					item.Nulls = soqleng.NullLast
				}
			}
			out = append(out, item)
		}
	}
	return out, nil
}

// planAggregate records which aggregate operations the selection asks for.
func (b *gqlBuilder) planAggregate(page *gqlPage, ctx *gql.Context, o metadata.Object, sel []gql.Selection) error {
	fields, err := gqlFields(ctx, sel, b.aggregateType(o).Name())
	if err != nil {
		return err
	}
	for _, f := range fields {
		if f.Field.Name == "count" {
			page.aggregateFields["count"] = []string{"value"}
			continue
		}
		if len(f.Selections) == 0 {
			continue
		}
		ops, err := gqlFields(ctx, f.Selections, "DoubleAggregate")
		if err != nil {
			return err
		}
		for _, op := range ops {
			page.aggregateFields[f.Field.Name] = append(page.aggregateFields[f.Field.Name], op.Field.Name)
		}
	}
	return nil
}
