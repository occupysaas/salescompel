package records

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

func onMaster(u workflow.FieldUpdate, field string) workflow.FieldUpdate {
	u.TargetObject = field
	return u
}

// masterStatus adds writable fields to the master object.
func (r *rollupDB) masterStatus(master string) {
	r.t.Helper()
	r.customObjects(nil, []metadata.FieldInput{
		{Object: master, Name: "Status__c", Label: "Status", Type: "Text", Length: 10},
		{Object: master, Name: "Phase__c", Label: "Phase", Type: "Picklist", Values: rollupStages},
		{Object: master, Name: "Size__c", Label: "Size", Type: "Number", Precision: 18, Scale: 0},
	})
}

func TestWorkflowMasterUpdate(t *testing.T) {
	r, m := masterFixture(t)
	r.masterStatus("Rm__c")
	other := r.create("Rm__c", map[string]any{"Name": "other", "Phase__c": "Open"})
	r.installRule("Rm__c", "NoBad", `Status__c = "B1"`, true, false) // Updates skip custom validation.
	next := workflow.FieldUpdate{Name: "phase", Field: "Phase__c", Operation: "NextValue", TargetObject: "Rd__c.Master__c"}
	reevaluated := onMaster(literal("a", "Status__c", "A"), "Master__c")
	reevaluated.Reevaluate = true // Only a change of the same object re-evaluates.
	installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{
		reevaluated, onMaster(computed("b", "Status__c", `"B" & TEXT(Amount__c)`), "Master__c"), next,
		onMaster(literal("long", "Status__c", "12345678901"), "Master__c"),
	}, updating("First", `Note__c = "go"`, "b", "a"), updating("Second", `Note__c = "go"`, "phase"),
		updating("Long", `Note__c = "long"`, "long"))
	installUpdates(r.binDB, "Rm__c", []workflow.FieldUpdate{literal("loop", "Size__c", "9")}, updating("Loop", "TRUE", "loop"))
	t.Cleanup(resetSlotsForTest)
	triggers := 0
	RegisterSlot(StageAfterTriggers, "Rm__c", func(_ context.Context, _ *Automation, row SlotRow) error {
		if row.Op() == "update" {
			triggers++
		}
		return nil
	})
	id := r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("1")})
	r.update("Rd__c", id, map[string]any{"Note__c": "go"})
	r.expectValues(m, map[string]string{"Status__c": "B1", "Phase__c": "NULL", "Size__c": "NULL"})
	if triggers != 1 {
		t.Fatal("master triggers ran", triggers, "times")
	}
	// The same value again writes nothing.
	r.update("Rd__c", id, map[string]any{"Note__c": "go"})
	if triggers != 1 {
		t.Fatal("an unchanged master was saved")
	}
	// A move updates the new master only.
	r.update("Rd__c", id, map[string]any{"Master__c": other, "Amount__c": json.Number("2")})
	r.expectValues(m, map[string]string{"Status__c": "B1"})
	r.expectValues(other, map[string]string{"Status__c": "B2", "Phase__c": "Won"})

	err := r.attempt(func(db database) error { return update(r.ctx, db, r.p, "Rd__c", id, map[string]any{"Note__c": "long"}) })
	if api := apiError(t, err); api.Code != "STRING_TOO_LONG" || api.Fields[0] != "Status__c" {
		t.Fatal(api)
	}
	if got := r.textOf("Rd__c", "Note__c", id); got != "go" {
		t.Fatal("the refused save was stored:", got)
	}
}

