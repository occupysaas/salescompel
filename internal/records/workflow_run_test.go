package records

import (
	"context"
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
