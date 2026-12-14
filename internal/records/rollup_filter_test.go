package records

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// filterField is a filterable detail field literal for the builder tests.
func filterField(name, column string, k fieldtype.Kind, nillable bool) metadata.Field {
	return metadata.Field{Name: name, Column: column, Nillable: nillable, Filterable: true, Options: metadata.Options{Kind: k}}
}

func filterDetail() metadata.Object {
	numeric := func(f metadata.Field, precision, scale int) metadata.Field {
		f.Precision, f.Scale = precision, scale
		return f
	}
	return metadata.Object{Name: "Item__c", Prefix: "a01", Fields: []metadata.Field{
		filterField("Id", "id", fieldtype.Id, false),
		filterField("Note__c", "f_note", fieldtype.Text, true),
		filterField("Code__c", "f_code", fieldtype.Text, false),
		filterField("Mail__c", "f_mail", fieldtype.Email, true),
		filterField("Body__c", "f_body", fieldtype.TextArea, true),
		filterField("Stage__c", "f_stage", fieldtype.Picklist, true),
		filterField("Tags__c", "f_tags", fieldtype.MultiselectPicklist, true),
		numeric(filterField("Amount__c", "f_amount", fieldtype.Number, true), 18, 2),
		numeric(filterField("Price__c", "f_price", fieldtype.Currency, true), 16, 2),
		numeric(filterField("Rate__c", "f_rate", fieldtype.Percent, true), 5, 2),
		filterField("Flag__c", "f_flag", fieldtype.Checkbox, false),
		filterField("Day__c", "f_day", fieldtype.Date, true),
		filterField("At__c", "f_at", fieldtype.DateTime, true),
		filterField("Parent__c", "f_parent", fieldtype.Lookup, true),
	}}
}

func filterOne(field, op, value string) []metadata.SummaryFilter {
	return []metadata.SummaryFilter{{Field: field, Operation: op, Value: value}}
}

