package reconcile

import (
	"testing"

	"salescompel/internal/metadata"
)

// TestReconcileSkipsAssignmentRule: an export never holds AssignmentRule
// (rules move as metadata, Plan 76), so the export check never reports it as
// a missing object, in any spelling.
func TestReconcileSkipsAssignmentRule(t *testing.T) {
	found := false
	for _, o := range metadata.SetupObjects() {
		if o.Name != metadata.AssignmentRuleObject {
			continue
		}
		found = true
		if !o.Queryable {
			t.Fatalf("%s is not queryable: the test proves nothing", o.Name)
		}
		if !neverExported(o) {
			t.Errorf("%s would be checked as a missing object", o.Name)
		}
	}
	if !found {
		t.Fatal("no AssignmentRule setup object")
	}
	if !neverExported(metadata.Object{Name: "assignmentrule", Queryable: true}) {
		t.Error("lower-case assignmentrule is checked")
	}
	if neverExported(metadata.Object{Name: "Lead", Queryable: true}) {
		t.Error("Lead is skipped")
	}
}
