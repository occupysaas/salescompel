package records

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/assignment"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/recordid"
)

// Without the assignment-rules stage the owner stays the creator.
func TestAssignmentAssignsOnCreate(t *testing.T) {
	b := ruleFixture(t)
	a, c := testUserID("005000000000AC1"), testUserID("005000000000AC2")
	b.leadUser(a)
	b.leadUser(c)
	b.installAssignment([]assignment.Rule{leadRule("Routing",
		toUser(leadUsername(a), item("Lead.LeadSource", "equals", "Web")),
		toUser(c))}, "Routing")
	web := b.mustAssignCreate(b.p, activeRule, newLead("Web Co", "LeadSource", "Web"))
	b.wantOwner(web, a, "the Web lead")
	other := b.mustAssignCreate(b.p, activeRule, newLead("Other Co", "LeadSource", "Other"))
	b.wantOwner(other, c, "the catch-all lead")
}

func TestAssignmentNoneKeepsOwner(t *testing.T) {
	b := ruleFixture(t)
	a := testUserID("005000000000AK1")
	b.leadUser(a)
	b.installAssignment([]assignment.Rule{leadRule("All", toUser(a))}, "All")
	id := b.mustAssignCreate(b.p, AutoAssign{}, newLead("No choice"))
	b.wantOwner(id, b.p.User, "a create without a choice")
	b.do(func(db database) {
		var err error
		if id, err = create(b.ctx, db, b.p, "Lead", newLead("Plain")); err != nil {
			t.Fatal(err)
		}
	})
	b.wantOwner(id, b.p.User, "a create on a context without a choice")
}

func TestAssignmentNamedRule(t *testing.T) {
	b := ruleFixture(t)
	a, c := testUserID("005000000000AN1"), testUserID("005000000000AN2")
	b.leadUser(a)
	b.leadUser(c)
	queue := assignment.Entry{AssignedTo: "Inbound", AssignedToType: "Queue"}
	ids := b.installAssignment([]assignment.Rule{leadRule("R1", toUser(a)), leadRule("R2", toUser(c))}, "R1")
	// The active R1 runs when named, by its 18- and 15-character ID.
	for _, ref := range []string{ids["R1"], ids["R1"][:15]} {
		id := b.mustAssignCreate(b.p, AutoAssign{Mode: AutoAssignRule, RuleID: ref}, newLead("Named"))
		b.wantOwner(id, a, "rule "+ref)
	}
	other := b.otherTenant(testUserID("005000000000AN3"))
	foreign := other.installAssignment([]assignment.Rule{leadRule("R9", toUser(leadUsername(c)))}, "R9")
	before := b.leadCount()
	// The inactive R2 is refused like an unknown ID (D76-09): it would make
	// c the owner without the caller's transfer right.
	for _, ref := range []string{ids["R2"], ids["R2"][:15], foreign["R9"], "01Qbad", testUserID("005000000000XYZ")} {
		_, err := b.assignCreate(b.p, AutoAssign{Mode: AutoAssignRule, RuleID: ref}, newLead("Refused"))
		wantInvalidRule(t, err)
	}
	if n := b.leadCount(); n != before {
		t.Fatalf("%d leads after the refused creates, want %d", n, before)
	}
	// R1 deactivated (it keeps its ID): its ID is refused too.
	r1 := ids["R1"]
	ids = b.installAssignment([]assignment.Rule{leadRule("R1", toUser(a))}, "")
	if ids["R1"] != r1 {
		t.Fatalf("R1 is %s after the reinstall, was %s", ids["R1"], r1)
	}
	_, err := b.assignCreate(b.p, AutoAssign{Mode: AutoAssignRule, RuleID: ids["R1"]}, newLead("None active"))
	wantInvalidRule(t, err)
	// A queue can't own a Lead yet (G76-01): the named rule fails the write.
	ids = b.installAssignment([]assignment.Rule{leadRule("R3", queue)}, "R3")
	_, err = b.assignCreate(b.p, AutoAssign{Mode: AutoAssignRule, RuleID: ids["R3"]}, newLead("Queued"))
	if api := apiError(t, err); api.Code != "INVALID_CROSS_REFERENCE_KEY" || !slices.Equal(api.Fields, []string{"OwnerId"}) {
		t.Fatalf("queue entry: got %s %v, want INVALID_CROSS_REFERENCE_KEY on OwnerId", api.Code, api.Fields)
	}
	if n := b.leadCount(); n != before {
		t.Fatalf("%d leads after the refused creates, want %d", n, before)
	}
}

