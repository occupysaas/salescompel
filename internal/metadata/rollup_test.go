package metadata_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"salescompel/internal/fieldtype"
	. "salescompel/internal/metadata"
)

func rollupNumber(name string, k fieldtype.Kind, precision, scale int) Field {
	return Complete(Field{Name: name, Label: name, Nillable: true, Createable: true, Updateable: true, Precision: precision, Scale: scale, Options: Options{Kind: k}})
}

func rollupPlain(name string, k fieldtype.Kind) Field {
	return Complete(Field{Name: name, Label: name, Nillable: true, Createable: true, Updateable: true, Options: Options{Kind: k}})
}

func rollupRef(name string, k fieldtype.Kind, parent, behavior string) Field {
	lookup := k == fieldtype.Lookup
	return Complete(Field{Name: name, Label: name, Nillable: lookup, Createable: true, Updateable: lookup, ReferenceTo: []string{parent},
		RelationshipName: ptr(strings.TrimSuffix(name, "__c") + "__r"), Options: Options{Kind: k, DeleteBehavior: behavior}})
}

func rollupObject(name string, standard bool, fields ...Field) Object {
	return Object{Name: name, Label: name, PluralLabel: name + "s", Standard: standard, Schema: "sc_records", Table: "o_" + strings.ToLower(name),
		Fields: append([]Field{{Name: "Id", Options: Options{Kind: fieldtype.Id}}}, fields...)}
}

// rollupSnapshot holds the master Project__c, the detail Item__c and
// Other__c, a custom object Item__c does not point to.
func rollupSnapshot() (Snapshot, Object) {
	calc := rollupNumber("Calc__c", fieldtype.Number, 18, 0)
	calc.Calculated = true
	detail := append([]Field{
		rollupRef("Project__c", fieldtype.MasterDetail, "Project__c", "Cascade"),
		rollupNumber("Amount__c", fieldtype.Currency, 16, 2),
		rollupNumber("Rate__c", fieldtype.Percent, 5, 2),
		rollupNumber("Qty__c", fieldtype.Number, 10, 3),
		rollupPlain("Due__c", fieldtype.Date),
		rollupPlain("Done__c", fieldtype.DateTime),
		rollupPlain("Name__c", fieldtype.Text),
		rollupPlain("Seq__c", fieldtype.AutoNumber),
		calc,
		rollupPlain("Notes__c", fieldtype.LongTextArea),
		rollupPlain("Tags__c", fieldtype.MultiselectPicklist),
		rollupRef("Owner__c", fieldtype.Lookup, "Account", "SetNull"),
	}, append(AuditFields(), ViewDateFields()...)...)
	project := rollupObject("Project__c", false)
	s := Snapshot{Tenant: "t", Objects: append(StandardObjects(), project, rollupObject("Item__c", false, detail...), rollupObject("Other__c", false))}
	return s, project
}

func rollupInput(op, field string, filters ...SummaryFilter) FieldInput {
	return FieldInput{Object: "Project__c", Name: "Total__c", Label: "Total", Type: "RollupSummary",
		Summary: &Summary{Detail: "Item__c", ForeignKey: "Project__c", Operation: op, Field: field, Filters: filters}}
}

// rollupMaster adds n count roll-ups R00__c… to master.
func rollupMaster(t *testing.T, s Snapshot, master Object, n int) Object {
	t.Helper()
	master.Fields = append([]Field{}, master.Fields...)
	for i := 0; i < n; i++ {
		in := rollupInput("count", "")
		in.Name, in.Label = fmt.Sprintf("R%02d__c", i), fmt.Sprintf("R%02d", i)
		f, _, err := BuildField(in, master, s, false)
		if err != nil {
			t.Fatalf("roll-up %d: %v", i, err)
		}
		master.Fields = append(master.Fields, f)
	}
	return master
}

