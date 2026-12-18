package records

import (
	"context"
	"errors"
	"slices"
	"testing"

	"salescompel/internal/policy"
)

func TestRegisterSlotRefusesSystemStage(t *testing.T) {
	for _, st := range []Stage{StageAccess, StagePrepare, StageSystemBefore, StageValidate, StageSave, StageSystemAfter, StageRollups, StageSharing} {
		t.Run(string(st), func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("registration succeeded")
				}
			}()
			RegisterSlot(st, "*", nil)
		})
	}
}

func TestSlotRunsForObjectAndStar(t *testing.T) {
	b := ruleFixture(t)
	t.Cleanup(resetSlotsForTest)
	var got []int
	for i, object := range []string{"*", "Contact", "Account", "Account"} {
		RegisterSlot(StageBeforeTriggers, object, func(ctx context.Context, a *Automation, row SlotRow) error {
			if a == nil || row.Op() != "create" || row.Object() != "Account" || row.New("Name") != "A" || row.Old("Name") != nil {
				t.Fatal("unexpected create row")
			}
			got = append(got, i)
			return nil
		})
	}
	b.create("Account", map[string]any{"Name": "A"})
	if !slices.Equal(got, []int{2, 3, 0}) {
		t.Fatal(got)
	}
}

func TestSlotSetOnlyBeforeSave(t *testing.T) {
	b := ruleFixture(t)
	t.Cleanup(resetSlotsForTest)
	id := b.create("Account", map[string]any{"Name": "Original"})
	RegisterSlot(StageBeforeSaveFlows, "Account", func(_ context.Context, _ *Automation, row SlotRow) error {
		if row.ID() != id || row.Old("Name") != "Original" {
			t.Fatal("wrong old row")
		}
		return row.Set("Name", "Stored")
	})
	RegisterSlot(StageAfterSaveFlows, "Account", func(_ context.Context, _ *Automation, row SlotRow) error {
		if row.New("Name") != "Stored" || row.Set("Name", "Late") == nil {
			t.Fatal("unexpected after-save values")
		}
		return nil
	})
	data := map[string]any{"name": "Input"}
	b.update("Account", id, data)
	if data["name"] != "Input" {
		t.Fatal(data)
	}
	if got := b.text("select name from accounts where tenant_id=$1 and id=$2", id); got != "Stored" {
		t.Fatal(got)
	}
}

func TestSlotSetLeavesCallerMap(t *testing.T) {
	b := ruleFixture(t)
	t.Cleanup(resetSlotsForTest)
	RegisterSlot(StageBeforeSaveFlows, "Account", func(_ context.Context, _ *Automation, row SlotRow) error {
		return row.Set("Name", "Stored")
	})
	data := map[string]any{"Name": "Original"}
	id := b.create("Account", data)
	if got := data["Name"]; got != "Original" {
		t.Errorf("caller Name = %v, want Original", got)
	}
	if got := b.text("select name from accounts where tenant_id=$1 and id=$2", id); got != "Stored" {
		t.Errorf("stored Name = %q, want Stored", got)
	}
}

func TestSlotErrorFailsRow(t *testing.T) {
	b := ruleFixture(t)
	t.Cleanup(resetSlotsForTest)
	want := errors.New("refused")
	var id string
	RegisterSlot(StageAfterTriggers, "Account", func(_ context.Context, _ *Automation, row SlotRow) error { id = row.ID(); return want })
	err := b.attempt(func(db database) error {
		_, err := create(b.ctx, db, b.p, "Account", map[string]any{"Name": "A"})
		return err
	})
	if !errors.Is(err, want) || id == "" || b.live("Account", id) {
		t.Fatal(id, err)
	}
}

func TestLoadSkipsSlots(t *testing.T) {
	b := ruleFixture(t)
	t.Cleanup(resetSlotsForTest)
	b.p.Load = true
	RegisterSlot(StageAfterTriggers, "*", func(context.Context, *Automation, SlotRow) error { return errors.New("unexpected slot") })
	b.create("Account", map[string]any{"Name": "Loaded"})
}

