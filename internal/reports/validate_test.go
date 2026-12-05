package reports

import (
	"fmt"
	"salescompel/internal/fieldtype"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"strings"
	"testing"
)

func definition() Definition {
	return Definition{Object: "Opportunity", Format: "Tabular", Columns: []string{"Name"}, Scope: "Everything"}
}

// spec: rpt-01, rpt-02, rpt-05
func TestValidateDefinition(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Definition)
		bad    bool
	}{
		{"valid", func(d *Definition) {}, false},
		{"zero columns", func(d *Definition) { d.Columns = nil }, true},
		{"tabular grouping", func(d *Definition) { d.Groupings = []Grouping{{Path: "Name", Order: "ASC"}} }, true},
		{"tabular details", func(d *Definition) { d.ShowDetails = true }, true},
		{"summary no grouping", func(d *Definition) { d.Format = "Summary" }, true},
		{"text sum", func(d *Definition) { d.Measures = []Measure{{"SUM", "Name"}} }, true},
		{"date min", func(d *Definition) { d.Measures = []Measure{{"MIN", "CloseDate"}} }, false},
		{"bad function", func(d *Definition) { d.Measures = []Measure{{"COUNT", "Name"}} }, true},
		{"text granularity", func(d *Definition) { d.Format = "Summary"; d.Groupings = []Grouping{{"Name", "ASC", "Day"}} }, true},
		{"date default", func(d *Definition) { d.Format = "Summary"; d.Groupings = []Grouping{{"CloseDate", "ASC", ""}} }, false},
		{"bad granularity", func(d *Definition) { d.Format = "Summary"; d.Groupings = []Grouping{{"CloseDate", "ASC", "Week"}} }, true},
		{"address", func(d *Definition) { d.Columns = []string{"Address"} }, true},
		{"location", func(d *Definition) { d.Columns = []string{"Location"} }, true},
		{"ownerless mine", func(d *Definition) { d.Object = "NoOwner"; d.Scope = "Mine" }, true},
		{"ownerless everything", func(d *Definition) { d.Object = "NoOwner" }, false},
		{"setup", func(d *Definition) { d.Object = "PermissionSet" }, true},
		{"unknown object", func(d *Definition) { d.Object = "Missing" }, true},
		{"bad format", func(d *Definition) { d.Format = "Matrix" }, true},
		{"bad scope", func(d *Definition) { d.Scope = "Team" }, true},
		{"path filter", func(d *Definition) {
			d.Filters = []listviews.Filter{{Field: "Account.Industry", Operation: "equals", Value: "Tech"}}
		}, false},
		{"invalid typed filter", func(d *Definition) {
			d.Filters = []listviews.Filter{{Field: "Amount", Operation: "equals", Value: "secret"}}
		}, true},
		{"sort", func(d *Definition) {
			d.Columns = append(d.Columns, "Account.Owner.Name")
			d.SortPath = "Account.Owner.Name"
			d.SortDirection = "DESC"
		}, false},
		{"bad sort", func(d *Definition) { d.SortPath = "Name"; d.SortDirection = "sideways" }, true},
		{"sort outside columns", func(d *Definition) { d.SortPath = "Amount"; d.SortDirection = "ASC" }, true},
	}
	for _, n := range []int{30, 31} {
		cases = append(cases, struct {
			name   string
			change func(*Definition)
			bad    bool
		}{fmt.Sprint("columns", n), func(d *Definition) {
			d.Columns = nil
			for i := 0; i < n; i++ {
				d.Columns = append(d.Columns, fmt.Sprint("F", i))
			}
		}, n > 30})
	}
	for _, n := range []int{10, 11} {
		cases = append(cases, struct {
			name   string
			change func(*Definition)
			bad    bool
		}{fmt.Sprint("filters", n), func(d *Definition) {
			for i := 0; i < n; i++ {
				d.Filters = append(d.Filters, listviews.Filter{Field: "Name", Operation: "equals", Value: "x"})
			}
		}, n > 10})
	}
	for _, n := range []int{2, 3} {
		cases = append(cases, struct {
			name   string
			change func(*Definition)
			bad    bool
		}{fmt.Sprint("groupings", n), func(d *Definition) {
			d.Format = "Summary"
			for _, p := range []string{"Name", "CloseDate", "Amount"}[:n] {
				d.Groupings = append(d.Groupings, Grouping{Path: p, Order: "ASC"})
			}
		}, n > 2})
	}
	for _, n := range []int{5, 6} {
		cases = append(cases, struct {
			name   string
			change func(*Definition)
			bad    bool
		}{fmt.Sprint("measures", n), func(d *Definition) {
			for i := 0; i < n; i++ {
				d.Measures = append(d.Measures, Measure{"SUM", fmt.Sprint("N", i)})
			}
		}, n > 5})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := catalog()
			for i := 0; i < 31; i++ {
				s.Objects[0].Fields = append(s.Objects[0].Fields, metadata.Complete(metadata.Field{Name: fmt.Sprint("F", i), Options: metadata.Options{Kind: fieldtype.Text}}))
			}
			for i := 0; i < 6; i++ {
				s.Objects[0].Fields = append(s.Objects[0].Fields, metadata.Complete(metadata.Field{Name: fmt.Sprint("N", i), Options: metadata.Options{Kind: fieldtype.Number}}))
			}
			d := definition()
			tc.change(&d)
			_, e := Validate(s, d)
			if (e != nil) != tc.bad {
				t.Fatalf("error %v", e)
			}
			if e != nil && (strings.Contains(e.Error(), "secret") || !strings.Contains(e.Error(), "Invalid report")) {
				t.Fatal(e)
			}
			if tc.name == "date default" && d.Groupings[0].DateGranularity != "Day" {
				t.Fatal("date granularity not defaulted")
			}
		})
	}
}

