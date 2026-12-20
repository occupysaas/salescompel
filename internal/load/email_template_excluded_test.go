package load

import "testing"

// TestLoadPlanSkipsEmailTemplate: templates move as metadata (Plan 79), so a
// plan never loads EmailTemplate rows, also when the input holds a file for
// them.
func TestLoadPlanSkipsEmailTemplate(t *testing.T) {
	p, err := BuildPlan(snap(obj("Account"), obj("EmailTemplate")), []string{"Account", "EmailTemplate"})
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
