package records

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestSaveStageOrder(t *testing.T) {
	for _, tc := range []struct {
		stages []Stage
		want   string
	}{
		{SaveStages, "access prepare before-save-flows before-triggers system-before validate duplicate-rules save system-after after-triggers assignment-rules auto-response-rules workflow-rules escalation-rules processes after-save-flows entitlement-rules rollups sharing post-commit"},
		{DeleteStages, "access before-delete-flows before-triggers system-before save system-after after-triggers after-delete-flows rollups sharing post-commit"},
		{UndeleteStages, "access save system-after after-triggers after-undelete-flows rollups sharing"},
	} {
		var got []string
		for _, st := range tc.stages {
			got = append(got, string(st))
		}
		if strings.Join(got, " ") != tc.want {
			t.Fatalf("got %v, want %s", got, tc.want)
		}
	}
}

func TestRunnerHonorsMask(t *testing.T) {
	b := ruleFixture(t)
	var got []Stage
	old := stageObserved
	t.Cleanup(func() { stageObserved = old })
	stageObserved = func(_ context.Context, st Stage, _ *saveState) { got = append(got, st) }
	id := b.create("Account", map[string]any{"Name": "First"})
	if !slices.Equal(got, SaveStages) {
		t.Fatalf("create observed %v", got)
	}
	b.installRule("Account", "RejectUpdates", "NOT(ISNEW())", true, false)
	got = nil
	b.do(func(db database) {
		s := newSaveState(db, b.p, "update", "Account", id, map[string]any{"Name": "Second"}, maskWorkflowResave)
		if !s.rules {
			t.Fatal("newSaveState disabled rules based on the stage mask")
		}
		s.rules = false
		if err := runStages(b.ctx, s, SaveStages); err != nil {
			t.Fatal(err)
		}
	})
	want := []Stage{StageBeforeTriggers, StageSystemBefore, StageValidate, StageSave, StageSystemAfter, StageAfterTriggers}
	if !slices.Equal(got, want) {
		t.Fatalf("resave observed %v, want %v", got, want)
	}
}

func TestHookOrderUnchanged(t *testing.T) {
	b := ruleFixture(t)
	b.installRule("Account", "Reject", `Name = "Refuse"`, true, false)
	old := hooks["Account"]
	t.Cleanup(func() { hooks["Account"] = old })
	var events []string
	h := old
	h.Before = func(_ context.Context, _ database, _ Principal, _, _ string, data, extra map[string]any) error {
		events = append(events, "Before")
		data["Name"] = "Refuse"
		return nil
	}
	h.After = func(_ context.Context, _ database, _ Principal, _, _ string, before, current map[string]any) error {
		events = append(events, "After "+current["Name"].(string))
		return nil
	}
	hooks["Account"] = h
	ruleFailure(t, b.attempt(func(db database) error {
		_, err := create(b.ctx, db, b.p, "Account", map[string]any{"Name": "Original"})
		return err
	}))
	events = append(events, "rule refused")
	b.installRule("Account", "Reject", `Name = "Refuse"`, false, false)
	b.create("Account", map[string]any{"Name": "Original"})
	if want := []string{"Before", "rule refused", "Before", "After Refuse"}; !slices.Equal(events, want) {
		t.Fatalf("got %v, want %v", events, want)
	}
}
