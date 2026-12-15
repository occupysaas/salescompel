package rollup_test

import (
	"fmt"
	"strings"
	"testing"

	"salescompel/internal/fieldtype"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/rollup"
)

func numberField(name string, k fieldtype.Kind, precision, scale int) metadata.Field {
	return metadata.Complete(metadata.Field{Name: name, Label: name, Nillable: true, Createable: true, Updateable: true,
		Precision: precision, Scale: scale, Options: metadata.Options{Kind: k}})
}

func plainField(name string, k fieldtype.Kind) metadata.Field {
	return metadata.Complete(metadata.Field{Name: name, Label: name, Nillable: true, Createable: true, Updateable: true, Options: metadata.Options{Kind: k}})
}

func masterDetail(name, parent string) metadata.Field {
	return metadata.Complete(metadata.Field{Name: name, Label: name, Createable: true, ReferenceTo: []string{parent},
		Options: metadata.Options{Kind: fieldtype.MasterDetail, DeleteBehavior: "Cascade"}})
}

func testObject(name string, standard bool, fields ...metadata.Field) metadata.Object {
	return metadata.Object{Name: name, Label: name, PluralLabel: name + "s", Standard: standard, Schema: "sc_records",
		Table: "o_" + strings.ToLower(name), Fields: append([]metadata.Field{{Name: "Id", Options: metadata.Options{Kind: fieldtype.Id}}}, fields...)}
}

// classifySnapshot holds the master Project__c and its detail Item__c, the
// standard Account and PricebookEntry, the junction Line__c (masters
// PricebookEntry and Project__c) and Sub__c, a detail of Line__c.
func classifySnapshot() metadata.Snapshot {
	calc := numberField("Calc__c", fieldtype.Number, 18, 0)
	calc.Calculated = true
	stage := plainField("Stage__c", fieldtype.Picklist)
	stage.PicklistValues = []metadata.PicklistValue{{Value: "WON", Label: "Won", Active: true}, {Value: "LOST", Label: "Lost", Active: true}}
	name := plainField("Name__c", fieldtype.Text)
	name.Length = 80
	item := testObject("Item__c", false,
		masterDetail("Project__c", "Project__c"),
		numberField("Amount__c", fieldtype.Currency, 16, 2),
		numberField("Qty__c", fieldtype.Number, 10, 3),
		plainField("Due__c", fieldtype.Date),
		plainField("Done__c", fieldtype.DateTime),
		name,
		stage,
		plainField("Flag__c", fieldtype.Checkbox),
		calc)
	line := testObject("Line__c", false,
		masterDetail("PricebookEntry__c", "PricebookEntry"),
		masterDetail("Project__c", "Project__c"),
		numberField("Amount__c", fieldtype.Currency, 16, 2))
	sub := testObject("Sub__c", false, masterDetail("Line__c", "Line__c"))
	return metadata.Snapshot{Tenant: "t", Objects: []metadata.Object{
		testObject("Project__c", false), item, testObject("Account", true), testObject("PricebookEntry", true), line, sub,
	}}
}

func classifyInput(op, field string, filters ...metadata.SummaryFilter) metadata.FieldInput {
	return metadata.FieldInput{Object: "Project__c", Name: "Total__c", Label: "Total", Type: "RollupSummary",
		Summary: &metadata.Summary{Detail: "Item__c", ForeignKey: "Project__c", Operation: op, Field: field, Filters: filters}}
}

func filterOn(field, op, value string) metadata.SummaryFilter {
	return metadata.SummaryFilter{Field: field, Operation: op, Value: value}
}

// withObject returns s with its object of o's name replaced by o.
func withObject(s metadata.Snapshot, o metadata.Object) metadata.Snapshot {
	objects := append([]metadata.Object{}, s.Objects...)
	for i := range objects {
		if strings.EqualFold(objects[i].Name, o.Name) {
			objects[i] = o
		}
	}
	s.Objects = objects
	return s
}

func mustObject(t *testing.T, s metadata.Snapshot, name string) metadata.Object {
	t.Helper()
	o, err := s.Object(name)
	if err != nil {
		t.Fatalf("object %s: %v", name, err)
	}
	return o
}

