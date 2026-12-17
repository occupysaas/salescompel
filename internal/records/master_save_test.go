package records

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

func masterFixture(t *testing.T) (*rollupDB, string) {
	r := newRollupDB(t)
	r.movable("Rm__c", "Rd__c")
	r.rollups(rollupInput("Rm__c", "Total__c", "Rd__c", "sum", "Amount__c"))
	return r, r.create("Rm__c", map[string]any{"Name": "master"})
}

func (r *rollupDB) masterUnit(fn func(context.Context, *Tx) error) error {
	ctx := BeginUnit(r.ctx)
	return r.attempt(func(db database) error {
		tx := &Tx{db: db.(pgx.Tx), principal: r.p, catalog: *r.p.Catalog}
		if err := fn(ctx, tx); err != nil {
			return err
		}
		return tx.EndUnit(ctx)
	})
}

func detailAmount(master, amount string) map[string]any {
	return map[string]any{"Name": "detail", "Master__c": master, "Amount__c": json.Number(amount)}
}

func expectMasterRule(t *testing.T, err error, id string, rows ...int) {
	t.Helper()
	var chunk *ChunkError
	if !errors.As(err, &chunk) || len(chunk.Failures) != 1 {
		t.Fatalf("expected one master failure, got %v", err)
	}
	f := chunk.Failures[0]
	if f.ID != id || f.Object != "Rm__c" || !slices.Equal(f.Rows, rows) || ruleFailure(t, f.Err).Message != "refused" {
		t.Fatal(f)
	}
}

func TestMasterRuleFailsDetailCreate(t *testing.T) {
	r, m := masterFixture(t)
	r.installRule("Rm__c", "Limit", "Total__c > 100", true, false)
	err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		_, err := tx.Create(ctx, "Rd__c", detailAmount(m, "150"))
		return err
	})
	expectMasterRule(t, err, m, 0)
	if n := r.count("SELECT count(*) FROM " + r.object("Rd__c").TableSQL() + " WHERE tenant_id=$1"); n != 0 {
		t.Fatalf("stored %d detail rows", n)
	}
	r.expectValues(m, map[string]string{"Total__c": "0"})
}

func TestMasterRuleOnUpdateDeleteUndeleteReparent(t *testing.T) {
	for _, op := range []string{"update", "delete", "undelete", "reparent"} {
		t.Run(op, func(t *testing.T) {
			r, m := masterFixture(t)
			other := r.create("Rm__c", map[string]any{"Name": "other"})
			amount := "60"
			if op == "delete" {
				amount = "-60"
			}
			r.detailRow("Rd__c", m, detailAmount(m, "101"))
			parent := m
			if op == "reparent" {
				parent = other
			}
			d := r.detailRow("Rd__c", parent, detailAmount(parent, amount))
			if op == "undelete" {
				r.mustRemove("Rd__c", d)
			}
			r.installRule("Rm__c", "Limit", "Total__c > 100", true, false)
			err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
				switch op {
				case "delete":
					return tx.Delete(ctx, "Rd__c", d)
				case "undelete":
					res, err := tx.Undelete(ctx, []string{d})
					if err == nil {
						succeeded(r.binDB, res[0], d)
					}
					return err
				case "reparent":
					return tx.Update(ctx, "Rd__c", d, map[string]any{"Master__c": m})
				default:
					return tx.Update(ctx, "Rd__c", d, map[string]any{"Amount__c": json.Number("75")})
				}
			})
			expectMasterRule(t, err, m, 0)
		})
	}
}

func TestMasterPriorValue(t *testing.T) {
	r, m := masterFixture(t)
	r.installRule("Rm__c", "Prior", "PRIORVALUE(Total__c) = 0 && Total__c > 0", true, false)
	err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		for i := range 2 {
			MarkRow(ctx, i)
			if _, err := tx.Create(ctx, "Rd__c", detailAmount(m, "1")); err != nil {
				return err
			}
		}
		return nil
	})
	expectMasterRule(t, err, m, 0, 1)
}

func TestMasterSeesFinalValue(t *testing.T) {
	r, m := masterFixture(t)
	a := r.detailRow("Rd__c", m, detailAmount(m, "60"))
	b := r.detailRow("Rd__c", m, detailAmount(m, "40"))
	r.installRule("Rm__c", "Limit", "Total__c > 100", true, false)
	calls := recordMasterSlots(t)
	if err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		if err := tx.Update(ctx, "Rd__c", b, map[string]any{"Amount__c": json.Number("90")}); err != nil {
			return err
		}
		return tx.Update(ctx, "Rd__c", a, map[string]any{"Amount__c": json.Number("10")})
	}); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 0 {
		t.Fatal(*calls)
	}
}

func recordMasterSlots(t *testing.T) *[]string {
	var calls []string
	RegisterSlot(StageAfterSaveFlows, "Rm__c", func(_ context.Context, _ *Automation, r SlotRow) error { calls = append(calls, r.ID()); return nil })
	t.Cleanup(resetSlotsForTest)
	return &calls
}

func TestMasterSavedOncePerChunk(t *testing.T) {
	r, m := masterFixture(t)
	calls := recordMasterSlots(t)
	if err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		for range 3 {
			if _, err := tx.Create(ctx, "Rd__c", detailAmount(m, "1")); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*calls, []string{m}) {
		t.Fatal(*calls)
	}
}

