package platform

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

const lineItemID = "00k000000000001AAA"

// storedLine writes a product, its standard price and one line directly, so
// that these tests depend on the access rules alone.
func storedLine(t *testing.T, f writeFixture, opportunity string) {
	t.Helper()
	for _, sql := range []string{
		"INSERT INTO products(tenant_id,id,name) VALUES($1,'01t000000000001AAA','Widget')",
		"INSERT INTO pricebook_entries(tenant_id,id,pricebook2_id,product2_id,name,unit_price,is_active) SELECT tenant_id,'01u000000000001AAA',id,'01t000000000001AAA','Widget',5,true FROM pricebooks WHERE tenant_id=$1 AND is_standard",
		"INSERT INTO opportunity_line_items(tenant_id,id,opportunity_id,pricebook_entry_id,product2_id,name,quantity,unit_price,total_price,total_exact) SELECT tenant_id,'" + lineItemID + "',id,'01u000000000001AAA','01t000000000001AAA','Secret deal Widget',2,5,10,10 FROM opportunities WHERE tenant_id=$1 AND id='" + opportunity + "'",
	} {
		if _, e := f.s.pool.Exec(context.Background(), sql, f.tenant); e != nil {
			t.Fatalf("%s: %v", sql, e)
		}
	}
}

// Every read path shows a line item exactly when it shows the opportunity.
func TestLineItemFollowsOpportunityOnReads(t *testing.T) {
	f := newWriteFixture(t)
	peer := f.newUser("line-peer", "Standard User")
	opportunity := sharedOpportunity(t, f, f.user, "")
	storedLine(t, f, opportunity)
	check := func(step string, visible bool) {
		t.Helper()
		for _, q := range []string{
			"SELECT Id FROM OpportunityLineItem",
			"SELECT Id FROM PricebookEntry WHERE Id IN (SELECT PricebookEntryId FROM OpportunityLineItem)",
			"SELECT Id FROM OpportunityLineItem WHERE Opportunity.Name != null",
		} {
			if got := queryAs(t, f, peer.user, q).TotalSize; (got == 1) != visible || got > 1 {
				t.Errorf("%s: %s: %d rows", step, q, got)
			}
		}
		raw, e := json.Marshal(queryAs(t, f, peer.user, "SELECT COUNT(Id) n, SUM(TotalPrice) s FROM OpportunityLineItem"))
		if e != nil || strings.Contains(string(raw), `"n":1`) != visible {
			t.Errorf("%s: aggregate: %s (%v)", step, raw, e)
		}
		raw, e = json.Marshal(queryAs(t, f, peer.user, "SELECT Id, (SELECT Id FROM OpportunityLineItems) FROM Product2"))
		if e != nil || strings.Contains(string(raw), lineItemID) != visible {
			t.Errorf("%s: subquery: %s (%v)", step, raw, e)
		}
		want := 404
		if visible {
			want = 200
		}
		if code, body := peer.do("GET", "sobjects/OpportunityLineItem/"+lineItemID, "", false); code != want {
			t.Errorf("%s: read: %d %v", step, code, body)
		}
		_, body := peer.do("GET", "composite/sobjects/OpportunityLineItem?ids="+lineItemID+"&fields=Name", "", false)
		if raw, e = json.Marshal(body); e != nil || strings.Contains(string(raw), "Secret deal") != visible {
			t.Errorf("%s: Collections: %s (%v)", step, raw, e)
		}
	}
	check("open default", true)
	setOWD(t, f, "Opportunity", "None")
	check("private", false)
	manualShare(t, f, "Opportunity", opportunity, peer.user, "Read")
	check("shared", true)
}

// View All and Modify All on the line item object do not reach past the opportunity.
func TestLineItemViewAllFollowsOpportunity(t *testing.T) {
	f := newWriteFixture(t)
	reader := f.newUser("line-all", "Read Only")
	set := f.created("PermissionSet", `{"Name":"All_Lines","Label":"All lines"}`)
	f.created("ObjectPermissions", `{"ParentId":"`+set+`","SobjectType":"OpportunityLineItem","PermissionsRead":true,"PermissionsCreate":true,"PermissionsEdit":true,"PermissionsDelete":true,"PermissionsViewAllRecords":true,"PermissionsModifyAllRecords":true}`)
	f.created("PermissionSetAssignment", `{"AssigneeId":"`+reader.user+`","PermissionSetId":"`+set+`"}`)
	storedLine(t, f, sharedOpportunity(t, f, f.user, ""))
	for _, tc := range []struct {
		access     string
		rows, read int
	}{{"Read", 1, 200}, {"None", 0, 404}} {
		setOWD(t, f, "Opportunity", tc.access)
		if got := queryAs(t, f, reader.user, "SELECT Id FROM OpportunityLineItem").TotalSize; got != tc.rows {
			t.Errorf("opportunity default %s: %d lines, want %d", tc.access, got, tc.rows)
		}
		if code, body := reader.do("GET", "sobjects/OpportunityLineItem/"+lineItemID, "", false); code != tc.read {
			t.Errorf("opportunity default %s: read %d %v", tc.access, code, body)
		}
	}
}

// Sharing settings that would do nothing are refused.
func TestSharingSettingsRefusedWhereUseless(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	group := storedText(t, f, "SELECT id FROM sc_setup.groups WHERE tenant_id=$1 AND type='Organization'")
	const unowned, controlled = " has no owner and follows object permissions only", " is controlled by its parent and is always ControlledByParent"
	for object, message := range map[string]string{
		"Product2": unowned, "Pricebook2": unowned, "PricebookEntry": unowned,
		"Quote": controlled, "QuoteLineItem": controlled,
		"OpportunityLineItem": controlled, "OpportunityContactRole": controlled, "OpportunityHistory": controlled,
	} {
		if e := f.s.SetDefaultAccess(ctx, f.tenant, object, "Read"); e == nil || e.Error() != object+message {
			t.Errorf("default for %s: %v", object, e)
		}
		if _, e := f.s.AddSharingRule(ctx, f.tenant, SharingRule{Object: object, Name: "Rule", Source: group, Target: group, Access: "Read"}); e == nil || e.Error() != object+message {
			t.Errorf("rule for %s: %v", object, e)
		}
	}
	if _, e := f.s.AddSharingRule(ctx, f.tenant, SharingRule{Object: "Opportunity", Name: "Rule", Source: group, Target: group, Access: "Read"}); e != nil {
		t.Errorf("rule for Opportunity: %v", e)
	}
}

func TestLineItemDefaultRefusalMessage(t *testing.T) {
	f := newWriteFixture(t)
	e := f.s.SetDefaultAccess(context.Background(), f.tenant, "OpportunityLineItem", "None")
	if e == nil || e.Error() != "OpportunityLineItem is controlled by its parent and is always ControlledByParent" {
		t.Fatal(e)
	}
}
