package records

import (
	"context"
	"testing"
	"time"

	"salescompel/internal/assignment"
	"salescompel/internal/policy"
	"salescompel/internal/workflow"
)

func TestWorkflowSkippedPaths(t *testing.T) {
	b := ruleFixture(t)
	installWorkflow(b, "Lead", workflow.Rule{Name: "All", Formula: "TRUE", Trigger: "onAllChanges"})
	check := recordWorkflow(t)
	p := b.p
	p.Load = true
	if _, err := b.createAs(p, "Lead", newLead("Loaded")); err != nil {
		t.Fatal(err)
	}
	check()
	t.Cleanup(resetSlotsForTest)
	RegisterSlot(StageAfterSaveFlows, "Lead", func(ctx context.Context, a *Automation, row SlotRow) error {
		if row.Op() == "create" {
			_, err := a.Save(ctx, ModeUser, "Lead", row.ID(), map[string]any{"Company": "Inner"})
			return err
		}
		return nil
	})
	id := b.create("Lead", newLead("Outer"))
	check("All")
	b.mustRemove("Lead", id)
	check()
	succeeded(b, b.undelete(id)[0], id)
	check()
	installWorkflow(b, "Account", workflow.Rule{Name: "ConvertedAccount", Formula: "TRUE", Trigger: "onCreateOnly"})
	convert := b.p
	sys := convert.Perms.System()
	sys.ConvertLeads = true
	convert.Perms = policy.Union(policy.PermissionSet{System: sys})
	if err := b.binTx(convert, func(tx *Tx) error {
		tx.execution = policy.ExecutionContext{Principal: convert, APIVersion: "65.0", SharingMode: "tenant", PrivilegeMode: "user"}
		_, err := tx.ConvertLead(b.ctx, ConvertRequest{LeadID: id, ConvertedStatus: "Qualified"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestWorkflowMasterRollupFires(t *testing.T) {
	r, m := masterFixture(t)
	installWorkflow(r.binDB, "Rm__c",
		workflow.Rule{Name: "Total", Trigger: "onAllChanges", Formula: "PRIORVALUE(Total__c) = 0 && Total__c > 0"},
		workflow.Rule{Name: "Over", Trigger: "onCreateOrTriggeringUpdate", Criteria: []assignment.Criterion{item("Total__c", "greaterThan", "10")}},
	)
	if o := r.object("Rm__c"); !o.HasWorkflow || o.HasActiveValidationRules {
		t.Fatal("the master must have workflow rules only")
	}
	check := recordWorkflow(t)
	add := func(amount string) {
		t.Helper()
		if err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
			_, err := tx.Create(ctx, "Rd__c", detailAmount(m, amount))
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	add("5")
	check("Total")
	add("10")
	check("Over")
	add("1")
	check()
}

// A conversion runs no rules on the records it writes (D73-02), but a master
// whose roll-up it changes gets its ordinary master save (ruling R16).
func TestWorkflowConversionMasterSave(t *testing.T) {
	r := newRollupDB(t)
	// A conversion writes standard objects only, which no roll-up may summarize
	// yet. Point a stored one at Opportunity to see the path it would take.
	r.customObjects([]string{"Wd__c"}, detailInputs("Account", "Wd__c", false))
	r.rollups(rollupInput("Account", "Deals__c", "Wd__c", "count", ""))
	if tag, err := r.pool.Exec(r.ctx, `UPDATE sc_catalog.fields SET definition=replace(replace(definition::text,'"Wd__c"','"Opportunity"'),'"Master__c"','"AccountId"')::jsonb
 WHERE tenant_id=$1 AND api_name='Deals__c'`, r.p.Tenant); err != nil || tag.RowsAffected() != 1 {
		t.Fatal(tag, err)
	}
	account := r.create("Account", map[string]any{"Name": "Existing"})
	leads := []string{r.create("Lead", newLead("First")), r.create("Lead", newLead("Second"))}
	created := workflow.Rule{Name: "Created", Trigger: "onCreateOnly", Formula: "TRUE"}
	written := workflow.Rule{Name: "Written", Trigger: "onAllChanges", Formula: "TRUE"}
	for _, object := range []string{"Lead", "Contact", "Opportunity"} {
		installWorkflow(r.binDB, object, created, written)
	}
	installWorkflow(r.binDB, "Account", created, workflow.Rule{Name: "Deals", Trigger: "onCreateOrTriggeringUpdate", Criteria: []assignment.Criterion{item("Deals__c", "greaterThan", "0")}})
	if n := len(r.p.Catalog.RollupsOver("Opportunity")); n != 1 {
		t.Fatal("roll-ups over Opportunity:", n)
	}
	check := recordWorkflow(t)
	p := r.p
	sys := p.Perms.System()
	sys.ConvertLeads = true
	p.Perms = policy.Union(policy.PermissionSet{System: sys})
	for i, target := range []string{account, ""} {
		ctx := BeginUnit(r.ctx)
		if err := r.binTx(p, func(tx *Tx) error {
			tx.execution = policy.ExecutionContext{Principal: p, APIVersion: "65.0", SharingMode: "tenant", PrivilegeMode: "user"}
			if _, err := tx.ConvertLead(ctx, ConvertRequest{LeadID: leads[i], ConvertedStatus: "Qualified", AccountID: target}); err != nil {
				return err
			}
			check() // Nothing until the masters are saved.
			return tx.EndUnit(ctx)
		}); err != nil {
			t.Fatal(err)
		}
		check("Deals")
	}
}

// One save and the master save it causes judge at one instant, also outside a
// request; the next chunk of the unit takes its own.
func TestWorkflowOneInstant(t *testing.T) {
	r, m := masterFixture(t)
	for _, object := range []string{"Rd__c", "Rm__c"} {
		installWorkflow(r.binDB, object, workflow.Rule{Name: "All", Trigger: "onAllChanges", Formula: "TRUE"})
	}
	if scopeOf(r.ctx) != nil {
		t.Fatal("the test needs a context outside a request")
	}
	var seen []time.Time
	old := setObserver(func(_ context.Context, st Stage, s *saveState) {
		if st == StageWorkflowRules {
			s.workflowActions = func(context.Context, []workflow.Rule) error {
				seen = append(seen, s.workflowEnv.Now)
				return nil
			}
		}
	})
	t.Cleanup(func() { setObserver(old) })
	if err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		for range 2 {
			if _, err := tx.Create(ctx, "Rd__c", detailAmount(m, "1")); err != nil {
				return err
			}
			if err := tx.EndChunk(ctx); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 4 || !seen[0].Equal(seen[1]) || !seen[2].Equal(seen[3]) || seen[0].Equal(seen[2]) {
		t.Fatalf("instants %v", seen)
	}
}

// A trigger's own update of the record shows in what its rules are judged on.
func TestWorkflowSeesTriggerUpdate(t *testing.T) {
	r, m := masterFixture(t)
	t.Cleanup(resetSlotsForTest)
	RegisterSlot(StageAfterTriggers, "Rm__c", func(ctx context.Context, a *Automation, row SlotRow) error {
		if a.EnteredAfterSave(row.ID()) > 1 {
			return nil
		}
		_, err := a.Save(ctx, ModeSystem, "Rm__c", row.ID(), map[string]any{"Name": "renamed"})
		return err
	})
	installWorkflow(r.binDB, "Rm__c", workflow.Rule{Name: "Renamed", Trigger: "onAllChanges", Formula: `Name = "renamed"`})
	check := recordWorkflow(t)
	if err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		_, err := tx.Create(ctx, "Rd__c", detailAmount(m, "5"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	check("Renamed")
}

// A trigger that deletes its record leaves nothing to judge, and a rule must
// not make that save fail.
func TestWorkflowTriggerDeletesRecord(t *testing.T) {
	b := ruleFixture(t)
	installWorkflow(b, "Lead", workflow.Rule{Name: "All", Trigger: "onAllChanges", Formula: "TRUE"})
	t.Cleanup(resetSlotsForTest)
	RegisterSlot(StageAfterTriggers, "Lead", func(ctx context.Context, a *Automation, row SlotRow) error {
		if row.Op() != "create" {
			return nil
		}
		return a.Delete(ctx, ModeSystem, "Lead", row.ID())
	})
	check := recordWorkflow(t)
	b.create("Lead", newLead("Gone"))
	check()
}

func TestWorkflowSeesAssignedOwner(t *testing.T) {
	b := ruleFixture(t)
	owner := testUserID("005000000000AW5")
	b.leadUser(owner)
	b.installAssignment([]assignment.Rule{leadRule("Route", toUser(owner))}, "Route")
	installWorkflow(b, "Lead", workflow.Rule{Name: "Assigned", Trigger: "onAllChanges", Formula: `OwnerId = "` + owner + `"`})
	check := recordWorkflow(t)
	b.mustAssignCreate(b.p, activeRule, newLead("Routed"))
	check("Assigned")
}