// A refused value in a master's own save belongs to the rows that caused it.
func TestWorkflowMasterSaveRefusedValue(t *testing.T) {
	r, m := masterFixture(t)
	other := r.create("Rm__c", map[string]any{"Name": "other"})
	installUpdates(r.binDB, "Rm__c", []workflow.FieldUpdate{{Name: "null", Field: "Name", Operation: "Null"}}, updating("Null", "Total__c > 10", "null"))
	err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		for i, d := range []map[string]any{detailAmount(other, "1"), detailAmount(m, "11")} {
			MarkRow(ctx, i)
			if _, err := tx.Create(ctx, "Rd__c", d); err != nil {
				return err
			}
		}
		return nil
	})
	var chunk *ChunkError
	if !errors.As(err, &chunk) || len(chunk.Failures) != 1 {
		t.Fatal(err)
	}
	f := chunk.Failures[0]
	if f.ID != m || len(f.Rows) != 1 || f.Rows[0] != 1 || apiError(t, f.Err).Code != "REQUIRED_FIELD_MISSING" {
		t.Fatal(f)
	}
}

// lockRace holds the row held, starts save, and waits until it blocks on that
// row. No row of free may be locked then. It then lets the save finish.
func (r *rollupDB) lockRace(held [2]string, free [][2]string, save func(context.Context, database) error) {
	r.t.Helper()
	holder := r.holdRow(held[0], held[1], false)
	var holderPID int
	if err := holder.QueryRow(r.ctx, "SELECT pg_backend_pid()").Scan(&holderPID); err != nil {
		r.t.Fatal(err)
	}
	pid, done := r.goTx(save)
	deadline := time.Now().Add(rollupRaceDeadline)
	for blocked := false; !blocked; {
		select {
		case err := <-done:
			r.t.Fatalf("the save finished without the lock of %s: %v", held[0], err)
		default:
		}
		if time.Now().After(deadline) {
			r.t.Fatal("the save never waited for", held[0])
		}
		if err := r.pool.QueryRow(r.ctx, "SELECT $1::int=ANY(pg_blocking_pids($2::int))", holderPID, pid).Scan(&blocked); err != nil {
			r.t.Fatal(err)
		}
		if !blocked {
			time.Sleep(20 * time.Millisecond)
		}
	}
	for _, f := range free {
		if _, err := r.pool.Exec(r.ctx, "SELECT id FROM "+r.object(f[0]).TableSQL()+" WHERE tenant_id=$1 AND id=$2 FOR UPDATE NOWAIT", r.p.Tenant, f[1]); err != nil {
			r.t.Fatalf("%s is locked before %s: %v", f[0], held[0], err)
		}
	}
	if err := holder.Rollback(r.ctx); err != nil {
		r.t.Fatal(err)
	}
	if err := r.awaitDone(done); err != nil {
		r.t.Fatal(err)
	}
}

