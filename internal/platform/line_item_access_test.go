package platform

import (
	"context"
	"testing"
)

const noAccess = "INSUFFICIENT_ACCESS_OR_READONLY"

// refusedLineWrites expects all three writes to fail and to change nothing.
func refusedLineWrites(t *testing.T, f writeFixture, s lineShop, user, line, createCode, code string) {
	t.Helper()
	state, prices := storedText(t, f, opportunityStateSQL, s.opportunity), storedText(t, f, linePriceSQL, line)
	lines, history := lineCount(f, s.opportunity), historyCount(f)
	_, e := createAs(t, f, user, "OpportunityLineItem", lineData(s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "7"))
	wantCode(t, "create", e, createCode)
	wantCode(t, "update", updateAs(t, f, user, "OpportunityLineItem", line, numberData("UnitPrice", "7")), code)
	wantCode(t, "delete", deleteAs(t, f, user, "OpportunityLineItem", line), code)
	wantStored(t, f, "opportunity", opportunityStateSQL, s.opportunity, state)
	wantStored(t, f, "line", linePriceSQL, line, prices)
	if n, m := lineCount(f, s.opportunity), historyCount(f); n != lines || m != history {
		t.Fatalf("%d lines and %d history rows, had %d and %d", n, m, lines, history)
	}
}

func TestLineItemWritesFollowOpportunityRecord(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	setOWD(t, f, "Opportunity", "None")
	line := newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "10")
	stranger := sharingUser(t, f, "line-stranger", "Standard User")
	reader := sharingUser(t, f, "line-reader", "Standard User")
	editor := sharingUser(t, f, "line-editor", "Standard User")
	manualShare(t, f, "Opportunity", s.opportunity, reader, "Read")
	manualShare(t, f, "Opportunity", s.opportunity, editor, "Edit")

	refusedLineWrites(t, f, s, stranger, line, "INVALID_CROSS_REFERENCE_KEY", "NOT_FOUND")
	for name, opportunity := range map[string]string{"hidden opportunity": s.opportunity, "unknown opportunity": unknownOpportunity} {
		_, e := createAs(t, f, stranger, "OpportunityLineItem", lineData(opportunity, s.entry, "Quantity", "1", "UnitPrice", "7"))
		wantProblem(t, name, e, "INVALID_CROSS_REFERENCE_KEY", unavailableLookup, "OpportunityId")
	}
	refusedLineWrites(t, f, s, reader, line, noAccess, noAccess)

	added := mustCreate(t, f, editor, "OpportunityLineItem", lineData(s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "5"))
	wantStored(t, f, "create", opportunityStateSQL, s.opportunity, "15.00 "+s.standard+" true")
	if e := updateAs(t, f, editor, "OpportunityLineItem", added, numberData("UnitPrice", "6")); e != nil {
		t.Fatal(e)
	}
	wantStored(t, f, "update", opportunityStateSQL, s.opportunity, "16.00 "+s.standard+" true")
	if e := deleteAs(t, f, editor, "OpportunityLineItem", line); e != nil {
		t.Fatal(e)
	}
	wantStored(t, f, "delete", opportunityStateSQL, s.opportunity, "6.00 "+s.standard+" true")
}

// A caller without access learns nothing from waiting, and holds no lock.
func TestLineItemRefusedBeforeLocks(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	s := newLineShop(t, f)
	setOWD(t, f, "Opportunity", "None")
	line := newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "10")
	stranger := sharingUser(t, f, "line-stranger", "Standard User")
	holder, e := f.s.pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer holder.Rollback(ctx)
	var locked string
	if e = holder.QueryRow(ctx, "SELECT id FROM opportunities WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.tenant, s.opportunity).Scan(&locked); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		name, code string
		write      productWrite
	}{
		{"create", "INVALID_CROSS_REFERENCE_KEY", raceCreate("OpportunityLineItem", lineData(s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "7"))},
		{"update", "NOT_FOUND", raceUpdate("OpportunityLineItem", line, numberData("UnitPrice", "7"))},
		{"delete", "NOT_FOUND", raceDelete("OpportunityLineItem", line)},
	} {
		wantCode(t, tc.name, as(t, f, stranger, func(s *Store, p Principal) error {
			if _, e := s.tx.Exec(ctx, "SET LOCAL lock_timeout='2s'"); e != nil {
				return e
			}
			return tc.write(ctx, s.recordTx(p))
		}), tc.code)
	}
}

