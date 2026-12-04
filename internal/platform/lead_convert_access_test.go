package platform

import (
	"context"
	"fmt"
	"testing"

	"salescompel/internal/records"
)

// convertState is everything a conversion can write in the tenant.
func convertState(t *testing.T, f writeFixture) string {
	t.Helper()
	var out string
	if e := f.s.pool.QueryRow(context.Background(), `SELECT jsonb_build_array(
 (SELECT jsonb_agg(to_jsonb(r) ORDER BY id) FROM accounts r WHERE tenant_id=$1),(SELECT jsonb_agg(to_jsonb(r) ORDER BY id) FROM contacts r WHERE tenant_id=$1),
 (SELECT jsonb_agg(to_jsonb(r) ORDER BY id) FROM opportunities r WHERE tenant_id=$1),(SELECT jsonb_agg(to_jsonb(r) ORDER BY id) FROM opportunity_history r WHERE tenant_id=$1),
 (SELECT jsonb_agg(to_jsonb(r) ORDER BY id) FROM opportunity_contact_roles r WHERE tenant_id=$1),(SELECT jsonb_agg(to_jsonb(r) ORDER BY id) FROM leads r WHERE tenant_id=$1),
 (SELECT jsonb_agg(to_jsonb(r) ORDER BY record_id,field_id) FROM sc_search.field_terms r WHERE tenant_id=$1))::text`, f.tenant).Scan(&out); e != nil {
		t.Fatal(e)
	}
	return out
}

func privateDefaults(t *testing.T, f writeFixture) {
	t.Helper()
	setOWD(t, f, "Contact", "ControlledByParent")
	for _, object := range []string{"Account", "Opportunity"} {
		setOWD(t, f, object, "None")
	}
}

// The new records belong to the lead's owner, whose privacy hides them from
// the caller. The caller can still link them, but only those.
func TestConvertLeadOfAnotherOwnerUnderPrivateDefaults(t *testing.T) {
	f := newWriteFixture(t)
	owner, caller := sharingUser(t, f, "lead-owner", "Standard User"), sharingUser(t, f, "converter", "Standard User")
	privateDefaults(t, f)
	lead := leadOwnedBy(t, f, owner)
	out := mustConvert(t, f, caller, records.LeadConvert{LeadID: lead})
	for object, id := range map[string]string{"Account": out.AccountID, "Contact": out.ContactID, "Opportunity": out.OpportunityID} {
		for user, want := range map[string]int{owner: 1, caller: 0} {
			if got := queryAs(t, f, user, "SELECT Id FROM "+object+" WHERE Id = '"+id+"'").TotalSize; got != want {
				t.Errorf("%s visible to %s: %d, want %d", object, user, got, want)
			}
		}
	}
	// The exception ends with the conversion.
	_, e := createAs(t, f, caller, "Contact", map[string]any{"LastName": "Later", "AccountId": out.AccountID})
	wantCode(t, "link after the conversion", e, "INVALID_CROSS_REFERENCE_KEY")

	// A hidden record the caller names answers like an unknown one.
	lead = leadOwnedBy(t, f, owner)
	_, hidden := convertAs(f, caller, records.LeadConvert{LeadID: lead, AccountID: out.AccountID})
	_, unknown := convertAs(f, caller, records.LeadConvert{LeadID: lead, AccountID: "001000000000001AAA"})
	wantCode(t, "hidden account", hidden, "INVALID_CROSS_REFERENCE_KEY")
	if fmt.Sprint(hidden) != fmt.Sprint(unknown) {
		t.Errorf("hidden and unknown differ: %v / %v", hidden, unknown)
	}
	// The same for a contact and an opportunity under an account the caller owns.
	mine := mustCreate(t, f, caller, "Account", map[string]any{"Name": "Mine"})
	if e := f.s.SetDefaultAccess(context.Background(), f.tenant, "Contact", "None"); e != nil {
		t.Fatal(e)
	}
	before := convertState(t, f)
	for _, in := range []records.LeadConvert{
		{AccountID: mine, ContactID: out.ContactID}, {AccountID: mine, ContactID: "003000000000001AAA"},
		{AccountID: mine, OpportunityID: out.OpportunityID}, {AccountID: mine, OpportunityID: "006000000000001AAA"},
	} {
		in.LeadID = lead
		_, e = convertAs(f, caller, in)
		wantCode(t, "hidden or unknown record", e, "INVALID_CROSS_REFERENCE_KEY")
	}
	if after := convertState(t, f); after != before {
		t.Error("refused conversions changed records")
	}
}

