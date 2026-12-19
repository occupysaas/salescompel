package run

import (
	"testing"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/soql"
)

// Filter values become SOQL literals that parse back to the same query.
func TestFilterLiterals(t *testing.T) {
	at := time.Date(2026, 12, 16, 8, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		f    flow.Filter
		v    value.Value
		want string
	}{
		{flow.Filter{Field: "Name", Operator: "EqualTo"}, value.Text(`O'Brien \ co`), `Name = 'O\'Brien \\ co'`},
		{flow.Filter{Field: "Name", Operator: "Contains"}, value.Text(`50%_off`), `Name LIKE '%50\%\_off%'`},
		{flow.Filter{Field: "Name", Operator: "StartsWith"}, value.Text("P67"), `Name LIKE 'P67%'`},
		{flow.Filter{Field: "AnnualRevenue", Operator: "GreaterThan"}, value.Num("-1.50"), `AnnualRevenue > -1.5`},
		{flow.Filter{Field: "IsDeleted", Operator: "EqualTo"}, value.Bool(false), `IsDeleted = false`},
		{flow.Filter{Field: "CreatedDate", Operator: "LessThan"}, value.DateTime(at), `CreatedDate < 2026-12-16T08:30:00Z`},
		{flow.Filter{Field: "LastActivityDate", Operator: "EqualTo"}, value.Date("2026-12-16"), `LastActivityDate = 2026-12-16`},
		{flow.Filter{Field: "Name", Operator: "EqualTo"}, value.Null(value.Type{Kind: value.KString}), `Name = null`},
		{flow.Filter{Field: "Name", Operator: "IsNull"}, value.Bool(false), `Name != null`},
	} {
		q := soql.Query{Select: []soql.SelectItem{fieldRef("Id")}, From: soql.Name("Account"), Where: filterExpr(tc.f, tc.v)}
		text := soql.CanonicalQuery(&q)
		if want := "SELECT Id FROM Account WHERE " + tc.want; text != want {
			t.Errorf("%s %s: got %s, want %s", tc.f.Field, tc.f.Operator, text, want)
			continue
		}
		parsed, err := soql.Parse(text)
		if err != nil || soql.CanonicalQuery(parsed) != text {
			t.Errorf("%s: reparse %v", text, err)
		}
	}
}

func TestFilterLogic(t *testing.T) {
	a, b, c := &soql.Compare{Left: fieldRef("A"), Op: "=", Right: soql.Literal{Kind: soql.LitNumber, Text: "1"}}, &soql.Compare{Left: fieldRef("B"), Op: "=", Right: soql.Literal{Kind: soql.LitNumber, Text: "2"}}, &soql.Compare{Left: fieldRef("C"), Op: "=", Right: soql.Literal{Kind: soql.LitNumber, Text: "3"}}
	for logic, want := range map[string]string{
		"and": "(A = 1 AND B = 2 AND C = 3)", "or": "(A = 1 OR B = 2 OR C = 3)",
		"1 OR 2 AND 3": "(A = 1 OR (B = 2 AND C = 3))", "(1 OR 2) AND 3": "((A = 1 OR B = 2) AND C = 3)",
	} {
		q := soql.Query{Select: []soql.SelectItem{fieldRef("Id")}, From: soql.Name("Account"), Where: combineFilters(logic, []soql.Expr{a, b, c})}
		if got := soql.CanonicalQuery(&q); got != "SELECT Id FROM Account WHERE "+want {
			t.Errorf("%s: %s", logic, got)
		}
	}
}
