package load

import "testing"

// TestLoadPlanSkipsAssignmentRule: assignment rules move as metadata (Plan
// 76), so an AssignmentRule.csv in the input is never a Records step.
func TestLoadPlanSkipsAssignmentRule(t *testing.T) {
	p, err := BuildPlan(snap(obj("Account"), obj("AssignmentRule")), []string{"Account", "AssignmentRule"})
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