func TestAssignmentStageOrder(t *testing.T) {
	b := ruleFixture(t)
	a := testUserID("005000000000AS1")
	b.leadUser(a)
	b.installAssignment([]assignment.Rule{leadRule("All", toUser(a))}, "All")
	t.Cleanup(resetSlotsForTest)
	seen := map[Stage][]string{}
	entered := -1
	for _, st := range []Stage{StageAfterTriggers, StageWorkflowRules, StageAfterSaveFlows} {
		RegisterSlot(st, "Lead", func(_ context.Context, au *Automation, row SlotRow) error {
			seen[st] = append(seen[st], fmt.Sprint(row.New("OwnerId")))
			if st == StageAfterSaveFlows {
				entered = au.EnteredAfterSave(row.ID())
			}
			return nil
		})
	}
	var outer, inner []Stage
	t.Cleanup(func() { setObserver(nil) })
	setObserver(func(_ context.Context, st Stage, s *saveState) {
		if !strings.EqualFold(s.object, "Lead") {
			return
		}
		if s.resave {
			inner = append(inner, st)
		} else {
			outer = append(outer, st)
		}
	})
	id := b.mustAssignCreate(b.p, activeRule, newLead("Order"))
	setObserver(nil)
	b.wantOwner(id, a, "the create")
	if !slices.Equal(outer, SaveStages) {
		t.Fatalf("the create ran %v, want %v", outer, SaveStages)
	}
	if want := []Stage{StageBeforeTriggers, StageSystemBefore, StageValidate, StageSave, StageSystemAfter, StageAfterTriggers, StageSharing}; !slices.Equal(inner, want) {
		t.Fatalf("the resave ran %v, want %v", inner, want)
	}
	// The after triggers run for the create (old owner) and again for the
	// resave (new owner); the later stages of the create see the new owner.
	want := map[Stage][]string{StageAfterTriggers: {b.p.User, a}, StageWorkflowRules: {a}, StageAfterSaveFlows: {a}}
	for st, owners := range want {
		if !slices.Equal(seen[st], owners) {
			t.Fatalf("%s saw owners %v, want %v", st, seen[st], owners)
		}
	}
	if entered != 1 {
		t.Fatalf("EnteredAfterSave %d, want 1", entered)
	}
}

func TestAssignmentResaveSkipsAccess(t *testing.T) {
	b := ruleFixture(t)
	a, owner := testUserID("005000000000AP1"), testUserID("005000000000AP2")
	b.leadUser(a)
	b.leadUser(owner)
	creator := b.standardUser(testUserID("005000000000AP3"), map[string]string{"Lead": metadata.AccessNone})
	b.installAssignment([]assignment.Rule{leadRule("All", toUser(a))}, "All")
	creator.Catalog = b.p.Catalog
	// The creator can't see a Lead owned by someone else, let alone transfer it.
	id := b.mustAssignCreate(creator, activeRule, newLead("Private", "OwnerId", owner))
	b.wantOwner(id, a, "the private lead")
}

func TestAssignmentInactiveAssigneeFails(t *testing.T) {
	b := ruleFixture(t)
	a := testUserID("005000000000AI1")
	b.leadUser(a)
	b.installAssignment([]assignment.Rule{leadRule("All", toUser(a))}, "All")
	b.do(func(db database) {
		if _, err := db.Exec(b.ctx, "UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1 AND id=$2", b.p.Tenant, a); err != nil {
			t.Fatal(err)
		}
	})
	before := b.leadCount()
	_, err := b.assignCreate(b.p, activeRule, newLead("Inactive"))
	api := apiError(t, err)
	if api.Code != "INVALID_CROSS_REFERENCE_KEY" || !slices.Equal(api.Fields, []string{"OwnerId"}) {
		t.Fatalf("got %s %v, want INVALID_CROSS_REFERENCE_KEY on OwnerId", api.Code, api.Fields)
	}
	if n := b.leadCount(); n != before {
		t.Fatalf("%d leads after the refused create, want %d", n, before)
	}
}

func TestAssignmentReassignRemovesManualShares(t *testing.T) {
	b := ruleFixture(t)
	a, owner, viewer := testUserID("005000000000AM1"), testUserID("005000000000AM2"), testUserID("005000000000AM3")
	for _, u := range []string{a, owner, viewer} {
		b.leadUser(u)
	}
	b.installAssignment([]assignment.Rule{leadRule("All", toUser(a))}, "All")
	id := b.mustAssignCreate(b.p, AutoAssign{}, newLead("Shared", "OwnerId", owner))
	share, err := recordid.New("02c")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.pool.Exec(b.ctx, `INSERT INTO sc_sharing.shares(tenant_id,id,object_id,record_id,user_or_group_id,access_level)
 VALUES($1,$2,$3,$4,$5,'Read')`, b.p.Tenant, share, b.object("Lead").ID, id, viewer); err != nil {
		t.Fatal(err)
	}
	shares := func() int {
		return b.count("SELECT count(*) FROM sc_sharing.shares WHERE tenant_id=$1 AND record_id=$2", id)
	}
	b.mustAssignUpdate(b.p, AutoAssign{}, id, map[string]any{"Company": "Kept"})
	b.wantOwner(id, owner, "an update without a choice")
	if n := shares(); n != 1 {
		t.Fatalf("%d manual shares after an update without a choice, want 1", n)
	}
	b.mustAssignUpdate(b.p, activeRule, id, map[string]any{"Company": "Moved"})
	b.wantOwner(id, a, "the reassigning update")
	if n := shares(); n != 0 {
		t.Fatalf("%d manual shares after the reassignment, want 0", n)
	}
}

