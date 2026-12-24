package cutover

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func sample() Report {
	r := New("acme-rehearsal", "1.2.3", []string{"--sf-org", "my org's"}, false)
	r.Steps = []Step{
		{Name: StepExtract, State: Done, Seconds: 3725}, {Name: StepDryRun, State: Done, Seconds: 5},
		{Name: StepLoad, State: Done, Seconds: 700, Objects: []ObjectTime{{"records", "Account", 5}}},
		{Name: StepDeltaExtract, State: Done, Seconds: 60}, {Name: StepDeltaLoad, State: Done, Seconds: 120}, {Name: StepReconcile, State: Done, Seconds: 30},
	}
	r.Window = Project(r.Steps, time.Hour)
	r.Blockers = map[string]int{"object-absent": 2}
	return r
}

func TestReportMarkdown(t *testing.T) {
	var b bytes.Buffer
	if err := sample().WriteMarkdown(&b); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"| `object-absent` | 2 |", "3m30s", "measured on this run", "covers only 1h0m0s", "| records | Account | 5s |", "1h2m5s",
		"## Freeze", "## Final delta", "## Users", "## Clients", "## Rollback point",
		`salescompel extract --sf-org 'my org'\''s' --out ./full`, "salescompel import reconcile --tenant YOUR_TENANT",
		"salescompel cutover cleanup --tenant acme-rehearsal --confirm acme-rehearsal",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %q in:\n%s", want, b.String())
		}
	}
	if strings.Contains(b.String(), "--accept-blockers") {
		t.Error("the commands accept blockers although the rehearsal had none to accept")
	}
}

func TestReportIncompleteWindow(t *testing.T) {
	r := sample()
	r.Steps[5] = Step{Name: StepReconcile, State: NotRun}
	r.Window = Project(r.Steps, 72*time.Hour)
	var b bytes.Buffer
	if err := r.WriteMarkdown(&b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "**At least 3m0s**") || !strings.Contains(b.String(), "incomplete: `reconcile` did not run to the end") || strings.Contains(b.String(), "covers only") {
		t.Fatal(b.String())
	}
}

func TestReportJSON(t *testing.T) {
	var b bytes.Buffer
	if err := sample().WriteJSON(&b); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Format, Tenant string
		Version        int
		FreezeWindow   struct{ Seconds float64 }
	}
	if err := json.Unmarshal(b.Bytes(), &got); err != nil || got.Format != "salescompel-cutover-rehearsal" || got.Version != 1 || got.Tenant != "acme-rehearsal" || got.FreezeWindow.Seconds != 210 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestRehearsalExitCode(t *testing.T) {
	for _, c := range []struct {
		name string
		edit func(*Report)
		want int
	}{
		{"clean", func(*Report) {}, 0},
		{"losses", func(r *Report) { r.Steps[2].State = DoneWithLosses }, 4},
		{"differences", func(r *Report) { r.Unexplained = 1 }, 4},
		{"blocked", func(r *Report) { r.Steps[1].State = Blocked }, 2},
		{"invalid", func(r *Report) { r.Steps[1].State, r.Steps[1].Exit = Failed, 3 }, 3},
		{"failed", func(r *Report) { r.Steps[3].State, r.Steps[3].Exit = Failed, 1 }, 1},
		{"failed after losses", func(r *Report) { r.Steps[2].State, r.Steps[3].State = DoneWithLosses, Failed }, 1},
	} {
		r := sample()
		c.edit(&r)
		if got := r.ExitCode(); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}
