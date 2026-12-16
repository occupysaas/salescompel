package records

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// A master-save slot that writes a detail under a second master queues that
// master while the chunk drains. The second master is saved in the same
// chunk, and its failure is attributed to the rows of the first master.
func TestMasterQueuedDuringDrainIsSaved(t *testing.T) {
	r, m := masterFixture(t)
	second := r.create("Rm__c", map[string]any{"Name": "second"})
	third := r.create("Rm__c", map[string]any{"Name": "third"})
	r.installRule("Rm__c", "Limit", "Total__c > 100", true, false)
	t.Cleanup(resetSlotsForTest)
	RegisterSlot(StageAfterSaveFlows, "Rm__c", func(ctx context.Context, a *Automation, row SlotRow) error {
		if row.ID() != m {
			return nil
		}
		_, err := a.Save(ctx, ModeUser, "Rd__c", "", detailAmount(second, "150"))
		return err
	})
	err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		MarkRow(ctx, 0)
		if _, err := tx.Create(ctx, "Rd__c", detailAmount(m, "1")); err != nil {
			return err
		}
		MarkRow(ctx, 1)
		_, err := tx.Create(ctx, "Rd__c", detailAmount(third, "1"))
		return err
	})
	expectMasterRule(t, err, second, 0)
	if n := r.count("SELECT count(*) FROM " + r.object("Rd__c").TableSQL() + " WHERE tenant_id=$1"); n != 0 {
		t.Fatalf("stored %d detail rows", n)
	}
	r.expectValues(second, map[string]string{"Total__c": "0"})
}

// A master whose roll-up changes again after its save in this chunk is
// saved again.
func TestMasterSavedAgainWhenRollupChangesAfterSave(t *testing.T) {
	r, m := masterFixture(t)
	t.Cleanup(resetSlotsForTest)
	var calls []string
	RegisterSlot(StageAfterSaveFlows, "Rm__c", func(ctx context.Context, a *Automation, row SlotRow) error {
		calls = append(calls, row.ID())
		if len(calls) > 1 {
			return nil
		}
		_, err := a.Save(ctx, ModeUser, "Rd__c", "", detailAmount(m, "5"))
		return err
	})
	if err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		_, err := tx.Create(ctx, "Rd__c", detailAmount(m, "1"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(calls, []string{m, m}) {
		t.Fatal(calls)
	}
	r.expectValues(m, map[string]string{"Total__c": "6"})
}

// A master save that always changes its own roll-up again cannot drain; the
// depth bound ends the loop and the unit is refused.
func TestMasterDrainLoopIsBounded(t *testing.T) {
	r, m := masterFixture(t)
	t.Cleanup(resetSlotsForTest)
	RegisterSlot(StageAfterSaveFlows, "Rm__c", func(ctx context.Context, a *Automation, row SlotRow) error {
		_, err := a.Save(ctx, ModeUser, "Rd__c", "", detailAmount(m, "1"))
		return err
	})
	err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		_, err := tx.Create(ctx, "Rd__c", detailAmount(m, "1"))
		return err
	})
	if !errors.Is(err, errUndrainedUnit) {
		t.Fatal(err)
	}
}

// The master save writes nothing, so a before-save slot cannot change the
// master's row.
func TestMasterSaveRowIsReadOnly(t *testing.T) {
	r, m := masterFixture(t)
	t.Cleanup(resetSlotsForTest)
	for _, stage := range []Stage{StageBeforeSaveFlows, StageBeforeTriggers} {
		RegisterSlot(stage, "Rm__c", func(_ context.Context, _ *Automation, row SlotRow) error {
			return row.Set("Name", "changed")
		})
	}
	err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		_, err := tx.Create(ctx, "Rd__c", detailAmount(m, "1"))
		return err
	})
	if !errors.Is(err, errMasterRowReadOnly) {
		t.Fatal(err)
	}
}

// System writes (insertRecord and updateRecord with the system masks)
// calculate roll-ups as they did before the save stages.
func TestSystemWriteCalculatesRollup(t *testing.T) {
	r, m := masterFixture(t)
	var d string
	if err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		var err error
		d, err = insertRecord(ctx, tx.db, r.p, maskSystemInsert, "Rd__c", detailAmount(m, "7"), "", nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	r.expectValues(m, map[string]string{"Total__c": "7"})
	if err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		return updateRecord(ctx, tx.db, r.p, maskSystemUpdate, "Rd__c", d, detailAmount(m, "9"), nil)
	}); err != nil {
		t.Fatal(err)
	}
	r.expectValues(m, map[string]string{"Total__c": "9"})
}

func TestObserveStagesCleanupRestoresSlots(t *testing.T) {
	t.Cleanup(resetSlotsForTest)
	noop := func(context.Context, *Automation, SlotRow) error { return nil }
	RegisterSlot(StageAfterSaveFlows, "Account", noop)
	cleanup := ObserveStagesForTest(func(Stage, string) {})
	RegisterSlot(StageAfterSaveFlows, "Contact", noop)
	RegisterSlot(StageAfterSaveFlows, "Account", noop)
	cleanup()
	slots.RLock()
	defer slots.RUnlock()
	if len(slots.byKey[slotKey{StageAfterSaveFlows, "Account"}]) != 1 || len(slots.byKey[slotKey{StageAfterSaveFlows, "Contact"}]) != 0 {
		t.Fatal(slots.byKey)
	}
	if observer() != nil {
		t.Fatal("observer not restored")
	}
}
