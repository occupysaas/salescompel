package records

import (
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/assignment"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

func TestWorkflowPredicateValues(t *testing.T) {
	ctx := t.Context()
	db, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2030, 1, 1, 12, 0, 0, 0, loc)
	for _, tc := range []struct {
		kind           fieldtype.Kind
		col, op, value string
		want           bool
	}{
		{fieldtype.Number, "NULL::numeric", "equals", "0", false},
		{fieldtype.Number, "NULL::numeric", "equals", "", true},
		{fieldtype.Number, "NULL::numeric", "lessThan", "-3", true},
		{fieldtype.Number, "NULL::numeric", "greaterOrEqual", "0", false},
		{fieldtype.Text, "''::text", "lessOrEqual", "abc", true},
		{fieldtype.Text, "NULL::text", "notContain", "a", true},
		{fieldtype.Text, "''::text", "startsWith", "a", false},
		{fieldtype.Text, "'x'::text", "notEqual", "", true},
		{fieldtype.Text, "'ab%'::text", "contains", "B%", true},
		{fieldtype.Picklist, "NULL::text", "equals", "Name, ", true},
		{fieldtype.Picklist, "''::text", "equals", "", true},
		{fieldtype.Checkbox, "true::boolean", "equals", "true", true},
		{fieldtype.Checkbox, "true::boolean", "equals", "false", false},
		{fieldtype.Checkbox, "true::boolean", "equals", "True", true},
		{fieldtype.Checkbox, "true::boolean", "equals", "False", false},
		{fieldtype.Checkbox, "true::boolean", "equals", "1", true},
		{fieldtype.Checkbox, "true::boolean", "equals", "0", false},
		{fieldtype.Checkbox, "NULL::boolean", "equals", "", false},
		{fieldtype.Date, "'2030-01-01'::date", "equals", "1/1/2030", true},
		{fieldtype.Date, "'2029-12-02'::date", "equals", "LAST 30 DAYS", true},
		{fieldtype.DateTime, "'2030-01-01 05:00Z'::timestamptz", "equals", "1/1/2030, 12:00 AM", true},
		{fieldtype.DateTime, "'2030-01-01 04:59Z'::timestamptz", "lessThan", "TODAY", true},
		{fieldtype.DateTime, "'2030-01-02 05:00Z'::timestamptz", "greaterThan", "TODAY", true},
	} {
		f := Field{Name: "F", Filterable: true, Nillable: true, Precision: 8, Options: metadata.Options{Kind: tc.kind}}
		p, args, err := workflowPredicate("", Object{}, tc.col, f, assignment.Criterion{Operation: tc.op, Value: tc.value}, nil, now, loc)
		if err != nil {
			t.Fatal(tc, err)
		}
		var got bool
		if err = db.QueryRow(ctx, "select "+p, args...).Scan(&got); err != nil || got != tc.want {
			t.Errorf("%+v => %s: %v, %v", tc, p, got, err)
		}
	}
}

func TestCheckWorkflowCriterionRefusals(t *testing.T) {
	obj := Object{Name: "Opportunity", Fields: []Field{
		{Name: "Name", Filterable: true, Options: metadata.Options{Kind: fieldtype.Text}},
		{Name: "LastViewedDate", Filterable: true, Options: metadata.Options{Kind: fieldtype.DateTime}},
		{Name: "Tags", Filterable: true, Options: metadata.Options{Kind: fieldtype.MultiselectPicklist}},
	}}
	for _, c := range []assignment.Criterion{
		{Field: "Account.Name", Operation: "equals", Value: "X"},
		{Field: "$User.Name", Operation: "equals", Value: "X"},
		{Field: "Name", Operation: "equals", ValueField: "Name"},
		{Field: "Name", Operation: "contains"},
		{Field: "Tags", Operation: "equals", Value: "X"},
		{Field: "LastViewedDate", Operation: "equals", Value: "TODAY"},
	} {
		if err := CheckWorkflowCriterion(obj, c); err == nil {
			t.Errorf("accepted %+v", c)
		}
	}
}