// An existing opportunity with a new contact, where only the contact is
// covered by the exception.
func TestConvertLeadIntoOwnOpportunityForAnotherOwner(t *testing.T) {
	f := newWriteFixture(t)
	owner, caller := sharingUser(t, f, "lead-owner", "Standard User"), sharingUser(t, f, "converter", "Standard User")
	privateDefaults(t, f)
	account := mustCreate(t, f, caller, "Account", map[string]any{"Name": "Mine"})
	data := opportunityData()
	data["AccountId"] = account
	opportunity := mustCreate(t, f, caller, "Opportunity", data)
	out := mustConvert(t, f, caller, records.LeadConvert{LeadID: leadOwnedBy(t, f, owner), AccountID: account, OpportunityID: opportunity})
	if row := storedJSON(t, f, "contacts", out.ContactID); row["owner_id"] != owner || row["account_id"] != account {
		t.Fatal(row)
	}
	// Read access to the opportunity is not enough.
	setOWD(t, f, "Opportunity", "Read")
	data["OwnerId"] = owner
	readable := mustCreate(t, f, f.user, "Opportunity", data)
	_, e := convertAs(f, caller, records.LeadConvert{LeadID: leadOwnedBy(t, f, owner), AccountID: account, OpportunityID: readable})
	wantCode(t, "opportunity with Read", e, "INSUFFICIENT_ACCESS_OR_READONLY")
}

func TestConvertLeadLeadAccess(t *testing.T) {
	f := newWriteFixture(t)
	owner, caller := sharingUser(t, f, "lead-owner", "Standard User"), sharingUser(t, f, "converter", "Standard User")
	lead := leadOwnedBy(t, f, owner)
	for access, code := range map[string]string{"None": "NOT_FOUND", "Read": "INSUFFICIENT_ACCESS_OR_READONLY"} {
		setOWD(t, f, "Lead", access)
		_, e := convertAs(f, caller, records.LeadConvert{LeadID: lead})
		wantCode(t, access, e, code)
	}
	// Another tenant's lead is unknown.
	g := newWriteFixture(t)
	_, e := convertAs(g, g.user, records.LeadConvert{LeadID: lead})
	wantCode(t, "other tenant", e, "NOT_FOUND")
	if row := storedJSON(t, f, "leads", lead); row["is_converted"] != false {
		t.Fatal(row)
	}
	// So are its accounts, contacts, opportunities and users.
	setOWD(t, f, "Lead", "ReadEditTransfer")
	foreign := mustConvert(t, f, f.user, records.LeadConvert{LeadID: lead})
	mine := mustCreate(t, g, g.user, "Lead", leadData())
	before := convertState(t, g)
	for what, in := range map[string]records.LeadConvert{
		"account": {AccountID: foreign.AccountID}, "contact": {AccountID: g.account, ContactID: foreign.ContactID},
		"opportunity": {AccountID: g.account, OpportunityID: foreign.OpportunityID}, "owner": {OwnerID: f.user},
	} {
		in.LeadID = mine
		_, e := convertAs(g, g.user, in)
		wantCode(t, "other tenant's "+what, e, "INVALID_CROSS_REFERENCE_KEY")
	}
	if after := convertState(t, g); after != before {
		t.Fatal("refused conversions changed records")
	}
}

