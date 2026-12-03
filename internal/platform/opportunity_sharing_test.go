package platform

import (
	"context"
	"fmt"
	"testing"
)

func sharedOpportunity(t *testing.T, f writeFixture, owner, account string) string {
	t.Helper()
	d := opportunityData()
	if account != "" {
		d["AccountId"] = account
	}
	d["OwnerId"] = owner
	return mustCreate(t, f, f.user, "Opportunity", d)
}
func opportunityVisible(t *testing.T, f writeFixture, user, id string, want bool) {
	t.Helper()
	if got := queryAs(t, f, user, "SELECT Id FROM Opportunity WHERE Id = '"+id+"'").TotalSize == 1; got != want {
		t.Fatalf("visible=%v want %v", got, want)
	}
	err := tryAs(t, f, user, func(s *Store, p Principal) error {
		_, e := s.recordTx(p).Read(context.Background(), "Opportunity", id)
		return e
	})
	if (err == nil) != want {
		t.Fatalf("REST read: %v want visible %v", err, want)
	}
}
func opportunityEdit(t *testing.T, f writeFixture, user, id string, want bool) {
	t.Helper()
	e := updateAs(t, f, user, "Opportunity", id, map[string]any{"StageName": "Qualification"})
	if want {
		if e != nil {
			t.Fatal(e)
		}
	} else {
		wantCode(t, "edit", e, "INSUFFICIENT_ACCESS_OR_READONLY")
	}
}
func TestOpportunityPrivateOwnerAndHierarchy(t *testing.T) {
	f := newWriteFixture(t)
	_, mid, rep, peer := hierarchy(t, f)
	setOWD(t, f, "Opportunity", "None")
	id := sharedOpportunity(t, f, rep, f.account)
	for _, u := range []string{rep, mid} {
		opportunityVisible(t, f, u, id, true)
		opportunityEdit(t, f, u, id, true)
	}
	opportunityVisible(t, f, peer, id, false)
	r := queryAs(t, f, peer, "SELECT (SELECT Id FROM Opportunities) FROM Account WHERE Id = '"+f.account+"'")
	if sub, _ := r.Records[0]["Opportunities"].(map[string]any); sub != nil && fmt.Sprint(sub["totalSize"]) != "0" {
		t.Fatal(r)
	}
	r = queryAs(t, f, peer, "SELECT COUNT() FROM Opportunity")
	if r.TotalSize != 0 {
		t.Fatal(r)
	}
	for _, q := range []string{
		"SELECT Id FROM Account WHERE Id IN (SELECT AccountId FROM Opportunity)",
		"SELECT Id FROM Opportunity WHERE Account.Name != null",
	} {
		if r = queryAs(t, f, peer, q); r.TotalSize != 0 {
			t.Fatal(q, r)
		}
	}
}
func TestOpportunityAccountOwnerRoleLevel(t *testing.T) {
	f := newWriteFixture(t)
	a := sharingUser(t, f, "oa", "Standard User")
	b := sharingUser(t, f, "ob", "Standard User")
	role := f.created("UserRole", `{"Name":"Owner role","DeveloperName":"OwnerRole","OpportunityAccessForAccountOwner":"Edit"}`)
	f.do("PATCH", "sobjects/User/"+a, `{"UserRoleId":"`+role+`"}`, false)
	setOWD(t, f, "Opportunity", "None")
	account := mustCreate(t, f, a, "Account", map[string]any{"Name": "Parent"})
	id := sharedOpportunity(t, f, b, account)
	for _, level := range []string{"Edit", "Read", "None"} {
		f.do("PATCH", "sobjects/UserRole/"+role, `{"OpportunityAccessForAccountOwner":"`+level+`"}`, false)
		opportunityVisible(t, f, a, id, level != "None")
		if level != "None" {
			opportunityEdit(t, f, a, id, level == "Edit")
		}
	}
}
func TestOpportunityAccountShareLevel(t *testing.T) {
	f := newWriteFixture(t)
	reader := sharingUser(t, f, "share-reader", "Standard User")
	setOWD(t, f, "Account", "None")
	setOWD(t, f, "Opportunity", "None")
	id := sharedOpportunity(t, f, f.user, f.account)
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "C", "AccountId": f.account})
	share := mustCreate(t, f, f.user, "AccountShare", map[string]any{"AccountId": f.account, "UserOrGroupId": reader, "AccountAccessLevel": "Read", "OpportunityAccessLevel": "Read"})
	opportunityVisible(t, f, reader, id, true)
	opportunityEdit(t, f, reader, id, false)
	if r := queryAs(t, f, reader, "SELECT Id FROM OpportunityHistory WHERE OpportunityId = '"+id+"'"); r.TotalSize != 1 {
		t.Fatal(r)
	}
	_, e := createAs(t, f, reader, "OpportunityContactRole", map[string]any{"OpportunityId": id, "ContactId": contact})
	wantCode(t, "create with read", e, "INSUFFICIENT_ACCESS_OR_READONLY")
	if e = updateAs(t, f, f.user, "AccountShare", share, map[string]any{"OpportunityAccessLevel": "None"}); e != nil {
		t.Fatal(e)
	}
	opportunityVisible(t, f, reader, id, false)
}
func TestOpportunityOwnerRuleLevel(t *testing.T) {
	f := newWriteFixture(t)
	reader := sharingUser(t, f, "rule-reader-opp", "Standard User")
	source := f.created("Group", `{"Name":"Source","DeveloperName":"Source"}`)
	target := f.created("Group", `{"Name":"Target","DeveloperName":"Target"}`)
	f.created("GroupMember", `{"GroupId":"`+source+`","UserOrGroupId":"`+f.user+`"}`)
	f.created("GroupMember", `{"GroupId":"`+target+`","UserOrGroupId":"`+reader+`"}`)
	setOWD(t, f, "Account", "None")
	setOWD(t, f, "Opportunity", "None")
	id := sharedOpportunity(t, f, f.user, f.account)
	rule, e := f.s.AddSharingRule(context.Background(), f.tenant, SharingRule{Object: "Account", Name: "Legacy", Source: source, Target: target, Access: "Read"})
	if e != nil {
		t.Fatal(e)
	}
	opportunityVisible(t, f, reader, id, false)
	if e = f.s.RemoveSharingRule(context.Background(), f.tenant, rule); e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.AddSharingRule(context.Background(), f.tenant, SharingRule{Object: "Account", Name: "Edit children", Source: source, Target: target, Access: "Read", OpportunityAccess: "Edit"}); e != nil {
		t.Fatal(e)
	}
	opportunityVisible(t, f, reader, id, true)
	opportunityEdit(t, f, reader, id, true)
	wantCode(t, "delete through account rule", deleteAs(t, f, reader, "Opportunity", id), "INSUFFICIENT_ACCESS_OR_READONLY")
}
func TestOpportunityNullShareLevel(t *testing.T) {
	f := newWriteFixture(t)
	reader := sharingUser(t, f, "null-reader", "Standard User")
	setOWD(t, f, "Account", "None")
	setOWD(t, f, "Opportunity", "None")
	id := sharedOpportunity(t, f, f.user, f.account)
	share := mustCreate(t, f, f.user, "AccountShare", map[string]any{"AccountId": f.account, "UserOrGroupId": reader, "AccountAccessLevel": "Read", "OpportunityAccessLevel": "None"})
	var level *string
	if e := f.s.pool.QueryRow(context.Background(), "SELECT opportunity_access_level FROM sc_sharing.shares WHERE tenant_id=$1 AND id=$2", f.tenant, share).Scan(&level); e != nil || level == nil || *level != "None" {
		t.Fatalf("stored level %v %v", level, e)
	}
	if _, e := f.s.pool.Exec(context.Background(), "UPDATE sc_sharing.shares SET opportunity_access_level=NULL WHERE tenant_id=$1 AND id=$2", f.tenant, share); e != nil {
		t.Fatal(e)
	}
	opportunityVisible(t, f, reader, id, false)
}
func TestOpportunityImplicitAccountRead(t *testing.T) {
	f := newWriteFixture(t)
	owner := sharingUser(t, f, "implicit-opp", "Standard User")
	setOWD(t, f, "Account", "None")
	setOWD(t, f, "Opportunity", "None")
	sharedOpportunity(t, f, owner, f.account)
	if r := queryAs(t, f, owner, "SELECT Id FROM Account WHERE Id = '"+f.account+"'"); r.TotalSize != 1 {
		t.Fatal(r)
	}
	wantCode(t, "implicit edit", updateAs(t, f, owner, "Account", f.account, map[string]any{"Name": "X"}), "INSUFFICIENT_ACCESS_OR_READONLY")
}
func TestOpportunityShareObject(t *testing.T) {
	f := newWriteFixture(t)
	reader := sharingUser(t, f, "manual-opp", "Standard User")
	setOWD(t, f, "Opportunity", "None")
	id := sharedOpportunity(t, f, f.user, "")
	share := mustCreate(t, f, f.user, "OpportunityShare", map[string]any{"OpportunityId": id, "UserOrGroupId": reader, "OpportunityAccessLevel": "Read"})
	opportunityVisible(t, f, reader, id, true)
	opportunityEdit(t, f, reader, id, false)
	if e := updateAs(t, f, f.user, "OpportunityShare", share, map[string]any{"OpportunityAccessLevel": "Edit"}); e != nil {
		t.Fatal(e)
	}
	opportunityEdit(t, f, reader, id, true)
	if e := deleteAs(t, f, f.user, "OpportunityShare", share); e != nil {
		t.Fatal(e)
	}
	opportunityVisible(t, f, reader, id, false)
	setOWD(t, f, "Opportunity", "Edit")
	code, _ := f.do("GET", "sobjects/OpportunityShare/describe", "", false)
	if code != 404 {
		t.Fatal(code)
	}
}
func TestOpportunityChildrenFollowParent(t *testing.T) {
	f := newWriteFixture(t)
	reader := sharingUser(t, f, "children-opp", "Standard User")
	setOWD(t, f, "Opportunity", "None")
	id := sharedOpportunity(t, f, f.user, "")
	c := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "C"})
	cr := mustCreate(t, f, f.user, "OpportunityContactRole", map[string]any{"OpportunityId": id, "ContactId": c})
	hist := queryAs(t, f, f.user, "SELECT Id FROM OpportunityHistory WHERE OpportunityId = '"+id+"'").Records[0]["Id"].(string)
	for _, visible := range []bool{false, true} {
		if visible {
			mustCreate(t, f, f.user, "OpportunityShare", map[string]any{"OpportunityId": id, "UserOrGroupId": reader, "OpportunityAccessLevel": "Read"})
		}
		for obj, child := range map[string]string{"OpportunityHistory": hist, "OpportunityContactRole": cr} {
			if r := queryAs(t, f, reader, "SELECT Id FROM "+obj+" WHERE Id = '"+child+"'"); (r.TotalSize == 1) != visible {
				t.Fatal(obj, r)
			}
			e := tryAs(t, f, reader, func(s *Store, p Principal) error {
				_, e := s.recordTx(p).Read(context.Background(), obj, child)
				return e
			})
			if (e == nil) != visible {
				t.Fatal(obj, e)
			}
		}
	}
	for _, op := range []string{"update", "delete"} {
		var e error
		if op == "update" {
			e = updateAs(t, f, reader, "OpportunityContactRole", cr, map[string]any{"IsPrimary": true})
		} else {
			e = deleteAs(t, f, reader, "OpportunityContactRole", cr)
		}
		wantCode(t, op+" read-only parent", e, "INSUFFICIENT_ACCESS_OR_READONLY")
	}
}
func TestOpportunityContactRoleNeedsContactRead(t *testing.T) {
	f := newWriteFixture(t)
	reader := sharingUser(t, f, "contact-reader-opp", "Standard User")
	setOWD(t, f, "Contact", "None")
	id := sharedOpportunity(t, f, reader, "")
	c := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Hidden"})
	cr := mustCreate(t, f, f.user, "OpportunityContactRole", map[string]any{"OpportunityId": id, "ContactId": c})
	_, e := createAs(t, f, reader, "OpportunityContactRole", map[string]any{"OpportunityId": id, "ContactId": c})
	wantCode(t, "hidden contact", e, "INVALID_CROSS_REFERENCE_KEY")
	_, missing := createAs(t, f, reader, "OpportunityContactRole", map[string]any{"OpportunityId": id, "ContactId": "003000000000000AAA"})
	if missing == nil || e.Error() != missing.Error() {
		t.Fatalf("hidden %v != missing %v", e, missing)
	}
	e = updateAs(t, f, reader, "OpportunityContactRole", cr, map[string]any{"IsPrimary": true})
	wantCode(t, "update hidden contact", e, "INVALID_CROSS_REFERENCE_KEY")
	wantCode(t, "delete hidden contact", deleteAs(t, f, reader, "OpportunityContactRole", cr), "INVALID_CROSS_REFERENCE_KEY")
}
func TestOpportunityDefaultOWD(t *testing.T) {
	f := newWriteFixture(t)
	if e := as(t, f, f.user, func(s *Store, p Principal) error {
		o, _ := p.Catalog.Object("Opportunity")
		if p.Sharing.Access(o) != "Edit" {
			t.Fatal("D38-04")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if e := f.s.SetDefaultAccess(context.Background(), f.tenant, "Opportunity", "ControlledByParent"); e == nil {
		t.Fatal("accepted ControlledByParent")
	}
}

func TestOpportunityReadOWDAndNoRole(t *testing.T) {
	f := newWriteFixture(t)
	a := sharingUser(t, f, "no-role-opp", "Standard User")
	account := mustCreate(t, f, a, "Account", map[string]any{"Name": "No role"})
	id := sharedOpportunity(t, f, f.user, account)
	setOWD(t, f, "Opportunity", "None")
	opportunityVisible(t, f, a, id, true)
	opportunityEdit(t, f, a, id, false)
	setOWD(t, f, "Opportunity", "Read")
	peer := sharingUser(t, f, "read-owd-opp", "Standard User")
	opportunityVisible(t, f, peer, id, true)
	opportunityEdit(t, f, peer, id, false)
}
