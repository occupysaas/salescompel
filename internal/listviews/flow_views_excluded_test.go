package listviews

import (
	"context"
	"testing"

	"salescompel/internal/metadata"
)

// TestFlowViewsNoBuiltinListViews: the flow views are not searchable, so they
// get no built-in list views. The DB is nil: any read or write would panic.
func TestFlowViewsNoBuiltinListViews(t *testing.T) {
	for _, o := range metadata.FlowViews("t") {
		if e := EnsureBuiltins(context.Background(), nil, "t", o); e != nil {
			t.Fatal(o.Name, e)
		}
	}
}
