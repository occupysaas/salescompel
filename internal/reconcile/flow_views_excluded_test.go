package reconcile

import (
	"testing"

	"salescompel/internal/metadata"
)

// TestFlowViewsNotMissingFromExport: an export never holds the flow views, so
// the export check never queries them for missing objects. An unfiltered
// FlowVersionView query is refused, which would fail the whole check.
func TestFlowViewsNotMissingFromExport(t *testing.T) {
	for _, o := range metadata.FlowViews("t") {
		if !o.Queryable {
			t.Fatalf("%s is not queryable: the test proves nothing", o.Name)
		}
		if !neverExported(o) {
			t.Errorf("%s would be checked as a missing object", o.Name)
		}
	}
	if neverExported(metadata.Object{Name: "Account", Queryable: true}) {
		t.Error("Account is skipped")
	}
}
