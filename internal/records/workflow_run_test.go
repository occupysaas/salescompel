package records

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"strings"
	"testing"

	"salescompel/internal/workflow"
)

func TestWorkflowItemMovesRollup(t *testing.T) {
	r, m := masterFixture(t)
	rule := updating("Timed", "TRUE")
	rule.Timed = []workflow.TimeTrigger{{Unit: "Hours", Actions: []workflow.ActionRef{{Type: "FieldUpdate", Name: "amount"}}}}
	amount := literal("amount", "Amount__c", "12")
	amount.Reevaluate = true
	follow := updating("Follow", "Amount__c = 12", "mark")
	follow.Trigger = "onCreateOrTriggeringUpdate"
	follow.Timed = []workflow.TimeTrigger{{Unit: "Hours", Offset: 12}}
	installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{amount, literal("mark", "Note__c", "ran")}, rule, follow)
	id := r.detailRow("Rd__c", m, map[string]any{"Amount__c": "1"})
	err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		var rid, tid string
		if err := tx.db.QueryRow(ctx, "SELECT definition_id,path_name FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND record_id=$2", r.p.Tenant, id).Scan(&rid, &tid); err != nil {
			return err
		}
		out, err := tx.RunWorkflowItem(ctx, rid, tid, id, queueNow)
		if out.Err != nil {
			return out.Err
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.textOf("Rd__c", "Note__c", id); got != "ran" {
		t.Fatal("re-evaluation wrote", got)
	}
	var queued int
	if err := r.pool.QueryRow(r.ctx, "SELECT count(*) FROM sc_flow.scheduled_items i JOIN sc_setup.workflow_rules r ON (r.tenant_id,r.id)=(i.tenant_id,i.definition_id) WHERE i.tenant_id=$1 AND i.record_id=$2 AND r.name='Follow'", r.p.Tenant, id).Scan(&queued); err != nil || queued != 1 {
		t.Fatal(queued, err)
	}
	r.expectValues(m, map[string]string{"Total__c": "12"})
}

func TestWorkflowItemLocksAncestorsFirst(t *testing.T) {
	r, g, _ := threeLevels(t)
	m := r.create("Rm__c", map[string]any{"Name": "m", "Top__c": g})
	rule := updating("Timed", "TRUE")
	rule.Timed = []workflow.TimeTrigger{{Unit: "Hours", Actions: []workflow.ActionRef{{Type: "FieldUpdate", Name: "own"}, {Type: "FieldUpdate", Name: "above"}}}}
	installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{literal("own", "Note__c", "updated"), onMaster(literal("above", "Size__c", "7"), "Master__c")}, rule)
	id := r.detailRow("Rd__c", m, nil)
	r.lockRace([2]string{"Rg__c", g}, [][2]string{{"Rm__c", m}, {"Rd__c", id}}, func(ctx context.Context, db database) error {
		tx := &Tx{db: db.(pgx.Tx), principal: r.p, catalog: *r.p.Catalog}
		return runQueuedTrigger(ctx, tx, id, "Timed")
	})
}

func runQueuedTrigger(ctx context.Context, tx *Tx, id, name string) error {
	var rid, tid string
	err := tx.db.QueryRow(ctx, `SELECT i.definition_id,i.path_name FROM sc_flow.scheduled_items i JOIN sc_setup.workflow_rules r ON (r.tenant_id,r.id)=(i.tenant_id,i.definition_id) WHERE i.tenant_id=$1 AND i.record_id=$2 AND r.name=$3`, tx.principal.Tenant, id, name).Scan(&rid, &tid)
	if err != nil {
		return err
	}
	out, err := tx.RunWorkflowItem(ctx, rid, tid, id, queueNow)
	if out.Err != nil {
		return out.Err
	}
	return err
}

func TestWorkflowItemMaintainsDatesAfterWrite(t *testing.T) {
	b := queueFixture(t)
	mover := timed("Mover", "onCreateOnly", after("", 0, "Hours"))
	mover.Timed[0].Actions = []workflow.ActionRef{{Type: "FieldUpdate", Name: "move"}}
	active := timed("Active", "onCreateOnly", after("Day__c", 1, "Days"))
	off := timed("Off", "onCreateOnly", after("Day__c", 2, "Days"))
	installUpdates(b, "Account", []workflow.FieldUpdate{literal("move", "Day__c", "2040-01-05")}, mover, active, off)
	id := b.create("Account", map[string]any{"Name": "yes", "Day__c": "2040-06-01"})
	_, err := b.pool.Exec(b.ctx, `UPDATE sc_flow.scheduled_items i SET state='running' FROM sc_setup.workflow_rules r WHERE i.tenant_id=$1 AND i.record_id=$2 AND (r.tenant_id,r.id)=(i.tenant_id,i.definition_id) AND r.name='Mover'`, b.p.Tenant, id)
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.pool.Exec(b.ctx, "UPDATE sc_setup.workflow_rules SET active=false WHERE tenant_id=$1 AND name='Off'", b.p.Tenant)
	if err != nil {
		t.Fatal(err)
	}
	err = b.attempt(func(db database) error {
		tx := &Tx{db: db.(pgx.Tx), principal: b.p, catalog: *b.p.Catalog}
		return runQueuedTrigger(b.ctx, tx, id, "Mover")
	})
	if err != nil {
		t.Fatal(err)
	}
	b.wantQueued(id, "2030-01-02 03:04:05", "2040-01-06 08:00:00", "2040-06-03 07:00:00")
}

func TestWorkflowItemDateFormulaFault(t *testing.T) {
	b := queueFixture(t)
	err := metadata.OwnerTx(b.ctx, b.pool, b.p.Tenant, func(tx pgx.Tx) error {
		_, err := metadata.CreateStoredFieldTx(b.ctx, tx, b.p.Tenant, "Account", []byte(`{"name":"Deadline__c","label":"Deadline","type":"Formula","formula":"DATEVALUE(Name)","returnType":"Date"}`))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	rule := updating("Deadline", "TRUE")
	rule.Trigger = "onCreateOnly"
	rule.Timed = []workflow.TimeTrigger{after("Deadline__c", 0, "Hours")}
	installUpdates(b, "Account", nil, rule)
	id := b.create("Account", map[string]any{"Name": "2030-01-01"})
	b.changeItems(id, "state='running'")
	b.update("Account", id, map[string]any{"Name": "invalid date"})
	err = b.attempt(func(db database) error {
		tx := &Tx{db: db.(pgx.Tx), principal: b.p, catalog: *b.p.Catalog}
		return runQueuedTrigger(b.ctx, tx, id, "Deadline")
	})
	var api *APIError
	if !errors.As(err, &api) || api.Code != "FIELD_INTEGRITY_EXCEPTION" || !strings.Contains(api.Message, "Deadline__c") {
		t.Fatalf("date error = %v", err)
	}
}
