package platform

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// A custom lookup to a record without an owner follows that record's access:
// a line item on a hidden opportunity is as unavailable as a missing one.
func TestLookupToHiddenLineItemRefused(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	field, e := metadata.CreateField(ctx, f.s.pool, f.tenant, metadata.FieldInput{Object: "Account", Name: "Line__c", Label: "Line", Type: "Lookup", ReferenceTo: "OpportunityLineItem", RelationshipName: "Line__r", ChildRelationshipName: "LineFor"})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		f.s.pool.Exec(ctx, "ALTER TABLE public.accounts DROP COLUMN "+pgx.Identifier{field.Column}.Sanitize())
	})
	peer := f.newUser("lookup-peer", "Standard User")
	set := f.created("PermissionSet", `{"Name":"Line_Lookup","Label":"Line lookup"}`)
	f.created("FieldPermissions", `{"ParentId":"`+set+`","SobjectType":"Account","Field":"Account.Line__c","PermissionsRead":true,"PermissionsEdit":true}`)
	f.created("PermissionSetAssignment", `{"AssigneeId":"`+peer.user+`","PermissionSetId":"`+set+`"}`)
	storedLine(t, f, sharedOpportunity(t, f, f.user, ""))
	account := mustCreate(t, f, peer.user, "Account", map[string]any{"Name": "Lookup"})
	setOWD(t, f, "Opportunity", "None")
	wantCode(t, "hidden line", updateAs(t, f, peer.user, "Account", account, map[string]any{"Line__c": lineItemID}), "INVALID_CROSS_REFERENCE_KEY")
	wantCode(t, "missing line", updateAs(t, f, peer.user, "Account", account, map[string]any{"Line__c": "00k000000000009AAA"}), "INVALID_CROSS_REFERENCE_KEY")
	setOWD(t, f, "Opportunity", "Read")
	if e := updateAs(t, f, peer.user, "Account", account, map[string]any{"Line__c": lineItemID}); e != nil {
		t.Fatal("visible line:", e)
	}
}

// A new price book choice must be active; a stored one stays usable.
func TestOpportunityRefusesInactivePricebook(t *testing.T) {
	f := newWriteFixture(t)
	book := newPricebook(t, f, "Seasonal")
	kept := mustCreate(t, f, f.user, "Opportunity", withField(opportunityData(), "Pricebook2Id", book))
	if e := updateAs(t, f, f.user, "Pricebook2", book, map[string]any{"IsActive": false}); e != nil {
		t.Fatal(e)
	}
	_, e := createAs(t, f, f.user, "Opportunity", withField(opportunityData(), "Pricebook2Id", book))
	wantCode(t, "new opportunity", e, "FIELD_INTEGRITY_EXCEPTION")
	other := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	wantCode(t, "changed price book", updateAs(t, f, f.user, "Opportunity", other, map[string]any{"Pricebook2Id": book}), "FIELD_INTEGRITY_EXCEPTION")
	if e := updateAs(t, f, f.user, "Opportunity", kept, map[string]any{"Pricebook2Id": book, "Description": "Same book"}); e != nil {
		t.Fatal("stored price book:", e)
	}
}

// Lines whose sum does not fit Opportunity.Amount are refused as a range error.
func TestAmountOverflowIsRangeError(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "6000000000000000")
	_, e := createAs(t, f, f.user, "OpportunityLineItem", lineData(s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "6000000000000000"))
	wantCode(t, "second line", e, "NUMBER_OUTSIDE_VALID_RANGE")
	if got := lineCount(f, s.opportunity); got != 1 {
		t.Fatalf("%d lines stored", got)
	}
}

func withField(data map[string]any, field string, value any) map[string]any {
	data[field] = value
	return data
}