// spec: rpt-02, rpt-07
func TestValidateDistinctPaths(t *testing.T) {
	d := definition()
	d.Columns = append(d.Columns, "Account.Owner.Name")
	d.Filters = []listviews.Filter{{Field: "name", Operation: "equals", Value: "x"}}
	paths, e := Validate(catalog(), d)
	if e != nil || len(paths) != 2 {
		t.Fatalf("%+v %v", paths, e)
	}
}

// spec: rpt-01, rpt-02
func TestSharedFilterRules(t *testing.T) {
	f := catalog().Objects[2].Fields[0]
	filter := listviews.Filter{Field: "Account.Owner.Name", Operation: "contains", Value: "O'Brien%"}
	q, e := listviews.FilterSOQL("Account.Owner.Name", f, filter)
	if e != nil || q != `Account.Owner.Name LIKE '%O\'Brien\%%'` {
		t.Fatalf("%s %v", q, e)
	}
	if listviews.ValidFilter(f, "includes", "x") {
		t.Fatal("invalid operator accepted")
	}
	filter.Operation = "includes"
	if _, e = listviews.FilterSOQL("Account.Owner.Name", f, filter); e == nil {
		t.Fatal("invalid filter compiled")
	}
}

// spec: rpt-01
func TestMeasureEngineKinds(t *testing.T) {
	for _, kind := range []fieldtype.Kind{fieldtype.Number, fieldtype.Currency, fieldtype.Percent, fieldtype.Date, fieldtype.DateTime, fieldtype.Text, fieldtype.TextArea, fieldtype.Email, fieldtype.Phone, fieldtype.Url, fieldtype.AutoNumber, fieldtype.PersonName, fieldtype.Picklist, fieldtype.Id, fieldtype.Lookup, fieldtype.MasterDetail, fieldtype.Checkbox, fieldtype.LongTextArea, fieldtype.MultiselectPicklist, fieldtype.Address} {
		for _, fn := range []string{"SUM", "AVG", "MIN", "MAX"} {
			t.Run(string(kind)+fn, func(t *testing.T) {
				s := catalog()
				s.Objects[0].Fields = append(s.Objects[0].Fields, metadata.Complete(metadata.Field{Name: "MeasureField", Options: metadata.Options{Kind: kind}}))
				d := definition()
				d.Measures = []Measure{{fn, "MeasureField"}}
				_, e := Validate(s, d)
				want := kind.Numeric()
				if fn == "MIN" || fn == "MAX" {
					switch kind {
					case fieldtype.Date, fieldtype.DateTime, fieldtype.Text, fieldtype.TextArea, fieldtype.Email, fieldtype.Phone, fieldtype.Url, fieldtype.AutoNumber, fieldtype.PersonName, fieldtype.Picklist:
						want = true
					}
				}
				if (e == nil) != want {
					t.Fatalf("accepted=%v want=%v error=%v", e == nil, want, e)
				}
			})
		}
	}
}

// spec: rpt-02, rpt-05, rpt-07
func TestDefinitionSemanticPaths(t *testing.T) {
	s := catalog()
	d := definition()
	d.Format = "Summary"
	d.Columns = []string{"Amount"}
	d.Filters = []listviews.Filter{{Field: "Account.Industry", Operation: "equals", Value: "Tech"}}
	d.Groupings = []Grouping{{"Account.Owner.Name", "DESC", ""}}
	d.Measures = []Measure{{"MAX", "CloseDate"}}
	d.SortPath = "Amount"
	d.SortDirection = "ASC"
	paths, e := Validate(s, d)
	if e != nil || len(paths) != 4 {
		t.Fatalf("paths %+v error %v", paths, e)
	}
	ids := d.ObjectIDs(paths)
	if strings.Join(ids, ",") != "acct,opp,user" {
		t.Fatal(ids)
	}
	for _, field := range []string{"CloseDate", "At"} {
		for _, granularity := range []string{"Day", "Month", "Quarter", "Year"} {
			d.Groupings = []Grouping{{field, "ASC", granularity}}
			if _, e := Validate(s, d); e != nil {
				t.Fatalf("%s %s: %v", field, granularity, e)
			}
		}
	}
	s.Objects[0].Queryable = false
	if _, e := Validate(s, d); e == nil {
		t.Fatal("non-queryable base accepted")
	}
}