func TestRollupDefinitionKinds(t *testing.T) {
	s, project := rollupSnapshot()
	cases := []struct {
		name string
		in   FieldInput
		kind fieldtype.Kind
		p, s int
		ddl  string
	}{
		{"count", rollupInput("count", ""), fieldtype.Number, 18, 0, "numeric(18,0) DEFAULT 0"},
		{"sum currency", rollupInput("sum", "Amount__c"), fieldtype.Currency, 18, 2, "numeric(18,2) DEFAULT 0"},
		{"sum percent", rollupInput("sum", "Rate__c"), fieldtype.Percent, 18, 2, "numeric(18,2) DEFAULT 0"},
		{"min date", rollupInput("min", "Due__c"), fieldtype.Date, 0, 0, "date"},
		{"max datetime", rollupInput("max", "Done__c"), fieldtype.DateTime, 0, 0, "timestamptz"},
		{"max number", rollupInput("max", "Qty__c"), fieldtype.Number, 10, 3, "numeric(10,3)"},
		{"upper case operation", rollupInput("SUM", "Amount__c"), fieldtype.Currency, 18, 2, "numeric(18,2) DEFAULT 0"},
		{"mixed case operation", rollupInput("Sum", "Amount__c"), fieldtype.Currency, 18, 2, "numeric(18,2) DEFAULT 0"},
	}
	for _, c := range cases {
		f, ddl, err := BuildField(c.in, project, s, false)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if f.Options.Kind != c.kind || f.Precision != c.p || f.Scale != c.s || ddl.Type != c.ddl || ddl.Check != "" || ddl.ForeignKey != "" {
			t.Errorf("%s: kind %s (%d,%d) ddl %#v", c.name, f.Options.Kind, f.Precision, f.Scale, ddl)
		}
		if !f.Calculated || !f.Nillable || f.Createable || f.Updateable || f.DefaultValue != nil || f.Unique || f.ExternalID || f.ID == "" || f.Column != "f_"+f.ID {
			t.Errorf("%s: flags %#v", c.name, f)
		}
		if f.Options.Summary == nil || f.Options.Summary.Operation != strings.ToLower(c.in.Summary.Operation) {
			t.Errorf("%s: summary %#v", c.name, f.Options.Summary)
		}
	}
	// Names take the catalog's casing; the stored definition is a copy.
	in := rollupInput("max", "qty__c", SummaryFilter{Field: "name__c", Operation: "equals", Value: "x"})
	in.Summary.Detail, in.Summary.ForeignKey = "item__c", "project__c"
	f, _, err := BuildField(in, project, s, false)
	if err != nil {
		t.Fatal(err)
	}
	want := Summary{Detail: "Item__c", ForeignKey: "Project__c", Operation: "max", Field: "Qty__c", Filters: []SummaryFilter{{Field: "Name__c", Operation: "equals", Value: "x"}}}
	in.Summary.Detail, in.Summary.Filters[0].Value = "Other__c", "changed"
	if f.Options.Summary == nil || !reflect.DeepEqual(*f.Options.Summary, want) {
		t.Fatalf("stored summary %#v", f.Options.Summary)
	}
}

func TestRollupDefinitionColumnDefault(t *testing.T) {
	s, project := rollupSnapshot()
	for _, in := range []FieldInput{rollupInput("count", ""), rollupInput("sum", "Qty__c")} {
		if _, ddl, err := BuildField(in, project, s, false); err != nil || !strings.HasSuffix(ddl.Type, " DEFAULT 0") {
			t.Errorf("%s: %q %v", in.Summary.Operation, ddl.Type, err)
		}
	}
	for _, in := range []FieldInput{rollupInput("min", "Qty__c"), rollupInput("max", "Amount__c"), rollupInput("min", "Due__c")} {
		if _, ddl, err := BuildField(in, project, s, false); err != nil || strings.Contains(ddl.Type, "DEFAULT") {
			t.Errorf("%s %s: %q %v", in.Summary.Operation, in.Summary.Field, ddl.Type, err)
		}
	}
}