func TestRollupClassifySupported(t *testing.T) {
	s := classifySnapshot()
	won := []metadata.SummaryFilter{filterOn("Name__c", "equals", "WON"), filterOn("Stage__c", "equals", "WON")}
	cases := []struct {
		name string
		in   metadata.FieldInput
	}{
		{"count", classifyInput("count", "")},
		{"sum", classifyInput("sum", "Amount__c")},
		{"min date", classifyInput("min", "Due__c")},
		{"max datetime", classifyInput("max", "Done__c")},
		{"count with filters", classifyInput("count", "", won...)},
		{"sum with filters", classifyInput("sum", "Amount__c", won...)},
		{"min with filters", classifyInput("min", "Due__c", won...)},
		{"max with filters", classifyInput("max", "Done__c", won...)},
		{"qualified filter field", classifyInput("sum", "Amount__c", filterOn("Item__c.Name__c", "equals", "WON"))},
		{"bare filter field", classifyInput("sum", "Amount__c", filterOn("Name__c", "equals", "WON"))},
		{"qualified summarized field", classifyInput("sum", "Item__c.Amount__c")},
		{"upper case operation", classifyInput("SUM", "Amount__c")},
		{"date literal on a text field", classifyInput("count", "", filterOn("Name__c", "equals", "TODAY"))},
		{"date literal on a picklist field", classifyInput("count", "", filterOn("Stage__c", "equals", "TODAY"))},
		{"qualified foreign key", func() metadata.FieldInput {
			in := classifyInput("count", "")
			in.Summary.ForeignKey = "Item__c.Project__c"
			return in
		}()},
	}
	for _, c := range cases {
		v, reason, err := rollup.Classify(s, nil, c.in)
		if v != rollup.Supported || reason != "" || err != nil {
			t.Errorf("%s: verdict %d, reason %q, error %v", c.name, v, reason, err)
		}
	}
	in := classifyInput("SUM", "Item__c.Amount__c", filterOn("Item__c.Name__c", "equals", "WON"))
	if v, _, err := rollup.Classify(s, nil, in); v != rollup.Supported || err != nil {
		t.Fatalf("qualified input: verdict %d, error %v", v, err)
	}
	if in.Summary.Operation != "SUM" || in.Summary.Field != "Item__c.Amount__c" || in.Summary.Filters[0].Field != "Item__c.Name__c" {
		t.Fatalf("Classify changed its input: %+v", *in.Summary)
	}
	for _, ref := range []string{"Item__c.Name__c", "item__c.Name__c", "Name__c"} {
		if got, err := rollup.FieldRef("Item__c", ref); got != "Name__c" || err != nil {
			t.Errorf("FieldRef(%q) = %q, %v", ref, got, err)
		}
	}
	if got, err := rollup.FieldRef("Item__c", ""); got != "" || err != nil {
		t.Errorf("FieldRef of an empty reference = %q, %v", got, err)
	}
	if op, ok := rollup.Operation("Max"); op != "max" || !ok {
		t.Errorf(`Operation("Max") = %q, %v`, op, ok)
	}
}

