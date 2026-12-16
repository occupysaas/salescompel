package metadata

import "testing"

// TestFlowViewsExcluded: the flow views are no record objects. They have no
// bin, no view dates and no schema an admin may change, and no key prefix
// finds them (Plan 66, Task 5b).
func TestFlowViewsExcluded(t *testing.T) {
	views := FlowViews("t")
	for _, o := range views {
		if Recyclable(o) {
			t.Errorf("%s is recyclable", o.Name)
		}
		// HasViewDates is false through Searchable already; IsFlowView only
		// keeps it false should a view ever become searchable.
		if HasViewDates(o) {
			t.Errorf("%s has view dates", o.Name)
		}
		searchable := o
		searchable.Searchable = true
		if HasViewDates(searchable) {
			t.Errorf("%s has view dates once searchable", o.Name)
		}
		if !schemaFixed(o.Name) {
			t.Errorf("%s schema is not fixed", o.Name)
		}
	}
	// Flow definition and version IDs start with 300 and 301; neither prefix
	// is a record object of the views.
	s := Snapshot{Tenant: "t", Objects: views}
	for _, prefix := range []string{"300", "301", ""} {
		if o, ok := s.ObjectByPrefix(prefix); ok {
			t.Errorf("prefix %q finds %s", prefix, o.Name)
		}
	}
}
