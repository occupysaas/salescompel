package metadata_test

import (
	"strings"
	"testing"

	"salescompel/internal/fieldtype"
	. "salescompel/internal/metadata"
)

func TestRollupDefinitionChecks(t *testing.T) {
	s, project := rollupSnapshot()
	other, _ := s.Object("Other__c")
	named := project
	named.Fields = append(append([]Field{}, project.Fields...), rollupPlain("total__c", fieldtype.Text))
	setup := SetupObjects()[0]
	if !IsSetupObject(setup.Name) {
		t.Fatalf("%s is not a setup object", setup.Name)
	}
	// RecentlyViewed is a view over sc_ui that LoadSnapshot adds (Plan 58).
	recent := Object{Name: RecentlyViewedObject, Label: "Recently Viewed", Standard: true, Schema: "sc_ui", Table: "recent_views", Fields: RecentlyViewedFields()}
	with := func(change func(*FieldInput)) FieldInput {
		in := rollupInput("count", "")
		change(&in)
		return in
	}
	filtered := func(field string) FieldInput {
		return rollupInput("count", "", SummaryFilter{Field: field, Operation: "equals", Value: "x"})
	}
	type check struct {
		name   string
		target Object
		in     FieldInput
		want   string
	}
	refused := func(member string, change func(*FieldInput)) check {
		return check{member, project, with(change), "invalid field: " + member + " does not apply to a roll-up summary field"}
	}
	checks := []check{
		{"no summary", project, with(func(in *FieldInput) { in.Summary = nil }), "needs a summary definition"},
		refused("required", func(in *FieldInput) { in.Required = true }),
		refused("reference to", func(in *FieldInput) { in.ReferenceTo = "Account" }),
		refused("delete behavior", func(in *FieldInput) { in.DeleteBehavior = "SetNull" }),
		refused("reparentable", func(in *FieldInput) { in.Reparentable = true }),
		refused("display format", func(in *FieldInput) { in.DisplayFormat = "A-{0}" }),
		refused("starting number", func(in *FieldInput) { in.StartingNumber = 1 }),
		refused("visible lines", func(in *FieldInput) { in.VisibleLines = 3 }),
		refused("relationship name", func(in *FieldInput) { in.RelationshipName = "Total__r" }),
		refused("child relationship name", func(in *FieldInput) { in.ChildRelationshipName = "Totals" }),
		refused("length", func(in *FieldInput) { in.Length = 10 }),
		refused("precision", func(in *FieldInput) { in.Precision = 5 }),
		refused("scale", func(in *FieldInput) { in.Scale = 2 }),
		refused("default", func(in *FieldInput) { in.Default = ptr("0") }),
		refused("values", func(in *FieldInput) { in.Values = values(1) }),
		refused("restricted", func(in *FieldInput) { in.Restricted = true }),
		refused("unique", func(in *FieldInput) { in.Unique = true }),
		refused("external ID", func(in *FieldInput) { in.ExternalID = true }),
		{"bad name", project, with(func(in *FieldInput) { in.Name = "Total" }), "invalid name or label"},
		{"bad label", project, with(func(in *FieldInput) { in.Label = " " }), "invalid name or label"},
		{"name taken", named, rollupInput("count", ""), "field already exists"},
		{"setup master", setup, rollupInput("count", ""), setup.Name + " cannot carry a roll-up summary field"},
		{"recently viewed master", recent, rollupInput("count", ""), "RecentlyViewed cannot carry a roll-up summary field"},
		{"unknown detail", project, with(func(in *FieldInput) { in.Summary.Detail = "Nope__c" }), `roll-up detail object "Nope__c" does not exist`},
		{"standard detail", project, with(func(in *FieldInput) { in.Summary.Detail = "Account" }), "roll-up detail object Account is not a custom object"},
		{"unknown foreign key", project, with(func(in *FieldInput) { in.Summary.ForeignKey = "Nope__c" }), `roll-up foreign key "Nope__c" is not a field of Item__c`},
		{"lookup foreign key", project, with(func(in *FieldInput) { in.Summary.ForeignKey = "Owner__c" }), "roll-up foreign key Owner__c is not a master-detail field"},
		{"foreign key to another master", other, rollupInput("count", ""), "roll-up foreign key Project__c does not point to Other__c"},
		{"unknown operation", project, rollupInput("avg", ""), `roll-up operation "avg" is not count, sum, min or max`},
		{"count with a field", project, rollupInput("count", "Amount__c"), "a count roll-up takes no summarized field"},
		{"sum without a field", project, rollupInput("sum", ""), "a sum roll-up needs a summarized field"},
		{"min without a field", project, rollupInput("min", ""), "a min roll-up needs a summarized field"},
		{"max without a field", project, rollupInput("max", ""), "a max roll-up needs a summarized field"},
		{"unknown summarized field", project, rollupInput("sum", "Nope__c"), `summarized field "Nope__c" is not a field of Item__c`},
		{"auto number summarized", project, rollupInput("max", "Seq__c"), "summarized field Seq__c is an auto number field"},
		{"calculated summarized", project, rollupInput("max", "Calc__c"), "summarized field Calc__c is calculated"},
		{"sum of date", project, rollupInput("sum", "Due__c"), "a sum roll-up cannot summarize a Date field"},
		{"min of text", project, rollupInput("min", "Name__c"), "a min roll-up cannot summarize a Text field"},
		{"unknown filter field", project, filtered("Nope__c"), `filter field "Nope__c" is not a field of Item__c`},
		{"calculated filter", project, filtered("Calc__c"), "filter field Calc__c is calculated"},
		{"long text filter", project, filtered("Notes__c"), "filter field Notes__c cannot be a LongTextArea field"},
		{"multi-select filter", project, filtered("Tags__c"), "filter field Tags__c cannot be a MultiselectPicklist field"},
		{"lookup filter", project, filtered("Owner__c"), "filter field Owner__c cannot be a Lookup field"},
		{"master-detail filter", project, filtered("Project__c"), "filter field Project__c cannot be a MasterDetail field"},
		{"summary on another type", project, with(func(in *FieldInput) { in.Type = "Number" }), "summary does not apply to Number"},
		{"value field filter", project, rollupInput("count", "", SummaryFilter{Field: "Name__c", Operation: "equals", ValueField: "Other__c"}), "compares with another field"},
	}
	for _, audit := range []string{"CreatedDate", "CreatedById", "LastModifiedDate", "LastModifiedById", "SystemModstamp", "IsDeleted"} {
		checks = append(checks,
			check{"audit summarized " + audit, project, rollupInput("max", audit), "summarized field " + audit + " is a system audit field"},
			check{"audit filter " + audit, project, filtered(audit), "filter field " + audit + " is a system audit field"})
	}
	// The view dates are per user: no detail column holds them (Plan 58).
	for _, view := range []string{"LastViewedDate", "LastReferencedDate"} {
		checks = append(checks,
			check{"view date summarized " + view, project, rollupInput("max", view), "summarized field " + view + " is a per-user view date"},
			check{"view date filter " + view, project, filtered(view), "filter field " + view + " is a per-user view date"})
	}
	for _, c := range checks {
		_, _, err := BuildField(c.in, c.target, s, false)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	// A filter on a plain field passes the structural checks.
	if _, _, err := BuildField(filtered("Name__c"), project, s, false); err != nil {
		t.Fatalf("plain filter refused: %v", err)
	}
}
