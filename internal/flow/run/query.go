package run

import (
	"fmt"
	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/metadata"
	"salescompel/internal/soql"
	"slices"
	"strconv"
	"strings"
	"time"
)

func fieldRef(name string) *soql.FieldRef { return &soql.FieldRef{Path: []string{name}} }

func (r *runner) queryTexts(g group, e *evaluation, obj metadata.Object) []string {
	op := g.node.Record
	fields := []string{"Id"}
	if op.Op == "lookup" {
		fields = append(fields, op.Fields...)
		target := op.Output
		if op.OutputAuto {
			target = g.node.Name
		}
		if len(op.Fields) == 0 && target != "" {
			fields = append(fields, r.referenced(op.Object)...)
		}
		for _, a := range op.OutputAssignments {
			fields = append(fields, a.Field)
		}
	}
	q := soql.Query{From: soql.Name(obj.Name)}
	seen := map[string]bool{}
	for _, field := range fields {
		if !seen[field] {
			q.Select = append(q.Select, fieldRef(field))
			seen[field] = true
		}
	}
	if op.First {
		one := 1
		q.Limit = &one
	}
	if op.Sort != nil {
		q.OrderBy = []soql.OrderItem{{Value: fieldRef(op.Sort.Field), Desc: op.Sort.Order == "Desc"}}
	}
	vals := make([][]value.Value, len(op.Filters))
	for j, f := range op.Filters {
		vals[j] = e.operand(f.Value)
	}
	texts := make([]string, len(g.members))
	for j := range texts {
		exprs := make([]soql.Expr, len(vals))
		for k, f := range op.Filters {
			exprs[k] = filterExpr(f, vals[k][j])
		}
		q.Where = combineFilters(op.FilterLogic, exprs)
		texts[j] = soql.CanonicalQuery(&q)
	}
	return texts
}

// referenced lists, in name order, the fields the flow reads from any record
// resource of object: the lookup's output reaches loop items and copies, so a
// lookup with no listed fields queries all of them.
func (r *runner) referenced(object string) []string {
	var names []string
	for ref, f := range r.g.Fields {
		base, _, _ := strings.Cut(ref, ".")
		res := r.resource(base)
		if res != nil && strings.EqualFold(res.Type.Object, object) && !slices.Contains(names, f.Name) {
			names = append(names, f.Name)
		}
	}
	slices.Sort(names)
	return names
}
func (r *runner) resource(name string) *flow.Resource {
	if res := r.g.Resources[name]; res != nil {
		return res
	}
	for key, res := range r.g.Resources {
		if strings.EqualFold(key, name) {
			return res
		}
	}
	return nil
}
func literal(v value.Value) soql.Literal {
	if v.IsNull() {
		return soql.Literal{Kind: soql.LitNull}
	}
	s := fmt.Sprint(v.Param())
	kind := soql.LitString
	switch v.Type().Kind {
	case value.KNumber, value.KCurrency:
		kind = soql.LitNumber
	case value.KDate:
		kind = soql.LitDate
	case value.KDateTime:
		kind = soql.LitDateTime
		if t, ok := v.Param().(time.Time); ok {
			s = t.UTC().Format("2006-01-02T15:04:05.999Z07:00")
		}
	case value.KBoolean:
		kind = soql.LitBool
	}
	return soql.Literal{Kind: kind, Text: s, Pattern: strings.ReplaceAll(s, `\`, `\\`)}
}

var ops = map[string]string{"EqualTo": "=", "NotEqualTo": "!=", "LessThan": "<", "GreaterThan": ">", "LessThanOrEqualTo": "<=", "GreaterThanOrEqualTo": ">="}

func filterExpr(f flow.Filter, v value.Value) soql.Expr {
	left := fieldRef(f.Field)
	l := literal(v)
	op := ops[f.Operator]
	switch f.Operator {
	case "In", "NotIn":
		if v.Len() == 0 {
			cmp := "="
			if f.Operator == "NotIn" {
				cmp = "!="
			}
			return &soql.Compare{Left: fieldRef("Id"), Op: cmp, Right: soql.Literal{Kind: soql.LitNull}}
		}
		in := &soql.In{Left: left, Not: f.Operator == "NotIn"}
		for j := 0; j < v.Len(); j++ {
			in.Values = append(in.Values, literal(v.Item(j)))
		}
		return in
	case "IsNull":
		op = "="
		if v.Param() == false {
			op = "!="
		}
		l = soql.Literal{Kind: soql.LitNull}
	case "StartsWith", "EndsWith", "Contains":
		op = "LIKE"
		l.Pattern = strings.NewReplacer("%", `\%`, "_", `\_`).Replace(l.Pattern)
		if f.Operator != "StartsWith" {
			l.Pattern = "%" + l.Pattern
		}
		if f.Operator != "EndsWith" {
			l.Pattern += "%"
		}
	}
	return &soql.Compare{Left: left, Op: op, Right: l}
}

func combineFilters(logic string, exprs []soql.Expr) soql.Expr {
	if len(exprs) == 0 {
		return nil
	}
	if len(exprs) == 1 && (logic == "" || strings.EqualFold(logic, "and") || strings.EqualFold(logic, "or")) {
		return exprs[0]
	}
	switch strings.ToLower(logic) {
	case "", "and":
		return &soql.And{Items: exprs}
	case "or":
		return &soql.Or{Items: exprs}
	}
	// Reduce checked infix condition logic, with AND binding more tightly than OR.
	var values []soql.Expr
	var stack []string
	reduce := func() {
		op := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		items := slices.Clone(values[len(values)-2:])
		values = values[:len(values)-2]
		if op == "and" {
			values = append(values, &soql.And{Items: items})
		} else {
			values = append(values, &soql.Or{Items: items})
		}
	}
	for _, w := range tokens.FindAllString(strings.ToLower(logic), -1) {
		switch w {
		case "(":
			stack = append(stack, w)
		case ")":
			for stack[len(stack)-1] != "(" {
				reduce()
			}
			stack = stack[:len(stack)-1]
		case "and", "or":
			for len(stack) > 0 && stack[len(stack)-1] != "(" && (w == "or" || stack[len(stack)-1] == "and") {
				reduce()
			}
			stack = append(stack, w)
		default:
			n, _ := strconv.Atoi(w)
			values = append(values, exprs[n-1])
		}
	}
	for len(stack) > 0 {
		reduce()
	}
	return values[0]
}
