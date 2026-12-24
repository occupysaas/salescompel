package records

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"salescompel/internal/metadata"
)

// masterFlow stands for a before-save flow of the master.
func masterFlow(t *testing.T, fn func(row SlotRow) error) {
	t.Helper()
	t.Cleanup(resetSlotsForTest)
	RegisterSlot(StageBeforeSaveFlows, "Rm__c", func(_ context.Context, _ *Automation, row SlotRow) error {
		if row.Op() != "update" {
			return nil
		}
		return fn(row)
	})
}

func (r *rollupDB) details(rows ...map[string]any) error {
	return r.masterUnit(func(ctx context.Context, tx *Tx) error {
		for i, d := range rows {
			MarkRow(ctx, i)
			if _, err := tx.Create(ctx, "Rd__c", d); err != nil {
				return err
			}
		}
		return nil
	})
}

// What a flow sets is stored once, and the stages after the write see it.
func TestMasterFlowStoresChanges(t *testing.T) {
	r, m := masterFixture(t)
	r.masterStatus("Rm__c")
	masterFlow(t, func(row SlotRow) error {
		if !row.MasterSave() || !row.Writable() {
			t.Error("not a writable master save")
		}
		return errors.Join(row.SetAutomation("Status__c", "flow"), row.Set("Size__c", json.Number("7")))
	})
	var seen []any
	RegisterSlot(StageAfterTriggers, "Rm__c", func(_ context.Context, _ *Automation, row SlotRow) error {
		seen = append(seen, row.New("Status__c"), row.Old("Status__c"))
		return nil
	})
	if err := r.details(detailAmount(m, "50")); err != nil {
		t.Fatal(err)
	}
	r.expectValues(m, map[string]string{"Total__c": "50", "Status__c": "flow", "Size__c": "7"})
	if !slices.Equal(seen, []any{"flow", nil}) {
		t.Fatal("after-triggers saw", seen)
	}
}

// The master's validation rules judge what the flow set, and a refusal stores
// neither the flow's change nor the detail.
func TestMasterFlowChangeIsValidated(t *testing.T) {
	r, m := masterFixture(t)
	r.masterStatus("Rm__c")
	r.installRule("Rm__c", "NoBad", `Status__c = "bad"`, true, false)
	masterFlow(t, func(row SlotRow) error { return row.SetAutomation("Status__c", "bad") })
	expectMasterRule(t, r.details(detailAmount(m, "1")), m, 0)
	r.expectValues(m, map[string]string{"Total__c": "0", "Status__c": "NULL"})
}

// A failed flow and a value the field refuses fail only the rows of their
// master, and the transaction goes on.
func TestMasterFlowFailsItsRows(t *testing.T) {
	for name, fail := range map[string]func(SlotRow) error{
		"STRING_TOO_LONG":             func(row SlotRow) error { return row.SetAutomation("Status__c", "12345678901") },
		"CANNOT_EXECUTE_FLOW_TRIGGER": func(SlotRow) error { return problem(400, "CANNOT_EXECUTE_FLOW_TRIGGER", "failed") },
	} {
		t.Run(name, func(t *testing.T) {
			r, m := masterFixture(t)
			r.masterStatus("Rm__c")
			other := r.create("Rm__c", map[string]any{"Name": "other"})
			masterFlow(t, func(row SlotRow) error {
				if row.ID() == m {
					return fail(row)
				}
				return row.SetAutomation("Status__c", "ok")
			})
			err := r.details(detailAmount(other, "1"), detailAmount(m, "2"))
			var chunk *ChunkError
			if !errors.As(err, &chunk) || len(chunk.Failures) != 1 {
				t.Fatal(err)
			}
			f := chunk.Failures[0]
			if f.ID != m || !slices.Equal(f.Rows, []int{1}) || apiError(t, f.Err).Code != name {
				t.Fatal(f)
			}
		})
	}
}

// A flow's change to a summarized field moves the roll-up above the master,
// whose row is locked before the master's.
func TestMasterFlowMovesRollupAbove(t *testing.T) {
	r := newRollupDB(t)
	r.movable("Rm__c", "Rd__c")
	r.rollups(rollupInput("Rm__c", "Total__c", "Rd__c", "sum", "Amount__c"))
	r.customObjects([]string{"Rtop__c"}, []metadata.FieldInput{
		{Object: "Rm__c", Name: "Top__c", Label: "Top", Type: "MasterDetail", ReferenceTo: "Rtop__c"},
		{Object: "Rm__c", Name: "Size__c", Label: "Size", Type: "Number", Precision: 18, Scale: 0},
	})
	above := rollupInput("Rtop__c", "Sizes__c", "Rm__c", "sum", "Size__c")
	above.Summary.ForeignKey = "Top__c"
	r.rollups(above)
	top := r.create("Rtop__c", map[string]any{"Name": "top"})
	m := r.create("Rm__c", map[string]any{"Name": "master", "Top__c": top})
	flowFields.RLock()
	registered := flowFields.list
	flowFields.RUnlock()
	t.Cleanup(func() { RegisterFlowFields(registered) })
	RegisterFlowFields(func(_ context.Context, _ *Automation, object string) ([]string, error) {
		if object == "Rm__c" {
			return []string{"Size__c"}, nil
		}
		return nil, nil
	})
	masterFlow(t, func(row SlotRow) error { return row.SetAutomation("Size__c", json.Number("9")) })
	var locked []string
	rollupLockTrace = func(_, _ string, ids []string) { locked = append(locked, ids...) }
	t.Cleanup(func() { rollupLockTrace = nil })
	if err := r.details(detailAmount(m, "1")); err != nil {
		t.Fatal(err)
	}
	r.expectValues(m, map[string]string{"Total__c": "1", "Size__c": "9"})
	if got := r.textOf("Rtop__c", "Sizes__c", top); got != "9" {
		t.Fatal("the roll-up above is", got)
	}
	if len(locked) < 2 || locked[0] != top || locked[1] != m {
		t.Fatal("lock order", locked, "want", top, m)
	}
}
