package records

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/workflow"
)

func TestProcessSaveKeepsStage(t *testing.T) {
	b := ruleFixture(t)
	id := b.create("Account", map[string]any{"Name": "seed"})
	t.Cleanup(resetSlotsForTest)
	stages := []Stage{StageBeforeSaveFlows, StageAssignmentRules, StageAutoResponseRules, StageWorkflowRules, StageEscalationRules, StageProcesses, StageAfterSaveFlows, StageEntitlementRules}
	var seen []Stage
	repeat := false
	for _, stage := range stages {
		RegisterSlot(stage, "Account", func(_ context.Context, _ *Automation, row SlotRow) error {
			seen = append(seen, stage)
			if row.Repeat() != repeat {
				t.Errorf("%s: Repeat() = %v, want %v", stage, row.Repeat(), repeat)
			}
			return nil
		})
	}
	b.do(func(db database) {
		ctx := BeginUnit(b.ctx)
		for _, tc := range []struct {
			name   string
			ctx    context.Context
			repeat bool
			want   []Stage
		}{
			{"marked first", WithProcessSaves(ctx), false, stages},
			{"marked later", WithProcessSaves(ctx), true, []Stage{StageProcesses}},
			{"unmarked later", ctx, false, nil},
		} {
			seen, repeat = nil, tc.repeat
			if err := update(tc.ctx, db, b.p, "Account", id[:15], map[string]any{"Name": tc.name}); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(seen, tc.want) {
				t.Errorf("%s: stages = %v, want %v", tc.name, seen, tc.want)
			}
		}
	})
}

func TestProcessMarkerEndsAtSave(t *testing.T) {
	b := ruleFixture(t)
	t.Cleanup(resetSlotsForTest)
	var account string
	calls := 0
	RegisterSlot(StageProcesses, "Account", func(ctx context.Context, a *Automation, row SlotRow) error {
		calls++
		if calls > 1 {
			t.Fatal("the contact's after-save flow triggered the account process again")
		}
		account = row.ID()
		_, err := a.Save(WithProcessSaves(ctx), ModeSystem, "Contact", "", map[string]any{"LastName": "nested"})
		return err
	})
	RegisterSlot(StageAfterSaveFlows, "Contact", func(ctx context.Context, a *Automation, _ SlotRow) error {
		_, err := a.Save(ctx, ModeSystem, "Account", account, map[string]any{"Name": "from flow"})
		return err
	})
	id := b.create("Account", map[string]any{"Name": "seed"})
	if got := b.stored("Account", "Name", id); got != "from flow" || calls != 1 {
		t.Fatalf("stored name = %q, account process calls = %d", got, calls)
	}
}

func startTestProcess(t *testing.T, a *Automation, definition, record string) *ProcessRun {
	t.Helper()
	r, ok := a.StartProcessRun(definition, record)
	if !ok {
		t.Fatalf("could not start process %s on record %s", definition, record)
	}
	return r
}

func TestProcessRunLimit(t *testing.T) {
	for _, shared := range []bool{false, true} {
		ctx := BeginBulkUnit(t.Context())
		if shared {
			ctx = BeginCompositeUnit(t.Context())
		}
		a := &Automation{unit: unit(ctx)}
		for range 8 {
			startTestProcess(t, a, "process", "A")
		}
		for range 6 {
			r := startTestProcess(t, a, "process", "A")
			r.Count()
			r.Count()
		}
		if _, ok := a.StartProcessRun("process", "A"); ok {
			t.Fatal("admitted a seventh counted run")
		}
		startTestProcess(t, a, "other", "A").Count()
		startTestProcess(t, a, "process", "B").Count()
		a.unit.resetChunk()
		if _, ok := a.StartProcessRun("process", "A"); ok == shared {
			t.Errorf("after chunk reset with shared limits %v, admitted = %v", shared, ok)
		}
	}
}

