package records

import (
	"context"
	"encoding/json"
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
				case StageBeforeSaveFlows, StageAssignmentRules, StageAutoResponseRules, StageWorkflowRules, StageEscalationRules, StageProcesses, StageAfterSaveFlows, StageEntitlementRules:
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

// resaveFromAfterSaveSlot makes the first save of a Rd__c row, from an
// after-save slot, save the same row again with data.
func resaveFromAfterSaveSlot(t *testing.T, data map[string]any) {
	t.Helper()
	t.Cleanup(resetSlotsForTest)
	RegisterSlot(StageAfterSaveFlows, "Rd__c", func(ctx context.Context, a *Automation, row SlotRow) error {
		if a.EnteredAfterSave(row.ID()) != 1 {
			return nil
		}
		_, err := a.Save(ctx, ModeSystem, "Rd__c", row.ID()[:15], data)
		return err
	})
}

// The first save changes no summarized field; the second does, and the
// master total follows it.
func TestRecursiveResaveRecalculatesRollup(t *testing.T) {
	r := rollupWriteFixture(t)
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	d := r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("10"), "Stage__c": "Open"})
	r.expectValues(m, map[string]string{"Sum__c": "10"})
	resaveFromAfterSaveSlot(t, map[string]any{"Amount__c": json.Number("25")})
	r.update("Rd__c", d, map[string]any{"Stage__c": "Lost"})
	r.expectValues(m, map[string]string{"Sum__c": "25", "Count__c": "1"})
}

// The second save moves the row to another master; both are recalculated.
func TestRecursiveResaveMovesRowBetweenMasters(t *testing.T) {
	r := rollupWriteFixture(t)
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	other := r.create("Rm__c", map[string]any{"Name": "other"})
	d := r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("10"), "Stage__c": "Open"})
	resaveFromAfterSaveSlot(t, map[string]any{"Master__c": other})
	r.update("Rd__c", d, map[string]any{"Stage__c": "Lost"})
	r.expectValues(m, map[string]string{"Sum__c": "0", "Count__c": "0"})
	r.expectValues(other, map[string]string{"Sum__c": "10", "Count__c": "1"})
}
