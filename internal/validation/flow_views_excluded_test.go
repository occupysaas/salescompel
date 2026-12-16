package validation

import (
	"testing"

	"salescompel/internal/metadata"
)

// TestFlowViewRuleDeferred: a validation rule on a flow view gets the setup
// object problem, so it is stored but never enforced: nothing writes the
// views.
func TestFlowViewRuleDeferred(t *testing.T) {
	s := snapshot()
	s.Objects = append(s.Objects, metadata.FlowViews("t")...)
	for _, name := range []string{metadata.FlowDefinitionViewObject, metadata.FlowVersionViewObject} {
		c, p := Check(s, Rule{Object: name, Name: "NoLabel", Formula: "ISBLANK(Label)", Message: "Label", Active: true})
		if c == nil || len(p) != 1 || p[0].Code != CodeSetupObject || !DeferredFeature(p[0].Code) ||
			p[0].Message != "Validation rules on flow views never run: nothing writes these objects." {
			t.Fatal(name, c, p)
		}
	}
}
