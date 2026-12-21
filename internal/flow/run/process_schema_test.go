package run

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

func TestInvalidCreateOnlyProcessAllowsUpdate(t *testing.T) {
	f := afterProbe(t)
	ctx := t.Context()
	id := relatedAccount(t, f, map[string]any{"Name": "existing"})
	_, err := metadata.CreateFieldTx(ctx, f.db, f.p.Tenant, metadata.FieldInput{Object: "Account", Name: "Temporary__c", Label: "Temporary", Type: "Text", Length: 40})
	check(t, err)
	activateBefore(t, f, "CreateOnly", processXML("Account", "onCreateOnly", processSubject("Step", "current.Temporary__c"), false))
	check(t, metadata.DeleteFieldTx(ctx, f.db, f.p.Tenant, "Account", "Temporary__c"))
	reloadBefore(t, f)
	check(t, f.tx.Update(ctx, "Account", id, map[string]any{"Description": "update"}))
	_, err = f.tx.Create(ctx, "Account", map[string]any{"Name": "new"})
	var api *records.APIError
	if !errors.As(err, &api) || api.Code != "CANNOT_EXECUTE_FLOW_TRIGGER" || !strings.Contains(api.Message, "Temporary__c") {
		t.Fatalf("create error = %v", err)
	}
}

func TestRelatedFormulaUsesInterviewTime(t *testing.T) {
	f := afterProbe(t)
	ownFormula(t, f, "Account", "Day__c", "Date", "TODAY()")
	activateBefore(t, f, "Compare", processXML("Account", "onAllChanges", createTask("Step", "own {!current.Day__c} parent {!current.Parent.Day__c}", ""), false))
	now := time.Date(2040, 1, 5, 14, 0, 0, 0, time.UTC)
	ctx := context.WithValue(t.Context(), scheduledTimeKey{}, now)
	parent, err := f.tx.Create(ctx, "Account", map[string]any{"Name": "parent"})
	check(t, err)
	_, err = f.tx.Create(ctx, "Account", map[string]any{"Name": "child", "ParentId": parent})
	check(t, err)
	wantTasks(t, f, "own 2040-01-05 parent ", "own 2040-01-05 parent 2040-01-05")
}

func TestParkedProcessFailsAfterActionFieldDeletion(t *testing.T) {
	f := waitProbe(t)
	ctx := t.Context()
	_, err := metadata.CreateFieldTx(ctx, f.db, f.p.Tenant, metadata.FieldInput{Object: "Account", Name: "Temporary__c", Label: "Temporary", Type: "Text", Length: 40})
	check(t, err)
	reloadBefore(t, f.recordFixture)
	xml := strings.Replace(waitProcess("onAllChanges", false, "", waitEvent("One", "Due__c", 0, "Days")), "<stringValue>later</stringValue>", "<elementReference>current.Temporary__c</elementReference>", 1)
	activateBefore(t, f.recordFixture, "P", xml)
	id := f.create(map[string]any{"Name": "go", "Due__c": nil})
	f.want(id, map[string]string{"W.One": "parked"})
	check(t, flow.Deactivate(ctx, f.db, "P"))
	check(t, metadata.DeleteFieldTx(ctx, f.db, f.p.Tenant, "Account", "Temporary__c"))
	reloadBefore(t, f.recordFixture)
	f.update(id, map[string]any{"Due__c": "2030-02-01"})
	var state, diagnostic string
	check(t, f.db.QueryRow(ctx, "SELECT state,coalesce(last_error,'') FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND record_id=$2", f.p.Tenant, id).Scan(&state, &diagnostic))
	if state != "failed" || !strings.Contains(diagnostic, "Temporary__c") {
		t.Fatalf("item state = %q, diagnostic = %q", state, diagnostic)
	}
	waiting, err := flow.Waiting(ctx, f.db, "P", 1)
	check(t, err)
	if waiting != 0 {
		t.Fatalf("waiting items after failure = %d", waiting)
	}
}
