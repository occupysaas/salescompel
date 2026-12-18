package records

import (
	"context"
	"testing"
)

func TestRecursiveSaveSkipsLaterStages(t *testing.T) {
	for _, op := range []string{"create", "update"} {
		t.Run(op, func(t *testing.T) {
			b := ruleFixture(t)
			var id string
			if op == "update" {
				id = b.create("Account", map[string]any{"Name": "seed"})
			}
			t.Cleanup(resetSlotsForTest)
			calls := map[Stage]int{}
			t.Cleanup(ObserveStagesForTest(func(st Stage, object string) {
				if object == "Account" {
					calls[st]++
				}
			}))
			slotCalls := map[Stage]int{}
			for _, st := range []Stage{StageBeforeSaveFlows, StageWorkflowRules, StageAfterSaveFlows} {
				RegisterSlot(st, "Account", func(ctx context.Context, a *Automation, row SlotRow) error {
					slotCalls[st]++
					if st == StageAfterSaveFlows && a.EnteredAfterSave(row.ID()) == 1 {
						_, err := a.Save(ctx, ModeUser, "Account", row.ID()[:15], map[string]any{"Name": "inner"})
						return err
					}
					return nil
				})
			}
			if op == "create" {
				id = b.create("Account", map[string]any{"Name": "outer"})
			} else {
				b.update("Account", id, map[string]any{"Name": "outer"})
			}
			if got := b.stored("Account", "Name", id); got != "inner" {
				t.Fatalf("stored Name = %q, want inner", got)
			}
			for _, st := range []Stage{StageBeforeSaveFlows, StageWorkflowRules, StageAfterSaveFlows} {
				if slotCalls[st] != 1 {
					t.Errorf("%s slot ran %d times, want 1", st, slotCalls[st])
				}
			}
			for _, st := range SaveStages {
				want := 2
				switch st {
				case StageBeforeSaveFlows, StageAssignmentRules, StageAutoResponseRules, StageWorkflowRules, StageEscalationRules, StageProcesses, StageAfterSaveFlows, StageEntitlementRules, StageRollups:
					want = 1
				}
				if calls[st] != want {
					t.Errorf("%s ran %d times, want %d", st, calls[st], want)
				}
			}
		})
	}
}

func TestEntriesResetPerBulkChunk(t *testing.T) {
	u := unit(BeginBulkUnit(context.Background()))
	u.entered("A")
	u.resetChunk()
	if got := u.entered("A"); got != 1 {
		t.Fatalf("next chunk entry = %d, want 1", got)
	}
}

func TestEntriesKeptAcrossSharedSubrequests(t *testing.T) {
	u := unit(BeginCompositeUnit(context.Background()))
	u.entered("A")
	u.resetChunk()
	if got := u.entered("A"); got != 2 {
		t.Fatalf("next subrequest entry = %d, want 2", got)
	}
}
