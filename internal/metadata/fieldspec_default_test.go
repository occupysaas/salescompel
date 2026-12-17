package metadata_test

import (
	. "salescompel/internal/metadata"
	"strings"
	"testing"
)

// Plan 64: BuildField takes a default-value formula on the types that allow one.
func TestBuildFieldDefaultFormula(t *testing.T) {
	s, project := specSnapshot()
	f, _, err := BuildField(FieldInput{Name: "When__c", Label: "When", Type: "Date", DefaultFormula: ptr("TODAY()+7")}, project, s, false)
	if err != nil || f.DefaultValueFormula == nil || *f.DefaultValueFormula != "TODAY()+7" || !f.DefaultedOnCreate {
		t.Fatalf("date default: %v %#v", err, f)
	}
	// A picklist keeps its value default and a default formula side by side.
	ab := []PicklistValue{{Value: "A", Label: "A", Active: true}, {Value: "B", Label: "B", Active: true}}
	f, _, err = BuildField(FieldInput{Name: "Stage__c", Label: "Stage", Type: "Picklist", Values: ab, Default: ptr("A"), DefaultFormula: ptr(`"B"`)}, project, s, false)
	if err != nil || f.DefaultValueFormula == nil || *f.DefaultValueFormula != `"B"` || !f.PicklistValues[0].DefaultValue || f.PicklistValues[1].DefaultValue {
		t.Fatalf("picklist default: %v %#v", err, f)
	}
	for name, in := range map[string]FieldInput{
		"checkbox":       {Name: "A__c", Label: "A", Type: "Checkbox", DefaultFormula: ptr("true")},
		"long text area": {Name: "A__c", Label: "A", Type: "LongTextArea", DefaultFormula: ptr(`"x"`)},
		"lookup":         {Name: "A__c", Label: "A", Type: "Lookup", ReferenceTo: "Account", DefaultFormula: ptr(`"x"`)},
		"roll-up":        {Name: "A__c", Label: "A", Type: "RollupSummary", Summary: &Summary{}, DefaultFormula: ptr("1")},
	} {
		if _, _, err := BuildField(in, project, s, false); err == nil || !strings.Contains(err.Error(), "default formula does not apply") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err := BuildField(FieldInput{Name: "A__c", Label: "A", Type: "Text", Length: 10, DefaultFormula: ptr("   ")}, project, s, false); err == nil || !strings.Contains(err.Error(), "default formula is empty") {
		t.Errorf("blank default: %v", err)
	}
}