func TestMasterQueueReparentSavesBoth(t *testing.T) {
	r, m := masterFixture(t)
	other := r.create("Rm__c", map[string]any{"Name": "other"})
	d := r.detailRow("Rd__c", m, detailAmount(m, "10"))
	calls := recordMasterSlots(t)
	if err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		return tx.Update(ctx, "Rd__c", d, map[string]any{"Master__c": other})
	}); err != nil {
		t.Fatal(err)
	}
	want := []string{other, m}
	slices.Sort(want)
	if !slices.Equal(*calls, want) {
		t.Fatal(*calls)
	}
}

func TestUnchangedRollupRunsNoMasterSave(t *testing.T) {
	r, m := masterFixture(t)
	d := r.detailRow("Rd__c", m, detailAmount(m, "10"))
	calls := recordMasterSlots(t)
	if err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		return tx.Update(ctx, "Rd__c", d, map[string]any{"Note__c": "changed"})
	}); err != nil {
		t.Fatal(err)
	}
	if len(*calls) > 0 {
		t.Fatal(*calls)
	}
}

func TestMasterSaveSkipsAccessAndHooks(t *testing.T) {
	r, m := masterFixture(t)
	r.p = r.standardUser(testUserID("005000000000RW1"), map[string]string{"Rm__c": metadata.AccessRead})
	hooks["Rm__c"] = Hook{Before: func(context.Context, database, Principal, string, string, map[string]any, map[string]any) error {
		return errors.New("master hook ran")
	}}
	t.Cleanup(func() { delete(hooks, "Rm__c") })
	calls := recordMasterSlots(t)
	if err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		_, err := tx.Create(ctx, "Rd__c", detailAmount(m, "1"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 {
		t.Fatal(*calls)
	}
}

func TestLoadModeNoMasterSave(t *testing.T) {
	r, m := masterFixture(t)
	r.p.Load = true
	calls := recordMasterSlots(t)
	if err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		_, err := tx.Create(ctx, "Rd__c", detailAmount(m, "1"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(*calls) > 0 {
		t.Fatal(*calls)
	}
	r.expectValues(m, map[string]string{"Total__c": "0"})
}

func TestCommitRefusesUndrainedUnit(t *testing.T) {
	r, m := masterFixture(t)
	e, err := policy.ForAPI(r.p, "65.0")
	if err != nil {
		t.Fatal(err)
	}
	err = WithTenantTx(r.ctx, r.pool, e, func(db pgx.Tx) error {
		_, err := Bind(db, e, *r.p.Catalog).Create(r.ctx, "Rd__c", detailAmount(m, "1"))
		return err
	})
	if !errors.Is(err, errUndrainedUnit) {
		t.Fatal(err)
	}
	r.expectValues(m, map[string]string{"Total__c": "0"})
}

func TestMasterCalculationFollowsDetailAfterSave(t *testing.T) {
	r, m := masterFixture(t)
	t.Cleanup(resetSlotsForTest)
	err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		var seen string
		RegisterSlot(StageAfterSaveFlows, "Rd__c", func(context.Context, *Automation, SlotRow) error {
			seen = r.textIn(tx.db, "Rm__c", "Total__c", m)
			return nil
		})
		if _, err := tx.Create(ctx, "Rd__c", detailAmount(m, "150")); err != nil {
			return err
		}
		if got := r.textIn(tx.db, "Rm__c", "Total__c", m); seen != "0" || got != "150" {
			t.Fatalf("total at after-save %q, after rollups %q", seen, got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMasterQueueDiscardsRolledBackSavepoint(t *testing.T) {
	r, m := masterFixture(t)
	r.installRule("Rm__c", "Limit", "Total__c > 100", true, false)
	ctx := BeginUnit(r.ctx)
	e, err := policy.ForAPI(r.p, "65.0")
	if err != nil {
		t.Fatal(err)
	}
	err = WithTenantTx(ctx, r.pool, e, func(db pgx.Tx) error {
		sp, err := db.Begin(ctx)
		if err != nil {
			return err
		}
		MarkRow(ctx, 1)
		if _, err = Bind(sp, e, *r.p.Catalog).Create(ctx, "Rd__c", detailAmount(m, "150")); err != nil {
			return err
		}
		if err = sp.Rollback(ctx); err != nil {
			return err
		}
		MarkRow(ctx, 2)
		tx := Bind(db, e, *r.p.Catalog)
		if _, err = tx.Create(ctx, "Rd__c", detailAmount(m, "150")); err != nil {
			return err
		}
		return tx.EndUnit(ctx)
	})
	expectMasterRule(t, err, m, 2)
}

// A batch saved for several callers (flow interviews) attributes each queued master to its row's owner.
func TestBatchOwnersAttributeMasters(t *testing.T) {
	r, m := masterFixture(t)
	other := r.create("Rm__c", map[string]any{"Name": "other"})
	r.installRule("Rm__c", "Limit", "Total__c > 100", true, false)
	err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		ctx, a := tx.Automation(ctx)
		results, err := a.SaveBatch(WithBatchOwners(ctx, []int{4, 7}), ModeSystem, "Rd__c", []BatchRow{{Data: detailAmount(other, "50")}, {Data: detailAmount(m, "150")}})
		if err == nil && (results[0].Err != nil || results[1].Err != nil) {
			t.Fatal(results)
		}
		return err
	})
	expectMasterRule(t, err, m, 7)
}
