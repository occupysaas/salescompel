package reconcile

import (
	"testing"

	"salescompel/internal/metadata"
)

// TestReconcileSkipsEmailTemplate: an export never holds EmailTemplate rows
// (they move as metadata, Plan 79), so their absence is no difference.
func TestReconcileSkipsEmailTemplate(t *testing.T) {
	var found bool
	for _, o := range metadata.SetupObjects() {
		if o.Name != "EmailTemplate" {
			continue
		}
		found = true
		if !o.Queryable {
			t.Fatal("EmailTemplate is not queryable: the test proves nothing")
		}
		if !neverExported(o) {
			t.Fatal("EmailTemplate counted as missing from an export")
		}
	}
	if !found {
		t.Fatal("no EmailTemplate setup object")
	}
}
