package records

import (
	"testing"

	"salescompel/internal/metadata"
)

// TestNoGrantsOnFlowViews: an object or field permission on a flow view is a
// bad restricted-picklist value, as for a setup object (Plan 66).
func TestNoGrantsOnFlowViews(t *testing.T) {
	snap := setupSnapshot()
	snap.Objects = append(snap.Objects, metadata.FlowViews("t")...)
	w := setupWriter{p: Principal{Catalog: snap}}
	for _, name := range []string{metadata.FlowDefinitionViewObject, metadata.FlowVersionViewObject} {
		_, err := w.grantObject(name, "SobjectType")
		if api := apiError(t, err); api.Code != "INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST" {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := w.grantObject("Account", "SobjectType"); err != nil {
		t.Fatal(err)
	}
}
