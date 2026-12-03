package listviews

import (
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/soql"
	"strings"
	"testing"
)

func filterObject() metadata.Object {
	o := metadata.Object{Name: "Opportunity"}
	for _, f := range []struct {
		name string
		kind fieldtype.Kind
	}{{"Id", fieldtype.Id}, {"Name", fieldtype.Text}, {"OwnerId", fieldtype.Lookup}, {"StageName", fieldtype.Picklist}, {"CloseDate", fieldtype.Date}, {"Amount", fieldtype.Currency}, {"Notes", fieldtype.TextArea}, {"Tags", fieldtype.MultiselectPicklist}, {"Won", fieldtype.Checkbox}, {"At", fieldtype.DateTime}} {
		o.Fields = append(o.Fields, metadata.Complete(metadata.Field{Name: f.name, Options: metadata.Options{Kind: f.kind}}))
	}
	return o
}
func validView() View {
	return View{Columns: []string{"Name"}, SortField: "Name", SortDirection: "ASC", FilterScope: "Everything"}
}
func TestFilterValidate(t *testing.T) {
	o := filterObject()
	for _, tc := range []struct {
		field, op, value string
		bad              bool
	}{{"Name", "includes", "secret", true}, {"CloseDate", "equals", "secret", true}, {"Notes", "lessThan", "secret", true}, {"Name", "equals", "O'Brien", false}, {"StageName", "notEqual", "Closed Won,Closed Lost", false}, {"CloseDate", "equals", "THIS_QUARTER", false}, {"CloseDate", "equals", "2026-12-03", false}, {"Amount", "lessThan", "123.45", false}, {"Tags", "includes", "One,Two", false}, {"Won", "equals", "true", false}, {"At", "greaterThan", "2026-12-03T00:00:00Z", false}, {"OwnerId", "equals", "005000000000001AAA", false}, {"Amount", "contains", "secret", true}, {"Won", "equals", "secret", true}, {"Name", "equals", "secret\x00", true}} {
		t.Run(tc.field+tc.op+tc.value, func(t *testing.T) {
			v := validView()
			v.Filters = []Filter{{tc.field, tc.op, tc.value}}
			e := Validate(o, v)
			if (e != nil) != tc.bad {
				t.Fatalf("error %v", e)
			}
			if e != nil && strings.Contains(e.Error(), "secret") {
				t.Fatal(e)
			}
		})
	}
	for _, n := range []int{0, 16} {
		v := validView()
		v.Columns = make([]string, n)
		if Validate(o, v) == nil {
			t.Fatal("column count", n)
		}
	}
	v := validView()
	for range 11 {
		v.Filters = append(v.Filters, Filter{"Name", "equals", "x"})
	}
	if Validate(o, v) == nil {
		t.Fatal("filter count")
	}
}
func TestFilterCompile(t *testing.T) {
	v := validView()
	v.FilterScope = "Mine"
	v.Filters = []Filter{{"StageName", "notEqual", "Closed Won,Closed Lost"}, {"CloseDate", "equals", "THIS_QUARTER"}}
	q, e := Compile(filterObject(), v, "005000000000001AAA", nil)
	want := "SELECT Name, Id FROM Opportunity WHERE StageName NOT IN ('Closed Won','Closed Lost') AND CloseDate = THIS_QUARTER AND OwnerId = '005000000000001AAA' ORDER BY Name ASC NULLS FIRST, Id ASC NULLS FIRST"
	if e != nil || q != want {
		t.Fatalf("%s %v", q, e)
	}
	v.Filters = []Filter{{"Name", "contains", "O'Brien%_\\"}}
	q, e = Compile(filterObject(), v, "u", &Sort{"Name", "DESC"})
	if e != nil || !strings.Contains(q, `O\'Brien\\%\\_\\\\`) || !strings.Contains(q, "DESC NULLS LAST, Id ASC NULLS FIRST") {
		t.Fatalf("%s %v", q, e)
	}
}

func TestFilterCompileEmptyRecent(t *testing.T) {
	v := validView()
	v.Builtin = "Recent"
	q, e := Compile(filterObject(), v, "u", nil)
	if e != nil || !strings.Contains(q, "WHERE Id = null ORDER BY") {
		t.Fatalf("empty recent must be executable and match nothing: %s %v", q, e)
	}
}

func TestFilterCompileAcceptedValuesParse(t *testing.T) {
	for _, tc := range []Filter{{"Amount", "equals", "+1"}, {"CloseDate", "equals", "THIS_QUARTER:2"}, {"Name", "notContain", "O'Brien"}} {
		v := validView()
		v.Filters = []Filter{tc}
		q, e := Compile(filterObject(), v, "u", nil)
		if tc.Value == "THIS_QUARTER:2" {
			if e == nil {
				t.Fatal("parameter on unparameterized date literal accepted")
			}
			continue
		}
		if e != nil {
			t.Fatal(e)
		}
		if _, e = soql.Parse(q); e != nil {
			t.Fatal(q, e)
		}
	}
}