func TestAssignmentSkipsLoadConvertAndMasterSave(t *testing.T) {
	b := ruleFixture(t)
	a := testUserID("005000000000AL1")
	b.leadUser(a)
	b.installAssignment([]assignment.Rule{leadRule("All", toUser(a))}, "All")

	loaded := b.mustAssignCreate(b.loader(), activeRule, newLead("Loaded"))
	b.wantOwner(loaded, b.p.User, "a data load")

	lead := b.mustAssignCreate(b.p, AutoAssign{}, newLead("Convert"))
	convert := b.p
	sys := convert.Perms.System()
	sys.ConvertLeads = true
	convert.Perms = policy.Union(policy.PermissionSet{System: sys})
	if err := b.binTx(convert, func(tx *Tx) error {
		tx.execution = policy.ExecutionContext{Principal: convert, APIVersion: "65.0", SharingMode: "tenant", PrivilegeMode: "user"}
		_, err := tx.ConvertLead(WithAutoAssign(b.ctx, activeRule), ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	b.wantOwner(lead, b.p.User, "lead conversion")

	master := b.mustAssignCreate(b.p, AutoAssign{}, newLead("Master"))
	reached := false
	t.Cleanup(func() { setObserver(nil) })
	setObserver(func(_ context.Context, st Stage, s *saveState) {
		if st == StageAssignmentRules && !s.mask[StageSave] {
			reached = true
		}
	})
	b.do(func(db database) {
		s := newSaveState(db, b.p, "update", "Lead", master, map[string]any{}, maskMasterSave)
		if err := runStages(WithAutoAssign(b.ctx, activeRule), s, SaveStages); err != nil {
			t.Fatal(err)
		}
	})
	setObserver(nil)
	if !reached {
		t.Fatal("the master save never reached the assignment-rules stage")
	}
	b.wantOwner(master, b.p.User, "a master save")
}

func TestAssignmentCountsNoLimits(t *testing.T) {
	b := ruleFixture(t)
	a := testUserID("005000000000AU1")
	b.leadUser(a)
	b.installAssignment([]assignment.Rule{leadRule("All", toUser(a))}, "All")
	t.Cleanup(resetSlotsForTest)
	type counts struct{ dml, dmlRows, queries, queryRows, entered int }
	var got []counts
	RegisterSlot(StageAfterSaveFlows, "Lead", func(ctx context.Context, au *Automation, row SlotRow) error {
		u := unit(ctx)
		got = append(got, counts{u.dmlStatements, u.dmlRows, u.queries, u.queryRows, au.EnteredAfterSave(row.ID())})
		return nil
	})
	created := b.mustAssignCreate(b.p, activeRule, newLead("Counted"))
	b.wantOwner(created, a, "the create")
	updated := b.mustAssignCreate(b.p, AutoAssign{}, newLead("Counted later"))
	b.mustAssignUpdate(b.p, activeRule, updated, map[string]any{"Company": "Reassigned"})
	b.wantOwner(updated, a, "the update")
	if want := []counts{{entered: 1}, {entered: 1}, {entered: 1}}; !slices.Equal(got, want) {
		t.Fatalf("after-save counters %+v, want %+v", got, want)
	}
}

func TestAssignmentResavePrincipal(t *testing.T) {
	b := ruleFixture(t)
	a, creatorID := testUserID("005000000000AV1"), testUserID("005000000000AV2")
	b.leadUser(a)
	b.leadUser(creatorID)
	b.installAssignment([]assignment.Rule{leadRule("All", toUser(a))}, "All")
	// Lead create without edit. OwnerId is not under field-level security
	// (metadata.Permissionable: OwnerField is not nillable), so there is no
	// field grant to take away.
	creator := Principal{Tenant: b.p.Tenant, User: creatorID, Catalog: b.p.Catalog,
		Perms: policy.Union(policy.PermissionSet{Objects: map[string]policy.ObjectAccess{"Lead": {Read: true, Create: true}}})}
	if owner, _ := b.p.Catalog.Field("Lead", "OwnerId"); metadata.Permissionable(owner) {
		t.Fatal("Lead.OwnerId is under field-level security: take the creator's edit on it away here")
	}
	// Automation on the trigger stages runs as the creator, also in the
	// resave: never with the resave's Modify All Data.
	t.Cleanup(resetSlotsForTest)
	// The resave's stages run as the creator too: only its transfer check
	// has Modify All Data.
	var stagesModifyAll []bool
	t.Cleanup(func() { setObserver(nil) })
	setObserver(func(_ context.Context, _ Stage, s *saveState) {
		if s.resave {
			stagesModifyAll = append(stagesModifyAll, s.p.Perms.System().ModifyAllData)
		}
	})
	var modifyAll []bool
	for _, st := range []Stage{StageBeforeTriggers, StageAfterTriggers} {
		RegisterSlot(st, "Lead", func(_ context.Context, au *Automation, _ SlotRow) error {
			modifyAll = append(modifyAll, au.principal.Perms.System().ModifyAllData)
			return nil
		})
	}
	id := b.mustAssignCreate(creator, activeRule, newLead("No edit"))
	b.wantOwner(id, a, "the create")
	setObserver(nil)
	if want := []bool{false, false, false, false}; !slices.Equal(modifyAll, want) {
		t.Fatalf("trigger automation Modify All Data %v, want %v (create and resave)", modifyAll, want)
	}
	if len(stagesModifyAll) != 7 || slices.Contains(stagesModifyAll, true) {
		t.Fatalf("resave stages Modify All Data %v, want 7 times false", stagesModifyAll)
	}
	if by := b.text("SELECT last_modified_by_id FROM public.leads WHERE tenant_id=$1 AND id=$2", id); by != creatorID {
		t.Fatalf("LastModifiedById %s, want the creator %s", by, creatorID)
	}
}

func TestAssignmentTenantIsolation(t *testing.T) {
	b := ruleFixture(t)
	other := b.otherTenant(testUserID("005000000000AT1"))
	theirs := testUserID("005000000000AT2")
	other.leadUser(theirs)
	ids := other.installAssignment([]assignment.Rule{leadRule("All", toUser(theirs))}, "All")
	own := other.mustAssignCreate(other.p, activeRule, newLead("Theirs"))
	other.wantOwner(own, theirs, "the other tenant's create")

	id := b.mustAssignCreate(b.p, activeRule, newLead("Ours"))
	b.wantOwner(id, b.p.User, "a create beside another tenant's active rule")
	before := b.leadCount()
	_, err := b.assignCreate(b.p, AutoAssign{Mode: AutoAssignRule, RuleID: ids["All"]}, newLead("Foreign"))
	wantInvalidRule(t, err)
	if n := b.leadCount(); n != before {
		t.Fatalf("%d leads after the refused create, want %d", n, before)
	}
}

func TestAutoAssignReachesAutomationSave(t *testing.T) {
	b := ruleFixture(t)
	a := testUserID("005000000000AR1")
	b.leadUser(a)
	b.installAssignment([]assignment.Rule{leadRule("All", toUser(a))}, "All")
	t.Cleanup(resetSlotsForTest)
	var lead string
	RegisterSlot(StageAfterSaveFlows, "Account", func(ctx context.Context, au *Automation, _ SlotRow) error {
		var err error
		lead, err = au.Save(ctx, ModeUser, "Lead", "", newLead("Indirect"))
		return err
	})
	if err := b.attempt(func(db database) error {
		_, err := create(WithAutoAssign(BeginUnit(b.ctx), activeRule), db, b.p, "Account", map[string]any{"Name": "Outer"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	b.wantOwner(lead, a, "the Lead automation saved")
}

func TestAssignmentResaveTriggerOwner(t *testing.T) {
	b := ruleFixture(t)
	a, z := testUserID("005000000000AZ1"), testUserID("005000000000AZ2")
	b.leadUser(a)
	b.leadUser(z)
	b.installAssignment([]assignment.Rule{leadRule("All", toUser(a))}, "All")
	t.Cleanup(resetSlotsForTest)
	// A before trigger that moves every reassigned Lead on to z.
	RegisterSlot(StageBeforeTriggers, "Lead", func(_ context.Context, _ *Automation, row SlotRow) error {
		if row.Op() == "update" && row.New("OwnerId") == a {
			return row.Set("OwnerId", z)
		}
		return nil
	})
	var later []string
	RegisterSlot(StageAfterSaveFlows, "Lead", func(_ context.Context, _ *Automation, row SlotRow) error {
		later = append(later, fmt.Sprint(row.New("OwnerId")))
		return nil
	})
	id := b.mustAssignCreate(b.p, activeRule, newLead("Moved on"))
	b.wantOwner(id, z, "the create")
	if !slices.Equal(later, []string{z}) {
		t.Fatalf("after-save flows saw owners %v, want [%s]", later, z)
	}
}