func TestRollupClassifyUnsupported(t *testing.T) {
	s := classifySnapshot()
	formula := s
	formula.Stored = []metadata.StoredField{{Object: "Item__c", Name: "F__c", Label: "F", Kind: "Formula"}}
	stored := s
	stored.Stored = []metadata.StoredField{{Object: "item__c", Name: "s__c", Label: "S", Kind: "RollupSummary"}}
	kept := s
	kept.Stored = []metadata.StoredField{{Object: "Item__c", Name: "Shift__c", Label: "Shift", Kind: "Time"},
		{Object: "item__c", Name: "region__c", Label: "Region", Kind: "Picklist"}}
	amount := func(object, field string) bool { return object == "Item__c" && field == "Amount__c" }
	junction := classifyInput("count", "")
	junction.Summary.Detail = "Line__c"
	below := metadata.FieldInput{Object: "Line__c", Name: "Total__c", Label: "Total", Type: "RollupSummary",
		Summary: &metadata.Summary{Detail: "Sub__c", ForeignKey: "Line__c", Operation: "count"}}
	standard := classifyInput("count", "")
	standard.Summary.Detail = "Account"
	const (
		calculated = "the summarized field is a formula or a roll-up"
		relative   = "a filter uses a relative date"
		cascade    = "a price book entry cascade can delete the detail rows"
		storedOnly = "a filter field is kept only as a stored definition"
	)
	cases := []struct {
		name     string
		s        metadata.Snapshot
		computed rollup.Computed
		in       metadata.FieldInput
		want     string
	}{
		{"standard detail", s, nil, standard, "the detail object is a standard object"},
		{"calculated summarized field", s, nil, classifyInput("sum", "Calc__c"), calculated},
		{"stored formula summarized", formula, nil, classifyInput("sum", "F__c"), calculated},
		{"stored roll-up filter field", stored, nil, classifyInput("count", "", filterOn("S__c", "equals", "1")), "a filter field is a formula or a roll-up"},
		{"stored time filter field", kept, nil, classifyInput("count", "", filterOn("Shift__c", "equals", "10:00:00.000Z")), storedOnly},
		{"stored picklist filter field, other case", kept, nil, classifyInput("count", "", filterOn("Region__c", "equals", "East")), storedOnly},
		{"bundle computes the field", s, amount, classifyInput("sum", "Amount__c"), calculated},
		{"bundle computes the field, other case", s, amount, classifyInput("sum", "amount__c"), calculated},
		{"today on a date", s, nil, classifyInput("count", "", filterOn("Due__c", "equals", "TODAY")), relative},
		{"last n days on a date", s, nil, classifyInput("count", "", filterOn("Due__c", "equals", "LAST_N_DAYS:5")), relative},
		{"today on a datetime", s, nil, classifyInput("count", "", filterOn("Done__c", "equals", "TODAY")), relative},
		{"last n days on a datetime", s, nil, classifyInput("count", "", filterOn("Done__c", "equals", "LAST_N_DAYS:5")), relative},
		{"value field", s, nil, classifyInput("count", "", metadata.SummaryFilter{Field: "Name__c", Operation: "equals", ValueField: "Qty__c"}), "a filter compares with another field"},
		{"junction with a price book entry master", s, nil, junction, cascade},
		{"detail below a price book entry junction", s, nil, below, cascade},
	}
	for _, c := range cases {
		v, reason, err := rollup.Classify(c.s, c.computed, c.in)
		if v != rollup.Unsupported || reason != c.want || err != nil {
			t.Errorf("%s: verdict %d, reason %q, error %v; want reason %q", c.name, v, reason, err, c.want)
		}
	}
	// Without the bundle's answer the same field is live.
	if v, _, err := rollup.Classify(s, nil, classifyInput("sum", "Amount__c")); v != rollup.Supported || err != nil {
		t.Fatalf("plain sum: verdict %d, error %v", v, err)
	}
}

func TestRollupClassifyRedeploy(t *testing.T) {
	s := classifySnapshot()
	project := mustObject(t, s, "Project__c")
	total, _, err := metadata.BuildField(classifyInput("count", ""), project, s, false)
	if err != nil {
		t.Fatal(err)
	}
	live := project
	live.Fields = append(append([]metadata.Field{}, project.Fields...), total)
	ls := withObject(s, live)
	for _, in := range []metadata.FieldInput{classifyInput("count", ""), classifyInput("sum", "Amount__c")} {
		if v, reason, err := rollup.Classify(ls, nil, in); v != rollup.Supported || err != nil {
			t.Errorf("redeploy %s: verdict %d, reason %q, error %v", in.Summary.Operation, v, reason, err)
		}
	}
	full := project
	full.Fields = append([]metadata.Field{}, project.Fields...)
	for i := 0; i < metadata.MaxRollupsPerObject; i++ {
		in := classifyInput("count", "")
		in.Name, in.Label = fmt.Sprintf("R%02d__c", i), fmt.Sprintf("R%02d", i)
		f, _, err := metadata.BuildField(in, full, s, false)
		if err != nil {
			t.Fatalf("roll-up %d: %v", i, err)
		}
		full.Fields = append(full.Fields, f)
	}
	fs := withObject(s, full)
	change := classifyInput("sum", "Amount__c")
	change.Name, change.Label = "R00__c", "R00"
	if v, reason, err := rollup.Classify(fs, nil, change); v != rollup.Supported || err != nil {
		t.Errorf("change of R00__c: verdict %d, reason %q, error %v", v, reason, err)
	}
	extra := classifyInput("count", "")
	extra.Name, extra.Label = "R25__c", "R25"
	if v, _, err := rollup.Classify(fs, nil, extra); v != rollup.Invalid || err == nil || !strings.Contains(err.Error(), "at most 25") {
		t.Errorf("26th roll-up: verdict %d, error %v", v, err)
	}
}