func TestSystemWriteMasks(t *testing.T) {
	b := newFileDB(t)
	wantRecord := []Stage{StagePrepare, StageValidate, StageSave, StageRollups}
	wantSave := []Stage{StageAccess, StagePrepare, StageSystemBefore, StageValidate, StageSave, StageSystemAfter, StageRollups, StageSharing}
	wantDelete := []Stage{StageAccess, StageSystemBefore, StageSave, StageSystemAfter, StageRollups, StageSharing}
	opp, entry := pricedOpportunity(b, "0")
	quote := b.create("Quote", map[string]any{"Name": "Sync", "OpportunityId": opp, "Pricebook2Id": b.standardBook()})
	line := b.create("QuoteLineItem", with(numbers("Quantity", "1", "UnitPrice", "100"), "QuoteId", quote, "PricebookEntryId", entry))
	lead := b.create("Lead", map[string]any{"Company": "Convert", "LastName": "Test"})

	got := map[string][]Stage{}
	t.Cleanup(func() { setObserver(nil); resetSlotsForTest() })
	setObserver(func(_ context.Context, st Stage, s *saveState) { got[s.object] = append(got[s.object], st) })
	check := func(object string, want []Stage) {
		t.Helper()
		if !slices.Equal(got[object], want) {
			t.Fatalf("%s stages %v, want %v", object, got[object], want)
		}
		delete(got, object)
	}
	refuse := func(objects ...string) {
		for st := range maskFull {
			if !nonSlotStages[st] {
				for _, object := range objects {
					RegisterSlot(st, object, func(context.Context, *Automation, SlotRow) error { return errors.New("unexpected " + object + " slot") })
				}
			}
		}
	}
	refuse("ContentDocument", "ContentDocumentLink", "OpportunityLineItem", "Group")
	b.create("ContentVersion", map[string]any{"Title": "Hello", "PathOnClient": "hello.txt", "VersionData": b64("hello")})
	check("ContentDocument", wantRecord)
	check("ContentDocumentLink", wantSave)
	b.update("Opportunity", opp, map[string]any{"SyncedQuoteId": quote})
	check("OpportunityLineItem", wantSave)
	b.update("QuoteLineItem", line, numbers("Quantity", "2"))
	check("OpportunityLineItem", wantSave)
	b.mustRemove("QuoteLineItem", line)
	check("OpportunityLineItem", wantDelete)

	b.do(func(db database) {
		id, err := setupWrite(b.ctx, db, b.p, "create", "Group", "", map[string]any{"Name": "Slot group", "DeveloperName": "Slot_group"})
		if err != nil {
			t.Fatal(err)
		}
		check("Group", wantRecord)
		_, err = setupWrite(b.ctx, db, b.p, "delete", "Group", id, nil)
		if err != nil {
			t.Fatal(err)
		}
		check("Group", nil)
	})
	clear(got)
	refuse("*")
	sys := b.p.Perms.System()
	sys.ConvertLeads = true
	b.p.Perms = policy.Union(policy.PermissionSet{System: sys})
	err := b.binTx(b.p, func(tx *Tx) error {
		tx.execution = policy.ExecutionContext{Principal: b.p, APIVersion: "65.0", SharingMode: "tenant", PrivilegeMode: "user"}
		_, err := tx.ConvertLead(b.ctx, ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, object := range []string{"Account", "Contact", "Opportunity", "OpportunityContactRole"} {
		check(object, wantSave)
	}
	check("Lead", wantRecord)
}

func TestSlotDeleteAndUndeleteRows(t *testing.T) {
	b := newBinDB(t)
	t.Cleanup(resetSlotsForTest)
	id := b.create("Account", map[string]any{"Name": "Root"})
	var ops []string
	RegisterSlot(StageAfterTriggers, "Account", func(_ context.Context, _ *Automation, row SlotRow) error {
		ops = append(ops, row.Op())
		if row.ID() != id {
			return errors.New("unexpected row id")
		}
		if row.Op() == "delete" && row.Old("Name") != "Root" {
			return errors.New("missing deleted value")
		}
		if row.Op() == "undelete" && row.New("Name") != "Root" {
			return errors.New("missing restored value")
		}
		return nil
	})
	b.mustRemove("Account", id)
	if r := b.undelete(id); !r[0].Success || !slices.Equal(ops, []string{"delete", "undelete"}) {
		t.Fatal(r, ops)
	}
}

func TestSlotSetAutomationSkipsEditAccess(t *testing.T) {
	b := ruleFixture(t)
	id := b.create("Account", map[string]any{"Name": "test"})
	t.Cleanup(resetSlotsForTest)
	// The seed catalog lacks Account.Rating. Bind the fixture field to the Phone column.
	account := b.object("Account")
	for i, f := range account.Fields {
		if f.Name == "Phone" {
			account.Fields[i].Name = "Rating"
		}
	}
	auto := false
	RegisterSlot(StageBeforeSaveFlows, "Account", func(ctx context.Context, a *Automation, row SlotRow) error {
		if auto {
			if err := row.SetAutomation("Description", "hidden"); err != nil {
				return err
			}
			return row.SetAutomation("Rating", "Hot")
		}
		return row.Set("Rating", "Hot")
	})
	p := b.p
	p.Perms = policy.Union(policy.PermissionSet{Objects: map[string]policy.ObjectAccess{"Account": {Read: true, Edit: true}}, Fields: map[string]policy.FieldAccess{"Account.Rating": {Read: true}}})
	update := func(tx *Tx) error { return tx.Update(b.ctx, "Account", id, map[string]any{}) }
	wantCode(t, b.binTx(p, update), "INVALID_FIELD_FOR_INSERT_UPDATE")
	auto = true
	if err := b.binTx(p, update); err != nil {
		t.Fatal(err)
	}
	for _, principal := range []Principal{p, b.p} {
		if err := b.binTx(principal, func(tx *Tx) error {
			execution, err := policy.ForAPI(principal, "65.0")
			if err != nil {
				return err
			}
			row, err := Bind(tx.db, execution, *principal.Catalog).Read(b.ctx, "Account", id)
			if err != nil {
				return err
			}
			if row["Rating"] != "Hot" {
				t.Fatal(row)
			}
			description, ok := row["Description"]
			if principal.Perms.System().ModifyAllData {
				if description != "hidden" {
					t.Fatal(row)
				}
			} else if ok {
				t.Fatal(row)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}
