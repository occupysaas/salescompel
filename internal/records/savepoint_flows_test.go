package records

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestSavepointRollbackRestoresFlowStages(t *testing.T) {
	b := ruleFixture(t)
	id := b.create("Account", map[string]any{"Name": "seed"})
	ctx := BeginCompositeUnit(b.ctx)
	t.Cleanup(resetSlotsForTest)
	calls := map[Stage]int{}
	for _, stage := range []Stage{StageBeforeSaveFlows, StageAfterSaveFlows} {
		RegisterSlot(stage, "Account", func(context.Context, *Automation, SlotRow) error {
			calls[stage]++
			return nil
		})
	}
	err := b.attempt(func(db database) error {
		tx := &unitTx{Tx: db.(pgx.Tx), u: unit(ctx)}
		sp, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		if err := update(ctx, sp, b.p, "Account", id, map[string]any{"Name": "discarded"}); err != nil {
			return err
		}
		if err := sp.Rollback(ctx); err != nil {
			return err
		}
		clear(calls)
		return update(ctx, tx, b.p, "Account", id, map[string]any{"Name": "kept"})
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, stage := range []Stage{StageBeforeSaveFlows, StageAfterSaveFlows} {
		if calls[stage] != 1 {
			t.Errorf("%s ran %d times after rollback, want 1", stage, calls[stage])
		}
	}
}
