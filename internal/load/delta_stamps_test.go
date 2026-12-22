package load

import (
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

const (
	stampOpp  = "006000000000Dv1"
	stampLine = "00k000000000Dv1"
	stampPBE  = "01u000000000Dv1"
)

func stampOpportunity(name, close string) string {
	return "Id,Name,StageName,CloseDate\n" + stampOpp + "," + name + ",Qualify," + close + "\n"
}

func stampLineItem(quantity string) string {
	return "Id,OpportunityId,PricebookEntryId,Quantity,UnitPrice\n" + stampLine + "," + stampOpp + "," + stampPBE + "," + quantity + ",50\n"
}

func stampEntry(price string) string {
	return "Id,Pricebook2Id,Product2Id,UnitPrice,IsActive\n" + stampPBE + ",01s000000000Dv1,01t000000000Dv1," + price + ",true\n"
}

func stampBase() map[string]string {
	return map[string]string{
		"Pricebook2":          "Id,Name,IsStandard\n01s000000000Dv1,Standard,true\n",
		"Product2":            "Id,Name,IsActive\n01t000000000Dv1,Widget,true\n",
		"PricebookEntry":      stampEntry("100"),
		"Opportunity":         stampOpportunity("Deal", "2030-12-31"),
		"OpportunityLineItem": stampLineItem("2"),
	}
}

// deleteAsLoad deletes a record as an earlier delta's deletion does: the
// load's baseline follows the delete, so a later restore is no conflict.
func (tt *testTenant) deleteAsLoad(object, id string) {
	tt.t.Helper()
	tt.deleteRecord(object, id)
	tt.exec("UPDATE sc_load.id_map SET written_at=now() WHERE tenant_id=$1 AND target_id=$2", tt.tenant, id)
}

// writeAsUser is a SalesCompel user's write outside any load.
func (tt *testTenant) writeAsUser(fn func(*records.Tx) error) {
	tt.t.Helper()
	p := policy.Principal{Tenant: tt.tenant, User: tt.admin, Username: tt.login}
	if err := (testBinder{tt.pool}).Within(tt.ctx, p, func(_ pgx.Tx, ops *records.Tx) error { return fn(ops) }); err != nil {
		tt.t.Fatal(err)
	}
}

// A derived recompute of a parent edited in SalesCompel must not clear its
// conflict baseline, so a later delta of that parent still reports it.
func TestDeltaStampDerivedKeepsEdit(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(stampBase())
	tt.writeAsUser(func(ops *records.Tx) error {
		return ops.Update(tt.ctx, "Opportunity", sfID(stampOpp), map[string]any{"Description": "local"})
	})
	one := deltaInput(t, base, map[string]string{"OpportunityLineItem": stampLineItem("3")}, nil, nil)
	tt.runDelta(one, Options{}, 0)
	two := deltaInput(t, one, map[string]string{"Opportunity": stampOpportunity("Deal", "2031-01-31")}, nil, nil)
	l := tt.runDelta(two, Options{}, 4)
	if k, c, f := tt.outcome(l, "Opportunity", 1); k != "skipped" || c != codeConflictKept || f != "CloseDate" {
		t.Fatal(k, c, f)
	}
	l = tt.runDelta(two, Options{OnConflict: "overwrite"}, 0)
	if k, c, _ := tt.outcome(l, "Opportunity", 1); k != "updated" || c != codeConflictOverwritten {
		t.Fatal(k, c)
	}
}

// Hook side writes of a load (line names after an opportunity or product
// rename) are the load's own writes, not SalesCompel edits.
func TestDeltaStampHookSideWrites(t *testing.T) {
	tt := newTestTenant(t)
	data := stampBase()
	base := tt.loadedBase(data)
	one := deltaInput(t, base, map[string]string{
		"Opportunity": stampOpportunity("Deal Two", "2030-12-31"),
		"Product2":    "Id,Name,IsActive\n01t000000000Dv1,Gadget,true\n",
	}, nil, nil)
	tt.runDelta(one, Options{}, 0)
	if tt.count("SELECT count(*) FROM public.opportunity_line_items WHERE tenant_id=$1 AND name='Deal Two Gadget'") != 1 {
		t.Fatal("line name did not follow the renames")
	}
	two := deltaInput(t, one, map[string]string{"OpportunityLineItem": stampLineItem("3"), "PricebookEntry": stampEntry("120")}, nil, nil)
	l := tt.runDelta(two, Options{}, 0)
	for _, object := range []string{"OpportunityLineItem", "PricebookEntry"} {
		if k, c, _ := tt.outcome(l, object, 1); k != "updated" || c != "" {
			t.Errorf("%s: %s %s", object, k, c)
		}
	}
}

// A restore brings its cascaded children back as a load write, and defers
// the roll-ups like any other load write.
func TestDeltaStampRestoredChildren(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deleteAccounts, "Contact": deleteChild + deleteA + "\n"})
	one := deltaInput(t, base, nil, map[string]string{"Account": deletedCSV(deleteA), "Contact": deletedCSV(deleteContact)}, nil)
	tt.runDelta(one, Options{}, 0)
	two := deltaInput(t, one, map[string]string{"Account": "Id,Name\n" + deleteA + ",Back\n"}, nil, nil)
	l := tt.runDelta(two, Options{}, 0)
	if k, _, _ := tt.outcome(l, "Account", 1); k != "restored" || tt.count("SELECT count(*) FROM public.contacts WHERE tenant_id=$1 AND id=$2", sfID(deleteContact)) != 1 {
		t.Fatal("Account or its Contact not restored", k)
	}
	three := deltaInput(t, two, map[string]string{"Contact": "Id,LastName,AccountId\n" + deleteContact + ",Changed," + deleteA + "\n"}, nil, nil)
	l = tt.runDelta(three, Options{}, 0)
	if k, c, _ := tt.outcome(l, "Contact", 1); k != "updated" || c != "" {
		t.Fatal(k, c)
	}
}