// Under the open sharing default every opportunity is editable as a record, so
// the object permission decides. The Read Only profile has no Edit on Amount.
func TestLineItemWritesNeedOpportunityEdit(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	line := newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "10")
	user := sharingUser(t, f, "line-set", "Read Only")
	set := f.created("PermissionSet", `{"Name":"Line_Writer","Label":"Line writer"}`)
	f.created("ObjectPermissions", `{"ParentId":"`+set+`","SobjectType":"OpportunityLineItem","PermissionsRead":true,"PermissionsCreate":true,"PermissionsEdit":true,"PermissionsDelete":true}`)
	f.created("FieldPermissions", `{"ParentId":"`+set+`","SobjectType":"OpportunityLineItem","Field":"OpportunityLineItem.UnitPrice","PermissionsRead":true,"PermissionsEdit":true}`)
	f.created("PermissionSetAssignment", `{"AssigneeId":"`+user+`","PermissionSetId":"`+set+`"}`)
	refusedLineWrites(t, f, s, user, line, noAccess, noAccess)

	f.created("ObjectPermissions", `{"ParentId":"`+set+`","SobjectType":"Opportunity","PermissionsRead":true,"PermissionsEdit":true}`)
	mustCreate(t, f, user, "OpportunityLineItem", lineData(s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "5"))
	wantStored(t, f, "line added without Edit on Amount", opportunityStateSQL, s.opportunity, "15.00 "+s.standard+" true")
	if e := deleteAs(t, f, user, "OpportunityLineItem", line); e != nil {
		t.Fatal(e)
	}
	wantStored(t, f, "line deleted without Edit on Amount", opportunityStateSQL, s.opportunity, "5.00 "+s.standard+" true")
	wantCode(t, "direct write of Amount", updateAs(t, f, user, "Opportunity", s.opportunity, numberData("Amount", "1")), fieldRefused)
	wantStored(t, f, "direct write of Amount", opportunityStateSQL, s.opportunity, "5.00 "+s.standard+" true")
}

// Without Read on one of the three objects, a line cannot show whether an entry
// exists or what its product is called.
func TestLineItemNeedsCatalogRead(t *testing.T) {
	for _, object := range []string{"PricebookEntry", "Product2", "Pricebook2"} {
		t.Run(object, func(t *testing.T) {
			f := newWriteFixture(t)
			s := newLineShop(t, f)
			user := sharingUser(t, f, "line-catalog", "Standard User")
			mustCreate(t, f, user, "OpportunityLineItem", lineData(s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "10"))
			f.revoke("Standard User", object)
			for name, entry := range map[string]string{"real entry": s.entry, "unknown entry": unknownEntry} {
				_, e := createAs(t, f, user, "OpportunityLineItem", lineData(s.opportunity, entry, "Quantity", "1", "UnitPrice", "10"))
				wantProblem(t, name, e, "INVALID_CROSS_REFERENCE_KEY", unavailableLookup, "PricebookEntryId")
			}
			if n := lineCount(f, s.opportunity); n != 1 {
				t.Fatalf("%d lines", n)
			}
		})
	}
}

// Line rights without any Read on Opportunity reach no line at all.
func TestLineItemWritesNeedOpportunityRead(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	line := newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "10")
	user := sharingUser(t, f, "line-blind", "Standard User")
	f.revoke("Standard User", "Opportunity")
	refusedLineWrites(t, f, s, user, line, "NOT_FOUND", "NOT_FOUND")
}
