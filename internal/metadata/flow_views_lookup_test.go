package metadata_test

import (
	"testing"

	. "salescompel/internal/metadata"
)

// TestNoLookupToFlowViews: a lookup or master-detail field can't target a
// flow view; it would put a foreign key on the flow tables (Plan 66).
func TestNoLookupToFlowViews(t *testing.T) {
	s, project := specSnapshot()
	s.Objects = append(s.Objects, FlowViews(s.Tenant)...)
	for _, target := range []string{FlowDefinitionViewObject, FlowVersionViewObject} {
		for _, kind := range []string{"Lookup", "MasterDetail"} {
			in := FieldInput{Name: "A__c", Label: "A", Type: kind, ReferenceTo: target}
			if _, _, err := BuildField(in, project, s, false); err == nil {
				t.Errorf("%s to %s accepted", kind, target)
			}
		}
	}
}