// Each required permission is needed, and nothing beyond them: no field
// grants, and none on OpportunityContactRole.
func TestConvertLeadPermissions(t *testing.T) {
	f := newWriteFixture(t)
	user := sharingUser(t, f, "limited", "Minimum Access")
	set := f.created("PermissionSet", `{"Name":"Convert_Only","Label":"Convert only","PermissionsConvertLeads":true}`)
	grants := map[string]string{"Lead": f.created("ObjectPermissions", `{"ParentId":"`+set+`","SobjectType":"Lead","PermissionsRead":true,"PermissionsEdit":true}`)}
	for _, object := range []string{"Account", "Contact", "Opportunity"} {
		grants[object] = f.created("ObjectPermissions", `{"ParentId":"`+set+`","SobjectType":"`+object+`","PermissionsRead":true,"PermissionsCreate":true,"PermissionsEdit":true}`)
	}
	f.created("PermissionSetAssignment", `{"AssigneeId":"`+user+`","PermissionSetId":"`+set+`"}`)
	patch := func(path, body string) {
		t.Helper()
		if code, out := f.do("PATCH", path, body, false); code != 204 {
			t.Fatal(path, code, out)
		}
	}
	lead := mustCreate(t, f, f.user, "Lead", fullLead())
	before := convertState(t, f)
	refused := func(what string, in records.LeadConvert) {
		t.Helper()
		in.LeadID = lead
		_, e := convertAs(f, user, in)
		wantCode(t, what, e, "INSUFFICIENT_ACCESS_OR_READONLY")
	}
	patch("sobjects/PermissionSet/"+set, `{"PermissionsConvertLeads":false}`)
	refused("without Convert Leads", records.LeadConvert{})
	patch("sobjects/PermissionSet/"+set, `{"PermissionsConvertLeads":true}`)
	patch("sobjects/ObjectPermissions/"+grants["Lead"], `{"PermissionsEdit":false}`)
	refused("without Edit on Lead", records.LeadConvert{})
	patch("sobjects/ObjectPermissions/"+grants["Lead"], `{"PermissionsEdit":true}`)
	for _, object := range []string{"Account", "Contact", "Opportunity"} {
		for _, permission := range []string{"PermissionsCreate", "PermissionsEdit"} {
			patch("sobjects/ObjectPermissions/"+grants[object], `{"`+permission+`":false}`)
			refused("without "+permission+" on "+object, records.LeadConvert{})
			patch("sobjects/ObjectPermissions/"+grants[object], `{"`+permission+`":true}`)
		}
	}
	if after := convertState(t, f); after != before {
		t.Fatal("refused conversions changed records")
	}
	// Without Opportunity permissions an account and a contact still work.
	patch("sobjects/ObjectPermissions/"+grants["Opportunity"], `{"PermissionsCreate":false,"PermissionsEdit":false}`)
	mustConvert(t, f, user, records.LeadConvert{LeadID: mustCreate(t, f, f.user, "Lead", leadData()), DoNotCreateOpportunity: true})
	patch("sobjects/ObjectPermissions/"+grants["Opportunity"], `{"PermissionsCreate":true,"PermissionsEdit":true}`)

	out := mustConvert(t, f, user, records.LeadConvert{LeadID: lead})
	wantStored(t, "contact", storedJSON(t, f, "contacts", out.ContactID), map[string]any{"last_name": "Prospect", "account_id": out.AccountID, "email": nil, "phone": nil})
	wantStored(t, "opportunity", storedJSON(t, f, "opportunities", out.OpportunityID), map[string]any{"name": "Acme", "account_id": out.AccountID, "lead_source": nil})
	var roles int
	if e := f.s.pool.QueryRow(context.Background(), "SELECT count(*) FROM opportunity_contact_roles WHERE tenant_id=$1 AND opportunity_id=$2 AND contact_id=$3", f.tenant, out.OpportunityID, out.ContactID).Scan(&roles); e != nil || roles != 1 {
		t.Fatal("contact role:", roles, e)
	}
}

func TestConvertLeadOwners(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	owner, other := sharingUser(t, f, "lead-owner", "Standard User"), sharingUser(t, f, "new-owner", "Standard User")
	out := mustConvert(t, f, f.user, records.LeadConvert{LeadID: leadOwnedBy(t, f, owner), OwnerID: other[:15]})
	for table, id := range map[string]string{"accounts": out.AccountID, "contacts": out.ContactID, "opportunities": out.OpportunityID} {
		if row := storedJSON(t, f, table, id); row["owner_id"] != other {
			t.Error(table, row["owner_id"])
		}
	}
	// An inactive lead owner is refused; naming an owner solves it.
	lead := leadOwnedBy(t, f, owner)
	if code, body := f.do("PATCH", "sobjects/User/"+owner, `{"IsActive":false}`, false); code != 204 {
		t.Fatal(code, body)
	}
	_, e := convertAs(f, f.user, records.LeadConvert{LeadID: lead})
	wantCode(t, "inactive owner", e, "INVALID_CROSS_REFERENCE_KEY")
	mustConvert(t, f, f.user, records.LeadConvert{LeadID: lead, OwnerID: other})
	// A lead without an owner falls back to the running user.
	lead = mustCreate(t, f, f.user, "Lead", leadData())
	if _, e := f.s.pool.Exec(ctx, "UPDATE leads SET owner_id=NULL WHERE tenant_id=$1 AND id=$2", f.tenant, lead); e != nil {
		t.Fatal(e)
	}
	out = mustConvert(t, f, f.user, records.LeadConvert{LeadID: lead})
	if row := storedJSON(t, f, "accounts", out.AccountID); row["owner_id"] != f.user {
		t.Fatal(row["owner_id"])
	}
}

// A provisioned token has no user row of its own, so the records it creates
// never belong to it.
func TestConvertLeadWithProvisionedToken(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	owner := sharingUser(t, f, "lead-owner", "Standard User")
	privateDefaults(t, f)
	service := Principal{Tenant: f.tenant, User: "service-" + f.tenant, Role: "restricted"}
	if e := f.s.Provision(ctx, "convert-"+f.tenant, service); e != nil {
		t.Fatal(e)
	}
	out, e := f.s.ConvertLead(ctx, service, records.LeadConvert{LeadID: leadOwnedBy(t, f, owner), ConvertedStatus: "Qualified"}, convertNow)
	if e != nil {
		t.Fatal(e)
	}
	if row := storedJSON(t, f, "contacts", out.ContactID); row["owner_id"] != owner || row["account_id"] != out.AccountID {
		t.Fatal(row)
	}
}
