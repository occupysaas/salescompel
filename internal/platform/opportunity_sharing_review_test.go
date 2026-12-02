package platform

import (
	"context"
	"testing"
)

func TestOpportunityContactRoleRequestedLookupErrors(t *testing.T) {
	f := newWriteFixture(t)
	peer := sharingUser(t, f, "opp-lookup-peer", "Standard User")
	setOWD(t, f, "Opportunity", "None")
	allowed := sharedOpportunity(t, f, peer, "")
	hidden := sharedOpportunity(t, f, f.user, "")
	missing := "006000000000000AAA"
	c := mustCreate(t, f, peer, "Contact", map[string]any{"LastName": "C"})
	role := mustCreate(t, f, peer, "OpportunityContactRole", map[string]any{"OpportunityId": allowed, "ContactId": c})
	for _, move := range []bool{false, true} {
		var hiddenError string
		for _, parent := range []string{hidden, missing} {
			t.Run(map[bool]string{false: "create", true: "move"}[move]+"/"+parent, func(t *testing.T) {
				var e error
				if move {
					e = updateAs(t, f, peer, "OpportunityContactRole", role, map[string]any{"OpportunityId": parent})
				} else {
					_, e = createAs(t, f, peer, "OpportunityContactRole", map[string]any{"OpportunityId": parent, "ContactId": c})
				}
				if parent == hidden && e != nil {
					hiddenError = e.Error()
				}
				wantCode(t, "requested opportunity", e, "INVALID_CROSS_REFERENCE_KEY")
				if parent == missing && e.Error() != hiddenError {
					t.Fatalf("hidden %s != missing %v", hiddenError, e)
				}
			})
		}
	}
	// Existing hidden parents remain NOT_FOUND on update/delete.
	hiddenRole := mustCreate(t, f, f.user, "OpportunityContactRole", map[string]any{"OpportunityId": hidden, "ContactId": c})
	wantCode(t, "existing hidden parent update", updateAs(t, f, peer, "OpportunityContactRole", hiddenRole, map[string]any{"Role": "Decision Maker"}), "NOT_FOUND")
	wantCode(t, "existing hidden parent delete", deleteAs(t, f, peer, "OpportunityContactRole", hiddenRole), "NOT_FOUND")
	// A readable requested parent without Edit remains insufficient access.
	manualShare(t, f, "Opportunity", hidden, peer, "Read")
	_, e := createAs(t, f, peer, "OpportunityContactRole", map[string]any{"OpportunityId": hidden, "ContactId": c})
	wantCode(t, "requested read-only parent", e, "INSUFFICIENT_ACCESS_OR_READONLY")
}

func TestOpportunityAccountShareConflictPreservesOmittedLevel(t *testing.T) {
	f := newWriteFixture(t)
	peer := sharingUser(t, f, "opp-conflict-peer", "Standard User")
	setOWD(t, f, "Account", "None")
	setOWD(t, f, "Contact", "None")
	setOWD(t, f, "Opportunity", "None")
	opp := sharedOpportunity(t, f, f.user, f.account)
	data := map[string]any{"AccountId": f.account, "UserOrGroupId": peer, "AccountAccessLevel": "Read", "ContactAccessLevel": "Read", "OpportunityAccessLevel": "Edit"}
	id := mustCreate(t, f, f.user, "AccountShare", data)
	delete(data, "OpportunityAccessLevel")
	delete(data, "ContactAccessLevel")
	again := mustCreate(t, f, f.user, "AccountShare", data)
	if again != id {
		t.Fatal("duplicate created a different share", id, again)
	}
	var level, contact string
	if e := f.s.pool.QueryRow(context.Background(), "SELECT opportunity_access_level,contact_access_level FROM sc_sharing.shares WHERE tenant_id=$1 AND id=$2", f.tenant, id).Scan(&level, &contact); e != nil || level != "Edit" || contact != "Read" {
		t.Fatalf("stored %q/%q: %v", level, contact, e)
	}
	opportunityEdit(t, f, peer, opp, true)
	data["OpportunityAccessLevel"] = "None"
	mustCreate(t, f, f.user, "AccountShare", data)
	opportunityVisible(t, f, peer, opp, false)
	// A genuinely new row still defaults to None.
	other := sharingUser(t, f, "opp-conflict-new", "Standard User")
	data["UserOrGroupId"] = other
	delete(data, "OpportunityAccessLevel")
	fresh := mustCreate(t, f, f.user, "AccountShare", data)
	if e := f.s.pool.QueryRow(context.Background(), "SELECT opportunity_access_level FROM sc_sharing.shares WHERE tenant_id=$1 AND id=$2", f.tenant, fresh).Scan(&level); e != nil || level != "None" {
		t.Fatalf("new row %q: %v", level, e)
	}
}

func TestOpportunityContactRoleDefaultRefusalMessage(t *testing.T) {
	f := newWriteFixture(t)
	e := f.s.SetDefaultAccess(context.Background(), f.tenant, "OpportunityContactRole", "None")
	if e == nil || e.Error() != "OpportunityContactRole is controlled by its parent and is always ControlledByParent" {
		t.Fatal(e)
	}
}

// D38-08 records this candidate composition as assumed, pending a trial.
func TestOpportunityImplicitAccountReadOpensControlledContacts(t *testing.T) {
	f := newWriteFixture(t)
	peer := sharingUser(t, f, "opp-implicit-contact", "Standard User")
	setOWD(t, f, "Account", "None")
	setOWD(t, f, "Opportunity", "None")
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Controlled", "AccountId": f.account})
	q := "SELECT Id FROM Contact WHERE Id = '" + contact + "'"
	if r := queryAs(t, f, peer, q); r.TotalSize != 0 {
		t.Fatal(r)
	}
	sharedOpportunity(t, f, peer, f.account)
	if r := queryAs(t, f, peer, q); r.TotalSize != 1 {
		t.Fatal("controlled contacts did not follow implicit Account Read", r)
	}
}