func TestRollupFilterSQL(t *testing.T) {
	at, err := time.Parse(time.RFC3339Nano, "2026-01-02T03:04:05Z")
	if err != nil {
		t.Fatal(err)
	}
	const like = `ILIKE $1 ESCAPE '\'`
	cases := []struct {
		name    string
		filters []metadata.SummaryFilter
		args    []any
		sql     string
		want    []any
	}{
		{"no filters", nil, []any{"t"}, "", []any{"t"}},
		{"text equals", filterOne("Note__c", "equals", "Won"), nil, `(lower(d."f_note" COLLATE pg_c_utf8) = lower($1 COLLATE pg_c_utf8))`, []any{"Won"}},
		{"text field name in any case", filterOne("note__C", "equals", "Won"), nil, `(lower(d."f_note" COLLATE pg_c_utf8) = lower($1 COLLATE pg_c_utf8))`, []any{"Won"}},
		{"text notEqual", filterOne("Note__c", "notEqual", "Won"), nil, `((d."f_note" IS NULL OR lower(d."f_note" COLLATE pg_c_utf8) != lower($1 COLLATE pg_c_utf8)))`, []any{"Won"}},
		{"non-nillable text notEqual", filterOne("Code__c", "notEqual", "Won"), nil, `(lower(d."f_code" COLLATE pg_c_utf8) != lower($1 COLLATE pg_c_utf8))`, []any{"Won"}},
		{"email equals", filterOne("Mail__c", "equals", "A@B.C"), nil, `(lower(d."f_mail" COLLATE pg_c_utf8) = lower($1 COLLATE pg_c_utf8))`, []any{"A@B.C"}},
		{"textarea equals", filterOne("Body__c", "equals", "x"), nil, `(lower(d."f_body" COLLATE pg_c_utf8) = lower($1 COLLATE pg_c_utf8))`, []any{"x"}},
		{"text lessThan", filterOne("Note__c", "lessThan", "M"), nil, `(d."f_note" < $1)`, []any{"M"}},
		{"text greaterThan", filterOne("Note__c", "greaterThan", "M"), nil, `(d."f_note" > $1)`, []any{"M"}},
		{"text lessOrEqual", filterOne("Note__c", "lessOrEqual", "M"), nil, `(d."f_note" <= $1)`, []any{"M"}},
		{"text greaterOrEqual", filterOne("Note__c", "greaterOrEqual", "M"), nil, `(d."f_note" >= $1)`, []any{"M"}},
		{"text contains", filterOne("Note__c", "contains", "ab"), nil, `((d."f_note" COLLATE pg_c_utf8) ` + like + `)`, []any{"%ab%"}},
		{"text startsWith", filterOne("Note__c", "startsWith", "ab"), nil, `((d."f_note" COLLATE pg_c_utf8) ` + like + `)`, []any{"ab%"}},
		{"text notContain", filterOne("Note__c", "notContain", "ab"), nil, `((d."f_note" IS NULL OR NOT ((d."f_note" COLLATE pg_c_utf8) ` + like + `)))`, []any{"%ab%"}},
		{"non-nillable text notContain", filterOne("Code__c", "notContain", "ab"), nil, `(NOT ((d."f_code" COLLATE pg_c_utf8) ` + like + `))`, []any{"%ab%"}},
		{"textarea contains", filterOne("Body__c", "contains", "ab"), nil, `((d."f_body" COLLATE pg_c_utf8) ` + like + `)`, []any{"%ab%"}},
		{"picklist equals list", filterOne("Stage__c", "equals", "Won, Lost ,Open"), nil, `(d."f_stage" IN ($1,$2,$3))`, []any{"Won", "Lost", "Open"}},
		{"picklist notEqual", filterOne("Stage__c", "notEqual", "Won"), nil, `((d."f_stage" IS NULL OR d."f_stage" NOT IN ($1)))`, []any{"Won"}},
		{"number equals", filterOne("Amount__c", "equals", "+10"), nil, `(d."f_amount" = $1::numeric)`, []any{"10.00"}},
		{"number notEqual", filterOne("Amount__c", "notEqual", "10"), nil, `((d."f_amount" IS NULL OR d."f_amount" != $1::numeric))`, []any{"10.00"}},
		{"number lessThan", filterOne("Amount__c", "lessThan", "-5.5"), nil, `(d."f_amount" < $1::numeric)`, []any{"-5.50"}},
		// Rounded half up to the field's scale, as SOQL types the literal.
		{"number rounded up", filterOne("Amount__c", "lessOrEqual", "0.495"), nil, `(d."f_amount" <= $1::numeric)`, []any{"0.50"}},
		{"negative number rounded away from zero", filterOne("Amount__c", "equals", "-4.995"), nil, `(d."f_amount" = $1::numeric)`, []any{"-5.00"}},
		{"number rounded down", filterOne("Amount__c", "lessOrEqual", "0.494"), nil, `(d."f_amount" <= $1::numeric)`, []any{"0.49"}},
		{"currency greaterThan", filterOne("Price__c", "greaterThan", "1.25"), nil, `(d."f_price" > $1::numeric)`, []any{"1.25"}},
		{"currency lessOrEqual", filterOne("Price__c", "lessOrEqual", "2"), nil, `(d."f_price" <= $1::numeric)`, []any{"2.00"}},
		{"percent greaterOrEqual", filterOne("Rate__c", "greaterOrEqual", "50"), nil, `(d."f_rate" >= $1::numeric)`, []any{"50.00"}},
		{"checkbox equals", filterOne("Flag__c", "equals", "true"), nil, `(d."f_flag" = $1::bool)`, []any{true}},
		{"non-nillable checkbox notEqual", filterOne("Flag__c", "notEqual", "false"), nil, `(d."f_flag" != $1::bool)`, []any{false}},
		{"date equals", filterOne("Day__c", "equals", "2026-01-02"), nil, `(d."f_day" = $1::date)`, []any{"2026-01-02"}},
		{"date notEqual", filterOne("Day__c", "notEqual", "2026-01-02"), nil, `((d."f_day" IS NULL OR d."f_day" != $1::date))`, []any{"2026-01-02"}},
		{"date greaterOrEqual", filterOne("Day__c", "greaterOrEqual", "2026-01-02"), nil, `(d."f_day" >= $1::date)`, []any{"2026-01-02"}},
		{"datetime lessThan", filterOne("At__c", "lessThan", "2026-01-02T03:04:05Z"), nil, `(d."f_at" < $1::timestamptz)`, []any{at}},
		{"datetime with an offset", filterOne("At__c", "equals", "2026-01-02T05:04:05+02:00"), nil, `(d."f_at" = $1::timestamptz)`, []any{at}},
		{"datetime whole seconds", filterOne("At__c", "equals", "2026-01-02T03:04:05.6Z"), nil, `(d."f_at" = $1::timestamptz)`, []any{at}},
		{"id equals", filterOne("Id", "equals", "a01000000000001"), nil, `(d."id" = $1)`, []any{"a01000000000001AAA"}},
		{"non-nillable id notEqual", filterOne("Id", "notEqual", "a01000000000001AAA"), nil, `(d."id" != $1)`, []any{"a01000000000001AAA"}},
		{"two filters after two args", []metadata.SummaryFilter{{Field: "Note__c", Operation: "equals", Value: "a"}, {Field: "Amount__c", Operation: "greaterThan", Value: "5"}},
			[]any{"tenant", []string{"x"}},
			`(lower(d."f_note" COLLATE pg_c_utf8) = lower($3 COLLATE pg_c_utf8)) AND (d."f_amount" > $4::numeric)`,
			[]any{"tenant", []string{"x"}, "a", "5.00"}},
	}
	for _, c := range cases {
		sql, args, err := rollupFilterSQL(filterDetail(), "d", c.filters, c.args)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if sql != c.sql {
			t.Errorf("%s: SQL\n got %s\nwant %s", c.name, sql, c.sql)
		}
		if !reflect.DeepEqual(args, c.want) {
			t.Errorf("%s: args %#v, want %#v", c.name, args, c.want)
		}
	}

	// A value with wildcards, the escape character and a quote stays one
	// bound argument and never reaches the SQL text.
	value := `50%_a\b'c`
	sql, args, err := rollupFilterSQL(filterDetail(), "d", filterOne("Note__c", "contains", value), nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []any{`%50\%\_a\\b'c%`}; !reflect.DeepEqual(args, want) {
		t.Errorf("escaped contains args %#v, want %#v", args, want)
	}
	for _, part := range []string{"50", `a\b`, "'c", "%_"} {
		if strings.Contains(sql, part) {
			t.Errorf("SQL %q contains %q of the value", sql, part)
		}
	}

	refused := []struct {
		name    string
		filters []metadata.SummaryFilter
	}{
		{"multi-select picklist", filterOne("Tags__c", "equals", "A")},
		{"multi-select includes", filterOne("Tags__c", "includes", "A")},
		{"relative date", filterOne("Day__c", "equals", "TODAY")},
		{"relative date with a number", filterOne("At__c", "greaterThan", "LAST_N_DAYS:5")},
		{"lessThan on a picklist", filterOne("Stage__c", "lessThan", "Won")},
		{"lessThan on a checkbox", filterOne("Flag__c", "lessThan", "true")},
		{"lessThan on a text area", filterOne("Body__c", "lessThan", "x")},
		{"contains on a number", filterOne("Amount__c", "contains", "1")},
		{"unknown operation", filterOne("Note__c", "within", "x")},
		{"unknown field", filterOne("Missing__c", "equals", "x")},
		{"number value", filterOne("Amount__c", "equals", "ten")},
		{"checkbox value", filterOne("Flag__c", "equals", "yes")},
		{"date value", filterOne("Day__c", "equals", "2026-13-40")},
		{"datetime value", filterOne("At__c", "equals", "2026-01-02")},
		{"id value", filterOne("Id", "equals", "short")},
		{"id of another object", filterOne("Id", "equals", "b02000000000001")},
		{"number past the precision", filterOne("Amount__c", "equals", "12345678901234567")},
		{"percent past the precision", filterOne("Rate__c", "lessThan", "1000")},
		{"date out of range", filterOne("Day__c", "equals", "1699-12-31")},
		{"datetime without an offset", filterOne("At__c", "equals", "2026-01-02T03:04:05")},
		{"datetime with a comma before the fraction", filterOne("At__c", "equals", "2026-01-02T03:04:05,6Z")},
		{"datetime with a one-digit hour", filterOne("At__c", "equals", "2026-01-02T3:04:05Z")},
		{"datetime with a lower-case z", filterOne("At__c", "equals", "2026-01-02T03:04:05z")},
		{"datetime offset without a colon", filterOne("At__c", "equals", "2026-01-02T03:04:05+0000")},
		{"datetime out of range", filterOne("At__c", "equals", "4001-01-01T00:00:00Z")},
		{"lookup field", filterOne("Parent__c", "equals", "a01000000000001")},
		{"compares with another field", []metadata.SummaryFilter{{Field: "Note__c", Operation: "equals", ValueField: "Code__c"}}},
		{"second filter refused", []metadata.SummaryFilter{{Field: "Note__c", Operation: "equals", Value: "a"}, {Field: "Tags__c", Operation: "equals", Value: "A"}}},
	}
	for _, c := range refused {
		if sql, args, err := rollupFilterSQL(filterDetail(), "d", c.filters, nil); err == nil {
			t.Errorf("%s: accepted as %q %#v", c.name, sql, args)
		}
	}
	unfilterable := filterDetail()
	unfilterable.Fields[1].Filterable = false
	if _, _, err := rollupFilterSQL(unfilterable, "d", filterOne("Note__c", "equals", "a"), nil); err == nil {
		t.Error("a field that is not filterable was accepted")
	}
}