// A record deleted in SalesCompel after the load wrote it is a conflict,
// not a silent restore.
func TestDeltaStampRestoreConflict(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deleteAccounts})
	tt.deleteRecord("Account", sfID(deleteA))
	in := deltaInput(t, base, map[string]string{"Account": "Id,Name\n" + deleteA + ",Changed\n"}, nil, nil)
	l := tt.runDelta(in, Options{}, 4)
	if k, c, f := tt.outcome(l, "Account", 1); k != "skipped" || c != codeConflictKept || f != "IsDeleted" {
		t.Fatal(k, c, f)
	}
	if tt.count("SELECT count(*) FROM sc_bin.accounts WHERE tenant_id=$1 AND id=$2", sfID(deleteA)) != 1 {
		t.Fatal("kept deletion was restored")
	}
	l = tt.runDelta(in, Options{OnConflict: "overwrite"}, 0)
	if k, c, _ := tt.outcome(l, "Account", 1); k != "restored" || c != codeConflictOverwritten ||
		tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND id=$2 AND name='Changed'", sfID(deleteA)) != 1 {
		t.Fatal(k, c)
	}
}

// A record created in SalesCompel under a parent the delta deletes holds the
// parent like a kept child does.
func TestDeltaStampLocalChildHoldsDelete(t *testing.T) {
	testLocalChildDelete(t, false)
}

func TestDeltaCascadeLocalAfterParentUpdate(t *testing.T) {
	testLocalChildDelete(t, true)
}