func TestProcessRunDecides(t *testing.T) {
	a := &Automation{unit: unit(BeginUnit(t.Context()))}
	outer := startTestProcess(t, a, "process", "A")
	inner := startTestProcess(t, a, "process", "A")
	if !outer.Decide("both") || !inner.Decide("both") || !inner.Decide("both") {
		t.Fatal("the newest decision for the wait should win, including this run's own decision")
	}
	if !startTestProcess(t, a, "other", "A").Decide("independent") ||
		!startTestProcess(t, a, "process", "B").Decide("independent") {
		t.Fatal("another process or record could not decide its own wait")
	}
	if outer.Decide("both") || !outer.Decide("independent") {
		t.Fatal("a newer decision should supersede only the same process, record and wait")
	}
}

func TestProcessLedgerRollsBack(t *testing.T) {
	// Leave one run available and a newer decision than the outer run's.
	// A rejected attempt spends that run and decides another wait.
	prepare := func(t *testing.T, ctx context.Context, record string) (attempt, restored func()) {
		t.Helper()
		a := &Automation{unit: unit(ctx)}
		outer := startTestProcess(t, a, "process", record)
		for range 5 {
			r := startTestProcess(t, a, "process", record)
			r.Count()
			r.Decide("keep")
		}
		return func() {
				t.Helper()
				r := startTestProcess(t, a, "process", record)
				r.Count()
				if !r.Decide("discard") || outer.Decide("discard") {
					t.Fatal("nested wait decision was not recorded")
				}
			}, func() {
				t.Helper()
				if outer.Decide("keep") || !outer.Decide("discard") {
					t.Fatal("rollback lost a prior decision or retained a rejected one")
				}
				startTestProcess(t, a, "process", record).Count()
				if _, ok := a.StartProcessRun("process", record); ok {
					t.Fatal("rollback lost an earlier counted run")
				}
			}
	}

	t.Run("savepoint", func(t *testing.T) {
		ctx := BeginUnit(t.Context())
		tx := &unitTx{Tx: new(retryTestTx), u: unit(ctx)}
		attempt, restored := prepare(t, ctx, "A")
		sp, err := tx.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		attempt()
		if err := sp.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		restored()
	})

	t.Run("chunk retry", func(t *testing.T) {
		ctx := BeginUnit(t.Context())
		attempt, restored := prepare(t, ctx, "A")
		refused := errors.New("row refused")
		failed, err := RetryChunk(ctx, new(retryTestTx), 3, func(_ context.Context, _ pgx.Tx, skip map[int]error) error {
			if len(skip) < 2 {
				attempt()
				return &ChunkError{Failures: []MasterFailure{{Rows: []int{len(skip)}, Err: refused}}}
			}
			restored()
			return nil
		})
		if err != nil || len(failed) != 2 || failed[0] != refused || failed[1] != refused {
			t.Fatal(failed, err)
		}
		if _, ok := (&Automation{unit: unit(ctx)}).StartProcessRun("process", "A"); ok {
			t.Fatal("the successful replay's run was lost")
		}
	})

	t.Run("failed master", func(t *testing.T) {
		r, id := masterFixture(t)
		installUpdates(r.binDB, "Rm__c", []workflow.FieldUpdate{{Name: "null", Field: "Name", Operation: "Null"}}, updating("Null", "Total__c > 10", "null"))
		ctx := BeginUnit(r.ctx)
		attempt, restored := prepare(t, ctx, id)
		t.Cleanup(resetSlotsForTest)
		called := false
		RegisterSlot(StageBeforeTriggers, "Rm__c", func(_ context.Context, _ *Automation, _ SlotRow) error {
			called = true
			attempt()
			return nil
		})
		err := r.attempt(func(db database) error {
			tx := &Tx{db: db.(pgx.Tx), principal: r.p, catalog: *r.p.Catalog}
			if _, err := tx.Create(ctx, "Rd__c", detailAmount(id, "11")); err != nil {
				return err
			}
			return tx.EndChunk(ctx)
		})
		var chunk *ChunkError
		if !called || !errors.As(err, &chunk) || len(chunk.Failures) != 1 || chunk.Failures[0].ID != id {
			t.Fatalf("master slot ran = %v, failure = %v", called, err)
		}
		restored()
	})
}
