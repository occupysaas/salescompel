package records

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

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

// refusedMasters writes rows 0 to 3 under four new masters; the rule on the
// master refuses all but the last one's. It returns the masters.
func (r *rollupDB) refusedMasters() []string {
	r.t.Helper()
	var masters []string
	for range 4 {
		masters = append(masters, r.create("Rm__c", map[string]any{"Name": "many"}))
	}
	installUpdates(r.binDB, "Rm__c", []workflow.FieldUpdate{{Name: "null", Field: "Name", Operation: "Null"}}, updating("Null", "Total__c > 10", "null"))
	return masters
}

func refusedAmounts(ctx context.Context, tx *Tx, masters []string, skip map[int]error) error {
	for i, m := range masters {
		if skip[i] != nil {
			continue
		}
		amount := "11"
		if i == len(masters)-1 {
			amount = "1"
		}
		MarkRow(ctx, i)
		if _, err := tx.Create(ctx, "Rd__c", detailAmount(m, amount)); err != nil {
			return err
		}
	}
	return tx.EndChunk(ctx)
}

// Every refused master is reported by one attempt, so the rows of the others
// are saved.
func TestWorkflowMasterSaveManyRefused(t *testing.T) {
	r, _ := masterFixture(t)
	masters := r.refusedMasters()
	ctx := BeginUnit(r.ctx)
	r.do(func(db database) {
		attempts := 0
		failed, err := RetryChunk(ctx, &unitTx{Tx: db.(pgx.Tx), u: unit(ctx)}, 4, func(ctx context.Context, sp pgx.Tx, skip map[int]error) error {
			attempts++
			return refusedAmounts(ctx, &Tx{db: sp, principal: r.p, catalog: *r.p.Catalog}, masters, skip)
		})
		if err != nil || attempts != 2 || len(failed) != 3 || failed[3] != nil {
			t.Fatal(attempts, failed, err)
		}
	})
	for i, m := range masters {
		if got := r.textOf("Rm__c", "Total__c", m); got != map[bool]string{true: "1", false: "0"}[i == 3] {
			t.Fatal(i, got)
		}
	}
	// All or none: one error names every cause.
	err := r.masterUnit(func(ctx context.Context, tx *Tx) error { return refusedAmounts(ctx, tx, masters, nil) })
	var chunk *ChunkError
	if !errors.As(err, &chunk) || len(chunk.Failures) != 3 {
		t.Fatal(err)
	}
	causes := map[string]int{}
	for _, f := range chunk.Failures {
		if len(f.Rows) != 1 || apiError(t, f.Err).Code != "REQUIRED_FIELD_MISSING" {
			t.Fatal(f)
		}
		causes[f.ID] = f.Rows[0]
	}
	for i, m := range masters[:3] {
		if row, ok := causes[m]; !ok || row != i {
			t.Fatal(causes)
		}
	}
}

// A refused master save takes back what it queued and entered, and only a
// master with rules gets a savepoint.
func TestWorkflowMasterSaveSavepoint(t *testing.T) {
	r, g, _ := threeLevels(t)
	m := r.create("Rm__c", map[string]any{"Name": "m", "Top__c": g})
	size, null := computed("a", "Size__c", "Total__c"), workflow.FieldUpdate{Name: "null", Field: "Name", Operation: "Null"}
	size.Reevaluate = true
	for _, rules := range []bool{false, true} {
		if rules {
			installUpdates(r.binDB, "Rm__c", []workflow.FieldUpdate{size, null}, updating("Size", "TRUE", "a"), updating("Null", "Size__c > 10", "null"))
		}
		var rec *beginCounter
		r.do(func(db database) {
			ctx := BeginUnit(r.ctx)
			rec = &beginCounter{Tx: db.(pgx.Tx)}
			tx := &Tx{db: rec, principal: r.p, catalog: *r.p.Catalog}
			if _, err := tx.Create(ctx, "Rd__c", detailAmount(m, "1")); err != nil {
				t.Fatal(err)
			}
			rec.n = 0
			if err := tx.EndUnit(ctx); err != nil {
				t.Fatal(err)
			}
		})
		if (rec.n > 0) != rules {
			t.Fatal("with rules:", rules, "savepoints:", rec.n)
		}
	}
	ctx := BeginUnit(r.ctx)
	err := r.attempt(func(db database) error {
		tx := &Tx{db: &unitTx{Tx: db.(pgx.Tx), u: unit(ctx)}, principal: r.p, catalog: *r.p.Catalog}
		if _, err := tx.Create(ctx, "Rd__c", detailAmount(m, "11")); err != nil {
			return err
		}
		return tx.EndUnit(ctx)
	})
	var chunk *ChunkError
	if !errors.As(err, &chunk) || len(chunk.Failures) != 1 || chunk.Failures[0].ID != m {
		t.Fatal(err)
	}
	u := unit(ctx)
	if _, queued := u.masters[masterKey{"Rg__c", g}]; queued || u.entries[m] != 0 {
		t.Fatal("the refused save left its queue or entries:", u.masters, u.entries)
	}
}

type beginCounter struct {
	pgx.Tx
	n int
}

func (b *beginCounter) Begin(ctx context.Context) (pgx.Tx, error) {
	b.n++
	return b.Tx.Begin(ctx)
}

// The values before the request's first write to the master are its rules'
// prior ones, whether the caller's values or the detail's own update moved
// the roll-up. The master's triggering rule sees the detail's update either way.
func TestWorkflowMasterPriorValues(t *testing.T) {
	for name, own := range map[string]bool{"own update": true, "caller's value": false} {
		t.Run(name, func(t *testing.T) {
			r, m := masterFixture(t)
			r.masterStatus("Rm__c")
			id := r.detailRow("Rd__c", m, detailAmount(m, "1"))
			updates, names := []workflow.FieldUpdate{onMaster(literal("seen", "Status__c", "A"), "Master__c")}, []string{"seen"}
			data := map[string]any{"Note__c": "go"}
			if own {
				updates, names = append(updates, literal("five", "Amount__c", "5")), append(names, "five")
			} else {
				data["Amount__c"] = json.Number("5")
			}
			installUpdates(r.binDB, "Rd__c", updates, updating("Go", `Note__c = "go"`, names...))
			entering := updating("Entering", `Status__c = "A"`, "size")
			entering.Trigger = "onCreateOrTriggeringUpdate"
			installUpdates(r.binDB, "Rm__c", []workflow.FieldUpdate{literal("size", "Size__c", "9")}, entering)
			if err := r.masterUnit(func(ctx context.Context, tx *Tx) error { return tx.Update(ctx, "Rd__c", id, data) }); err != nil {
				t.Fatal(err)
			}
			r.expectValues(m, map[string]string{"Total__c": "5", "Status__c": "A", "Size__c": "9"})
		})
	}
}

// A master's rule that updates the master and re-evaluates still fires once.
func TestWorkflowMasterReevaluation(t *testing.T) {
	r, m := masterFixture(t)
	r.masterStatus("Rm__c")
	again := computed("again", "Size__c", "BLANKVALUE(Size__c, 0) + 1")
	again.Reevaluate = true
	installUpdates(r.binDB, "Rm__c", []workflow.FieldUpdate{again}, updating("Again", "Total__c > 0", "again"))
	if err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		_, err := tx.Create(ctx, "Rd__c", detailAmount(m, "5"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	r.expectValues(m, map[string]string{"Total__c": "5", "Size__c": "1"})
}