func testLocalChildDelete(t *testing.T, updateParent bool) {
	t.Helper()
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deleteAccounts})
	var local string
	tt.writeAsUser(func(ops *records.Tx) (err error) {
		local, err = ops.Create(tt.ctx, "Contact", map[string]any{"LastName": "Local", "AccountId": sfID(deleteA)})
		return err
	})
	if updateParent {
		base = deltaInput(t, base, chainData("Updated"), nil, nil)
		l := tt.runDelta(base, Options{}, 0)
		if k, c, _ := tt.outcome(l, "Account", 1); k != "updated" || c != "" {
			t.Fatal("expected parent update", k, c)
		}
	}
	in := deltaInput(t, base, nil, map[string]string{"Account": deletedCSV(deleteA)}, nil)
	l := tt.runDelta(in, Options{}, 4)
	if k, c, f := tt.outcome(l, "Account", -1); k != "skipped" || c != codeConflictKept || f != "IsDeleted,Contact:1" {
		t.Fatal(k, c, f)
	}
	if tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND id=$2", sfID(deleteA)) != 1 ||
		tt.count("SELECT count(*) FROM public.contacts WHERE tenant_id=$1 AND id=$2", local) != 1 {
		t.Fatal("parent or local child went to the bin")
	}
	l = tt.runDelta(in, Options{OnConflict: "overwrite"}, 0)
	if k, c, f := tt.outcome(l, "Account", -1); k != "deleted" || c != codeConflictOverwritten || f != "IsDeleted,Contact:1" {
		t.Fatal(k, c, f)
	}
	if tt.count("SELECT count(*) FROM sc_bin.accounts WHERE tenant_id=$1 AND id=$2", sfID(deleteA)) != 1 ||
		tt.count("SELECT count(*) FROM sc_bin.contacts WHERE tenant_id=$1 AND id=$2 AND delete_root=$3", local, sfID(deleteA)) != 1 {
		t.Fatal("overwrite did not delete the local child with its parent")
	}
}

// Recreating a purged person account generates an unmapped Contact after
// the Account's first load, but inside the first delta's run.
func TestDeltaCascadeGeneratedChild(t *testing.T) {
	tt := newDeltaPersonTenant(t)
	const account = "001000000000Ac1"
	data := map[string]string{"Account": personAccountsCSV}
	base := tt.loadedBase(data)
	tt.deleteRecord("Account", sfID(account))
	tt.exec("DELETE FROM sc_bin.contacts WHERE tenant_id=$1", tt.tenant)
	tt.exec("DELETE FROM sc_bin.accounts WHERE tenant_id=$1", tt.tenant)
	one := deltaInput(t, base, data, nil, nil)
	tt.runDelta(one, Options{}, 0)
	if tt.count(`SELECT count(*) FROM public.contacts c JOIN sc_load.id_map p
		ON p.tenant_id=c.tenant_id AND p.target_id=c.account_id
		WHERE c.tenant_id=$1 AND c.created_date>p.loaded_at
		AND NOT EXISTS(SELECT FROM sc_load.id_map m WHERE m.tenant_id=c.tenant_id AND m.target_id=c.id)`) != 1 {
		t.Fatal("expected a new unmapped person contact")
	}
	two := deltaInput(t, one, nil, map[string]string{"Account": deletedCSV(account)}, nil)
	l := tt.runDelta(two, Options{}, 0)
	if k, c, f := tt.outcome(l, "Account", -1); k != "deleted" || c != "" || f != "" {
		t.Fatal(k, c, f)
	}
	if tt.count("SELECT count(*) FROM sc_bin.contacts WHERE tenant_id=$1 AND delete_root=$2", sfID(account)) != 1 {
		t.Fatal("generated contact did not cascade")
	}
}

// Salesforce's own audit stamps never make a SalesCompel edit a conflict.
func TestDeltaStampAuditFieldsIgnored(t *testing.T) {
	tt := newTestTenant(t)
	header := "Id,Name,Phone,LastModifiedDate\n"
	base := tt.loadedBase(map[string]string{"Account": header + deleteA + ",Old,1,2025-01-01T00:00:00Z\n" + deleteB + ",Old,1,2025-01-01T00:00:00Z\n"})
	tt.editAccount(sfID(deleteA), "New")
	tt.editAccount(sfID(deleteB), "Local")
	in := deltaInput(t, base, map[string]string{"Account": header + deleteA + ",New,1,2025-06-01T00:00:00Z\n" + deleteB + ",New,2,2025-06-01T00:00:00Z\n"}, nil, nil)
	l := tt.runDelta(in, Options{}, 4)
	if k, c, _ := tt.outcome(l, "Account", 1); k != "updated" || c != "" ||
		tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND id=$2 AND last_modified_date='2025-06-01T00:00:00Z'", sfID(deleteA)) != 1 {
		t.Fatal("matching edit:", k, c)
	}
	if k, c, f := tt.outcome(l, "Account", 2); k != "skipped" || c != codeConflictKept || f != "Name,Phone" {
		t.Fatal("conflict:", k, c, f)
	}
}