func TestRollupDefinitionLimit(t *testing.T) {
	s, project := rollupSnapshot()
	limit := fmt.Sprintf("at most %d roll-up summary fields", MaxRollupsPerObject)
	m := rollupMaster(t, s, project, MaxRollupsPerObject-1)
	f, _, err := BuildField(rollupInput("count", ""), m, s, false)
	if err != nil {
		t.Fatalf("roll-up %d refused: %v", MaxRollupsPerObject, err)
	}
	m.Fields = append(m.Fields, f)
	extra := rollupInput("count", "")
	extra.Name = "Extra__c"
	if _, _, err := BuildField(extra, m, s, false); err == nil || !strings.Contains(err.Error(), limit) {
		t.Fatalf("roll-up %d: %v", MaxRollupsPerObject+1, err)
	}
	// Stored artifacts are not live roll-ups and do not count.
	stored := s
	for i := 0; i < MaxRollupsPerObject; i++ {
		stored.Stored = append(stored.Stored, StoredField{Object: "Project__c", Name: fmt.Sprintf("S%02d__c", i), Label: "S", Kind: "RollupSummary"})
	}
	if _, _, err := BuildField(rollupInput("count", ""), project, stored, false); err != nil {
		t.Fatalf("stored artifacts counted: %v", err)
	}
}

func TestRollupDefinitionReplace(t *testing.T) {
	s, project := rollupSnapshot()
	total, _, err := BuildField(rollupInput("count", ""), project, s, false)
	if err != nil {
		t.Fatal(err)
	}
	held := project
	held.Fields = append(append([]Field{}, project.Fields...), total)
	if _, _, err := BuildField(rollupInput("count", ""), held, s, false); err == nil || err.Error() != "field already exists" {
		t.Fatalf("BuildField of an existing name: %v", err)
	}
	n := len(held.Fields)
	changed, _, err := BuildRollupChange(rollupInput("sum", "Amount__c"), held, s)
	if err != nil || changed.Options.Kind != fieldtype.Currency {
		t.Fatalf("change refused: %v %s", err, changed.Options.Kind)
	}
	if len(held.Fields) != n || held.Fields[n-1].Name != "Total__c" {
		t.Fatalf("caller's fields changed: %d", len(held.Fields))
	}
	text := rollupInput("count", "")
	text.Type = "Text"
	if _, _, err := BuildRollupChange(text, held, s); err == nil {
		t.Fatal("change of a non roll-up type accepted")
	}
	plain := project
	plain.Fields = append(append([]Field{}, project.Fields...), rollupPlain("Total__c", fieldtype.Text))
	if _, _, err := BuildRollupChange(rollupInput("count", ""), plain, s); err == nil || !strings.Contains(err.Error(), "field Total__c is not a roll-up summary field") {
		t.Fatalf("change over a Text field: %v", err)
	}
	limit := fmt.Sprintf("at most %d roll-up summary fields", MaxRollupsPerObject)
	full := rollupMaster(t, s, project, MaxRollupsPerObject)
	n = len(full.Fields)
	in := rollupInput("max", "Qty__c")
	in.Name = "R00__c"
	if _, _, err := BuildRollupChange(in, full, s); err != nil {
		t.Fatalf("change on a full object refused: %v", err)
	}
	if len(full.Fields) != n || full.Fields[1].Name != "R00__c" {
		t.Fatalf("caller's fields changed: %d", len(full.Fields))
	}
	in.Name = "New__c"
	if _, _, err := BuildField(in, full, s, false); err == nil || !strings.Contains(err.Error(), limit) {
		t.Fatalf("new roll-up on a full object: %v", err)
	}
	if _, _, err := BuildRollupChange(in, full, s); err == nil || !strings.Contains(err.Error(), limit) {
		t.Fatalf("change of an absent name on a full object: %v", err)
	}
}

func TestRollupDefinitionRoundTrip(t *testing.T) {
	s, project := rollupSnapshot()
	f, _, err := BuildField(rollupInput("sum", "Amount__c", SummaryFilter{Field: "Name__c", Operation: "equals", Value: "x"}), project, s, false)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := EncodeDefinition(f)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeDefinition(raw)
	if err != nil || got.Options.Summary == nil || !reflect.DeepEqual(got.Options.Summary, f.Options.Summary) {
		t.Fatalf("round trip %v %#v", err, got.Options.Summary)
	}
	bad := strings.Replace(string(raw), `"summary":{`, `"summary":{"bogus":1,`, 1)
	if bad == string(raw) {
		t.Fatalf("no summary member in %s", raw)
	}
	if _, err := DecodeDefinition([]byte(bad)); err == nil {
		t.Fatal("unknown summary key accepted")
	}
	// A stored filter that compares with another field fails the load.
	compare := strings.Replace(string(raw), `"value":"x"`, `"value":"x","valueField":"Qty__c"`, 1)
	if compare == string(raw) {
		t.Fatalf("no filter value in %s", raw)
	}
	if _, err := DecodeDefinition([]byte(compare)); err == nil || !strings.Contains(err.Error(), "compares with another field") {
		t.Fatalf("stored valueField: %v", err)
	}
}