func TestRollupClassifyInvalid(t *testing.T) {
	s := classifySnapshot()
	unknownDetail := classifyInput("count", "")
	unknownDetail.Summary.Detail = "Nope__c"
	cases := []struct {
		name string
		in   metadata.FieldInput
		want string
	}{
		{"within", classifyInput("count", "", filterOn("Done__c", "within", "2026-01-02T03:04:05Z")), "is not valid"},
		{"not a roll-up type", func() metadata.FieldInput {
			in := classifyInput("count", "")
			in.Type = "Number"
			return in
		}(), "is not a roll-up summary"},
		{"unknown operation", classifyInput("avg", "Amount__c"), "is not count, sum, min or max"},
		{"text on a number field", classifyInput("count", "", filterOn("Qty__c", "equals", "abc")), "is not valid"},
		{"summarized field of another object", classifyInput("sum", "Other__c.Amount__c"), "belongs to another object"},
		{"filter field of another object", classifyInput("count", "", filterOn("Other__c.Name__c", "equals", "a")), "belongs to another object"},
		{"filter field with two dots", classifyInput("count", "", filterOn("Item__c.Name__c.X", "equals", "a")), "is not valid"},
		{"unknown detail", unknownDetail, "does not exist"},
		{"unknown filter field", classifyInput("count", "", filterOn("Nope__c", "equals", "x")), "is not a field of Item__c"},
		{"no summary", metadata.FieldInput{Object: "Project__c", Name: "Total__c", Label: "Total", Type: "RollupSummary"}, "needs a summary definition"},
	}
	for _, c := range cases {
		v, reason, err := rollup.Classify(s, nil, c.in)
		if v != rollup.Invalid || reason != "" || err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: verdict %d, reason %q, error %v; want %q", c.name, v, reason, err, c.want)
		}
	}
	for _, ref := range []string{"Item__c.", ".Name__c", "Item__c..Name__c"} {
		if _, err := rollup.FieldRef("Item__c", ref); err == nil || !strings.Contains(err.Error(), "is not valid") {
			t.Errorf("FieldRef(%q): %v", ref, err)
		}
	}
	if op, ok := rollup.Operation("avg"); ok || op != "" {
		t.Errorf(`Operation("avg") = %q, %v`, op, ok)
	}
	// Two passes: an item that compares with another field is reported even
	// when an earlier item is invalid.
	both := classifyInput("count", "", filterOn("Qty__c", "equals", "abc"), metadata.SummaryFilter{Field: "Name__c", Operation: "equals", ValueField: "Qty__c"})
	if v, reason, err := rollup.Classify(s, nil, both); v != rollup.Unsupported || reason != "a filter compares with another field" || err != nil {
		t.Errorf("value field after an invalid item: verdict %d, reason %q, error %v", v, reason, err)
	}
}

func TestRollupClassifyFilterOperations(t *testing.T) {
	s := classifySnapshot()
	item := mustObject(t, s, "Item__c")
	values := []struct{ field, value string }{
		{"Name__c", "a"}, {"Stage__c", "WON"}, {"Flag__c", "true"}, {"Qty__c", "1"}, {"Amount__c", "1"},
		{"Due__c", "2026-01-02"}, {"Done__c", "2026-01-02T03:04:05Z"},
	}
	ops := []string{"equals", "notEqual", "lessThan", "greaterThan", "lessOrEqual", "greaterOrEqual", "contains", "notContain", "startsWith"}
	for _, kv := range values {
		f, ok := listviews.Field(item, kv.field)
		if !ok {
			t.Fatalf("no field %s", kv.field)
		}
		if !listviews.ValidFilter(f, "equals", kv.value) {
			t.Fatalf("%s: equals %q is not a valid filter", kv.field, kv.value)
		}
		for _, op := range ops {
			want := rollup.Invalid
			if listviews.ValidFilter(f, op, kv.value) {
				want = rollup.Supported
			}
			v, reason, err := rollup.Classify(s, nil, classifyInput("count", "", filterOn(kv.field, op, kv.value)))
			if v != want || reason != "" || (want == rollup.Invalid) != (err != nil) {
				t.Errorf("%s %s %q: verdict %d, reason %q, error %v; want verdict %d", kv.field, op, kv.value, v, reason, err, want)
			}
		}
	}
	for _, kv := range []struct{ field, value string }{{"Stage__c", "WON"}, {"Name__c", "a"}} {
		for _, op := range []string{"includes", "excludes"} {
			v, _, err := rollup.Classify(s, nil, classifyInput("count", "", filterOn(kv.field, op, kv.value)))
			if v != rollup.Invalid || err == nil {
				t.Errorf("%s %s %q: verdict %d, error %v; want invalid", kv.field, op, kv.value, v, err)
			}
		}
	}
}
