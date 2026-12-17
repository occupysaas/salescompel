package load

import "testing"

// TestPlanSkipsFlowViews: the flow views are read-only views, not data, so a
// plan never loads them, also when the input holds files for them.
func TestPlanSkipsFlowViews(t *testing.T) {
	p, err := BuildPlan(snap(obj("Account"), obj("FlowDefinitionView"), obj("FlowVersionView")), []string{"Account", "FlowDefinitionView", "FlowVersionView"})
	if err != nil {
		t.Fatal(err)
	}
	if got := names(p); len(got) != 1 || got[0] != "Account" {
		t.Fatalf("plan %v", got)
	}
	if len(p.Files) != 0 || len(p.NaturalKey) != 0 {
		t.Fatalf("files %v natural key %v", p.Files, p.NaturalKey)
	}
}