func TestRollupBinAlongReaches(t *testing.T) {
	md, cascade, setNull := fieldtype.MasterDetail, "Cascade", "SetNull"
	s := Snapshot{Tenant: "t", Objects: []Object{
		rollupObject("PricebookEntry", true),
		rollupObject("Project__c", false),
		rollupObject("A__c", false, rollupRef("Entry__c", md, "PricebookEntry", cascade)),
		rollupObject("B__c", false, rollupRef("Entry__c", fieldtype.Lookup, "PricebookEntry", cascade)),
		rollupObject("C__c", false, rollupRef("A__c", md, "A__c", cascade)),
		rollupObject("D__c", false, rollupRef("Entry__c", fieldtype.Lookup, "PricebookEntry", setNull)),
		rollupObject("E__c", false, rollupRef("Project__c", md, "Project__c", cascade)),
		rollupObject("X__c", false, rollupRef("Y__c", md, "Y__c", cascade)),
		rollupObject("Y__c", false, rollupRef("X__c", md, "X__c", cascade)),
	}}
	want := map[string]bool{"PricebookEntry": true, "pricebookentry": true, "A__c": true, "B__c": true, "c__c": true, "D__c": false, "E__c": false, "X__c": false, "Y__c": false, "Project__c": false, "Nope__c": false}
	for object, w := range want {
		if got := BinAlongReaches(s, object); got != w {
			t.Errorf("%s: %v, want %v", object, got, w)
		}
	}
}

func TestRollupsOver(t *testing.T) {
	md := fieldtype.MasterDetail
	link := rollupObject("Link__c", false, rollupRef("Project__c", md, "Project__c", "Cascade"), rollupRef("Team__c", md, "Team__c", "Cascade"),
		rollupNumber("Hours__c", fieldtype.Number, 10, 2))
	project, team := rollupObject("Project__c", false), rollupObject("Team__c", false)
	s := Snapshot{Tenant: "t", Objects: []Object{project, team, link}}
	build := func(master Object, name, fk, op, field string) Field {
		f, _, err := BuildField(FieldInput{Name: name, Label: name, Type: "RollupSummary", Summary: &Summary{Detail: "Link__c", ForeignKey: fk, Operation: op, Field: field}}, master, s, false)
		if err != nil {
			t.Fatalf("%s.%s: %v", master.Name, name, err)
		}
		return f
	}
	project.Fields = append(project.Fields, build(project, "Links__c", "Project__c", "count", ""), build(project, "Hours__c", "Project__c", "sum", "Hours__c"))
	team.Fields = append(team.Fields, build(team, "Links__c", "Team__c", "count", ""))
	s.Objects = []Object{project, team, link}
	got := s.RollupsOver("link__c")
	if len(got) != 3 || got[0].Master != "Project__c" || got[0].Field.Name != "Links__c" || got[1].Master != "Project__c" || got[1].Field.Name != "Hours__c" || got[2].Master != "Team__c" {
		t.Fatalf("roll-ups over Link__c %#v", got)
	}
	if on := RollupsOn(project); len(on) != 2 || on[0].Name != "Links__c" || on[1].Name != "Hours__c" {
		t.Fatalf("roll-ups on Project__c %#v", on)
	}
	if got := s.RollupsOver("Project__c"); got != nil {
		t.Fatalf("roll-ups over Project__c %#v", got)
	}
	if on := RollupsOn(link); on != nil {
		t.Fatalf("roll-ups on Link__c %#v", on)
	}
}
