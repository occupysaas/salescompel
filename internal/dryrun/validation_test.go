package dryrun

import (
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/validation"
	"testing"
)

func TestDryRunRuleCells(t *testing.T) {
	for _, tc := range []struct {
		kind fieldtype.Kind
		raw  string
		want any
		ok   bool
	}{
		{fieldtype.Number, "1.25", "1.25", true}, {fieldtype.Number, "too many", nil, false}, {fieldtype.Date, "2026-02-29", nil, false}, {fieldtype.Date, "2024-02-29", "2024-02-29", true}, {fieldtype.DateTime, "2026-12-01T16:00:00-0500", "2026-12-01T21:00:00Z", true}, {fieldtype.Checkbox, "0", false, true}, {fieldtype.Checkbox, "true", true, true}, {fieldtype.Checkbox, "maybe", nil, false}, {fieldtype.Number, "", nil, true},
	} {
		f := metadata.Field{Options: metadata.Options{Kind: tc.kind}, Precision: 18, Scale: 2}
		got, ok := ruleCell(f, catalogRule(f), tc.raw)
		if ok != tc.ok || ok && got != tc.want {
			t.Errorf("%s %q got %v %v", tc.kind, tc.raw, got, ok)
		}
	}
}

func TestDryRunNewParentUnavailable(t *testing.T) {
	target := Target{Meta: MetadataView{Objects: map[string]FieldSet{
		"child__c":  {"parent__c": {Name: "Parent__c", Type: "Lookup", ReferenceTo: "Parent__c"}},
		"parent__c": {"name": {Name: "Name", Type: "Text"}},
	}}}
	snap := target.ruleSnapshot()
	c, p := validation.Check(&snap, validation.Rule{Object: "Child__c", Formula: "Parent__r.Name = 'Example'"})
	if len(p) > 0 {
		t.Fatal(p)
	}
	if parentsAvailable(c, target.Catalog) {
		t.Fatal("parent table exists only in metadata")
	}
}