func TestWorkflowMasterLockOrder(t *testing.T) {
	saveNote := func(r *rollupDB, id string, data map[string]any) func(context.Context, database) error {
		return func(ctx context.Context, db database) error {
			return update(BeginUnit(ctx), db, r.p, "Rd__c", id, data)
		}
	}
	note := map[string]any{"Note__c": "go"}
	t.Run("roll-up field", func(t *testing.T) {
		r, m := masterFixture(t)
		other := r.create("Rm__c", map[string]any{"Name": "other"})
		installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{literal("five", "Amount__c", "5")}, updating("Five", "TRUE", "five"))
		id := r.detailRow("Rd__c", m, nil)
		r.lockRace([2]string{"Rm__c", m}, [][2]string{{"Rd__c", id}}, saveNote(r, id, note))
		for _, held := range []string{m, other} { // The old and the new master.
			r.lockRace([2]string{"Rm__c", held}, [][2]string{{"Rd__c", id}}, saveNote(r, id, map[string]any{"Master__c": other}))
			r.update("Rd__c", id, map[string]any{"Master__c": m})
		}
	})
	t.Run("master field", func(t *testing.T) {
		r := newRollupDB(t)
		r.masterDetail("Rm__c", "Rd__c", metadata.FieldInput{Object: "Rd__c", Name: "Key__c", Label: "Key", Type: "Text", Length: 20, ExternalID: true, Unique: true})
		r.masterStatus("Rm__c")
		m := r.create("Rm__c", map[string]any{"Name": "m"})
		installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{onMaster(literal("seen", "Status__c", "seen"), "Master__c")}, updating("Seen", "TRUE", "seen"))
		id := r.detailRow("Rd__c", m, map[string]any{"Key__c": "k"})
		r.lockRace([2]string{"Rm__c", m}, [][2]string{{"Rd__c", id}}, saveNote(r, id, note))
		// An upsert locks the row it matches before it updates it.
		r.lockRace([2]string{"Rm__c", m}, [][2]string{{"Rd__c", id}}, func(ctx context.Context, db database) error {
			ctx = BeginUnit(ctx)
			tx := &Tx{db: &unitTx{Tx: db.(pgx.Tx), u: unit(ctx)}, principal: r.p, catalog: *r.p.Catalog}
			_, _, err := tx.UpsertBy(ctx, "Rd__c", "Key__c", "k", map[string]any{"Note__c": "go"}, nil)
			return err
		})
	})
	// The master's own rules, or an update of the master, can reach the
	// master's master: it is locked before both.
	for _, own := range []bool{true, false} {
		t.Run(map[bool]string{true: "master's rules", false: "master's roll-up field"}[own], func(t *testing.T) {
			r := newRollupDB(t)
			r.customObjects([]string{"Rg__c"}, nil)
			inputs := append([]metadata.FieldInput{{Object: "Rm__c", Name: "Top__c", Label: "Top", Type: "MasterDetail", ReferenceTo: "Rg__c"}}, detailInputs("Rm__c", "Rd__c", false)...)
			r.customObjects([]string{"Rm__c", "Rd__c"}, inputs)
			r.masterStatus("Rm__c")
			top := rollupInput("Rg__c", "Sizes__c", "Rm__c", "sum", "Size__c")
			top.Summary.ForeignKey = "Top__c"
			r.rollups(top, rollupInput("Rm__c", "Total__c", "Rd__c", "sum", "Amount__c"))
			g := r.create("Rg__c", map[string]any{"Name": "g"})
			m := r.create("Rm__c", map[string]any{"Name": "m", "Top__c": g})
			id := r.detailRow("Rd__c", m, nil)
			if own {
				installUpdates(r.binDB, "Rm__c", []workflow.FieldUpdate{computed("size", "Size__c", "Total__c")}, updating("Size", "TRUE", "size"))
			} else {
				installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{onMaster(computed("size", "Size__c", "Amount__c"), "Master__c")}, updating("Size", "TRUE", "size"))
			}
			r.lockRace([2]string{"Rg__c", g}, [][2]string{{"Rd__c", id}, {"Rm__c", m}}, func(ctx context.Context, db database) error {
				ctx = BeginUnit(ctx)
				tx := &Tx{db: db.(pgx.Tx), principal: r.p, catalog: *r.p.Catalog}
				if err := tx.Update(ctx, "Rd__c", id, map[string]any{"Amount__c": json.Number("7")}); err != nil {
					return err
				}
				return tx.EndUnit(ctx)
			})
			if got := r.textOf("Rg__c", "Sizes__c", g); got != "7" {
				t.Fatal("the top roll-up is", got)
			}
		})
	}
}

// Rules that reach no master leave the save's locks as they were.
func TestWorkflowNoMasterLock(t *testing.T) {
	r, m := masterFixture(t)
	installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{literal("day", "Day__c", "2030-01-01")}, updating("Day", "TRUE", "day"))
	id := r.detailRow("Rd__c", m, nil)
	r.do(func(db database) {
		rec := &lockRecorder{database: db}
		if err := update(r.ctx, rec, r.p, "Rd__c", id, map[string]any{"Note__c": "x"}); err != nil {
			t.Fatal(err)
		}
		for _, s := range rec.stmts {
			if strings.Contains(s.sql, "FOR NO KEY UPDATE") {
				t.Fatal("locked:", s.sql)
			}
		}
	})
}
