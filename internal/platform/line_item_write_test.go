package platform

import (
	"context"
	"encoding/json"
	"maps"
	"testing"
)

const (
	linePriceSQL        = "SELECT quantity::text||' '||coalesce(discount::text,'null')||' '||unit_price::text||' '||total_price::text||' '||total_exact::text FROM opportunity_line_items WHERE tenant_id=$1 AND id=$2"
	lineNameSQL         = "SELECT name FROM opportunity_line_items WHERE tenant_id=$1 AND id=$2"
	opportunityStateSQL = "SELECT coalesce(amount::text,'null')||' '||coalesce(pricebook2_id,'none')||' '||has_opportunity_line_item::text FROM opportunities WHERE tenant_id=$1 AND id=$2"
	unknownOpportunity  = "006000000000999AAA"
	unknownEntry        = "01u000000000999AAA"
	unknownLine         = "00k000000000999AAA"
	unavailableLookup   = "Relationship is unavailable or still referenced"
	fieldRefused        = "INVALID_FIELD_FOR_INSERT_UPDATE"
	rangeError          = "NUMBER_OUTSIDE_VALID_RANGE"
)

// lineShop is a product W-1 that costs 100 in the standard and 90 in a custom
// price book, and an opportunity without a price book.
type lineShop struct {
	product, standard, custom, entry, customEntry, opportunity string
}

func newLineShop(t *testing.T, f writeFixture) lineShop {
	t.Helper()
	s := lineShop{standard: standardBook(t, f), custom: newPricebook(t, f, "Custom")}
	s.product = mustCreate(t, f, f.user, "Product2", map[string]any{"Name": "Widget", "ProductCode": "W-1", "IsActive": true})
	s.entry = newEntry(t, f, s.standard, s.product, "100", false)
	s.customEntry = newEntry(t, f, s.custom, s.product, "90", false)
	s.opportunity = mustCreate(t, f, f.user, "Opportunity", opportunityData())
	return s
}

// numberData takes pairs of a field and a number. "null" is sent as null.
func numberData(pairs ...string) map[string]any {
	out := map[string]any{}
	for i := 0; i < len(pairs); i += 2 {
		if out[pairs[i]] = json.Number(pairs[i+1]); pairs[i+1] == "null" {
			out[pairs[i]] = nil
		}
	}
	return out
}

func lineData(opportunity, entry string, pairs ...string) map[string]any {
	out := numberData(pairs...)
	out["OpportunityId"], out["PricebookEntryId"] = opportunity, entry
	return out
}

func newLineItem(t *testing.T, f writeFixture, opportunity, entry string, pairs ...string) string {
	t.Helper()
	return mustCreate(t, f, f.user, "OpportunityLineItem", lineData(opportunity, entry, pairs...))
}

func lineCount(f writeFixture, opportunity string) int {
	f.t.Helper()
	return f.setupCount("SELECT count(*) FROM public.opportunity_line_items WHERE tenant_id=$1 AND opportunity_id=$2", opportunity)
}

func wantStored(t *testing.T, f writeFixture, what, sql, id, want string) {
	t.Helper()
	if got := storedText(t, f, sql, id); got != want {
		t.Fatalf("%s: stored %q, want %q", what, got, want)
	}
}

func TestLineItemStoredValues(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	const copiesSQL = "SELECT name||'|'||product2_id||'|'||product_code||'|'||list_price::text FROM opportunity_line_items WHERE tenant_id=$1 AND id=$2"
	for _, tc := range []struct {
		pairs []string
		want  string // quantity, discount, unit price, total price, exact total
	}{
		{[]string{"Quantity", "2.5", "UnitPrice", "19.99", "Discount", "10"}, "2.50 10.00 19.99 44.98 44.97750000"},
		{[]string{"Quantity", "3", "TotalPrice", "100"}, "3.00 null 33.33 100.00 100.00000000"},
		{[]string{"Quantity", "1", "UnitPrice", "10", "TotalPrice", "null", "Discount", "null"}, "1.00 null 10.00 10.00 10.00000000"},
	} {
		id := newLineItem(t, f, s.opportunity, s.entry, tc.pairs...)
		wantStored(t, f, "create", linePriceSQL, id, tc.want)
		wantStored(t, f, "copies", copiesSQL, id, "Deal Widget|"+s.product+"|W-1|100.00")
	}
	id := newLineItem(t, f, s.opportunity, s.entry, "Quantity", "2", "UnitPrice", "50")
	for _, tc := range []struct {
		name string
		data map[string]any
		want string
	}{
		{"unit price", numberData("UnitPrice", "20"), "2.00 null 20.00 40.00 40.00000000"},
		{"total price and quantity", numberData("TotalPrice", "100", "Quantity", "3"), "3.00 null 33.33 100.00 100.00000000"},
		{"unchanged discount", numberData("Discount", "0"), "3.00 0.00 33.33 100.00 100.00000000"},
		{"quantity", numberData("Quantity", "4"), "4.00 0.00 25.00 100.00 100.00000000"},
		{"discount", numberData("Discount", "25"), "4.00 25.00 25.00 75.00 75.00000000"},
		{"text", map[string]any{"Description": "Text", "ServiceDate": "2030-01-31"}, "4.00 25.00 25.00 75.00 75.00000000"},
		{"discount removed", numberData("Discount", "null"), "4.00 null 25.00 100.00 100.00000000"},
	} {
		if e := updateAs(t, f, f.user, "OpportunityLineItem", id, tc.data); e != nil {
			t.Fatalf("%s: %v", tc.name, e)
		}
		wantStored(t, f, tc.name, linePriceSQL, id, tc.want)
	}
	wantStored(t, f, "copies after the updates", copiesSQL, id, "Deal Widget|"+s.product+"|W-1|100.00")
	wantProblem(t, "refused update", updateAs(t, f, f.user, "OpportunityLineItem", id, numberData("Discount", "1000")), integrityError, "Discount must be between 0 and 100", "Discount")
	wantStored(t, f, "refused update", linePriceSQL, id, "4.00 null 25.00 100.00 100.00000000")
	wantCode(t, "unknown line", updateAs(t, f, f.user, "OpportunityLineItem", unknownLine, numberData("Quantity", "1")), "NOT_FOUND")
	wantCode(t, "unknown line", deleteAs(t, f, f.user, "OpportunityLineItem", unknownLine), "NOT_FOUND")
}

func TestLineItemEntryRules(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	const inactive, otherBook = "The price book entry is not active", "The price book entry is not in the opportunity's price book"
	update := func(object, id string, data map[string]any) {
		t.Helper()
		if e := updateAs(t, f, f.user, object, id, data); e != nil {
			t.Fatal(e)
		}
	}
	refused := func(what, entry, code, message string) {
		t.Helper()
		state, lines := storedText(t, f, opportunityStateSQL, s.opportunity), lineCount(f, s.opportunity)
		_, e := createAs(t, f, f.user, "OpportunityLineItem", lineData(s.opportunity, entry, "Quantity", "1", "UnitPrice", "10"))
		wantProblem(t, what, e, code, message, "PricebookEntryId")
		wantStored(t, f, what, opportunityStateSQL, s.opportunity, state)
		if n := lineCount(f, s.opportunity); n != lines {
			t.Fatalf("%s: %d lines, had %d", what, n, lines)
		}
	}
	off, on := map[string]any{"IsActive": false}, map[string]any{"IsActive": true}
	refused("unknown entry", unknownEntry, "INVALID_CROSS_REFERENCE_KEY", unavailableLookup)
	update("PricebookEntry", s.customEntry, off)
	refused("inactive entry", s.customEntry, integrityError, inactive)
	update("PricebookEntry", s.customEntry, on)
	update("Pricebook2", s.custom, off)
	refused("inactive price book", s.customEntry, integrityError, inactive)
	update("Pricebook2", s.custom, on)
	update("Opportunity", s.opportunity, map[string]any{"Pricebook2Id": s.standard})
	refused("another price book", s.customEntry, integrityError, otherBook)

	update("Product2", s.product, off)
	id := newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "10")
	update("PricebookEntry", s.entry, off)
	update("Pricebook2", s.standard, off)
	update("OpportunityLineItem", id, numberData("UnitPrice", "20"))
	wantStored(t, f, "line of inactive records", linePriceSQL, id, "1.00 null 20.00 20.00 20.00000000")
	if e := deleteAs(t, f, f.user, "OpportunityLineItem", id); e != nil {
		t.Fatal(e)
	}
}

func TestLineItemSystemFieldsRefused(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	system := map[string]any{"Name": "Mine", "Product2Id": s.product, "ProductCode": "X", "ListPrice": json.Number("1")}
	for field, value := range system {
		data := lineData(s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "10")
		data[field] = value
		_, e := createAs(t, f, f.user, "OpportunityLineItem", data)
		wantCode(t, "create with "+field, e, fieldRefused)
	}
	if n := lineCount(f, s.opportunity); n != 0 {
		t.Fatalf("%d lines", n)
	}
	id := newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "10")
	fixed := maps.Clone(system)
	fixed["OpportunityId"], fixed["PricebookEntryId"] = s.opportunity, s.entry
	for field, value := range fixed {
		wantCode(t, "update of "+field, updateAs(t, f, f.user, "OpportunityLineItem", id, map[string]any{field: value}), fieldRefused)
	}
	wantCode(t, "update of the flag", updateAs(t, f, f.user, "Opportunity", s.opportunity, map[string]any{"HasOpportunityLineItem": false}), fieldRefused)
	wantStored(t, f, "after the refusals", lineNameSQL, id, "Deal Widget")
}

func TestLineItemTotalOutOfRange(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	_, e := createAs(t, f, f.user, "OpportunityLineItem", lineData(s.opportunity, s.entry, "Quantity", "2", "UnitPrice", "9999999999999999.99"))
	wantCode(t, "total over the range", e, rangeError)
	if n := lineCount(f, s.opportunity); n != 0 {
		t.Fatalf("%d lines", n)
	}
	wantStored(t, f, "opportunity", opportunityStateSQL, s.opportunity, "null none false")
}

func TestRenamesReachLineNames(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	data := opportunityData()
	data["Name"] = "Other"
	other := mustCreate(t, f, f.user, "Opportunity", data)
	line := newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "10")
	otherLine := newLineItem(t, f, other, s.entry, "Quantity", "1", "UnitPrice", "10")
	history := historyCount(f)
	opportunityUpdate(t, f, s.opportunity, map[string]any{"Name": "Big deal"})
	wantStored(t, f, "opportunity rename", lineNameSQL, line, "Big deal Widget")
	wantStored(t, f, "another opportunity's line", lineNameSQL, otherLine, "Other Widget")
	if n := historyCount(f); n != history {
		t.Fatalf("the rename wrote %d history rows", n-history)
	}
	if e := updateAs(t, f, f.user, "Product2", s.product, map[string]any{"Name": "Gadget"}); e != nil {
		t.Fatal(e)
	}
	wantStored(t, f, "product rename", lineNameSQL, line, "Big deal Gadget")
	wantStored(t, f, "product rename", lineNameSQL, otherLine, "Other Gadget")
}

// The restricted runtime login has every right that the hooks need.
func TestLineItemRuntimeWrites(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	urls := limitedURLs(t)
	runtime, e := OpenRuntime(context.Background(), StoreConfig{RecordsURL: urls[0], IdentityURL: urls[1]})
	if e != nil {
		t.Fatal(e)
	}
	defer runtime.Close()
	f.h = NewHandler(runtime, "")
	id := f.created("OpportunityLineItem", opportunityJSON(t, lineData(s.opportunity, s.entry, "Quantity", "2", "UnitPrice", "50")))
	wantStored(t, f, "create", opportunityStateSQL, s.opportunity, "100.00 "+s.standard+" true")
	for _, step := range []struct{ method, path, body, amount string }{
		{"PATCH", "sobjects/OpportunityLineItem/" + id, `{"Discount":25}`, "75.00 " + s.standard + " true"},
		{"PATCH", "sobjects/Opportunity/" + s.opportunity, `{"Name":"Big deal","Amount":1}`, "75.00 " + s.standard + " true"},
		{"DELETE", "sobjects/OpportunityLineItem/" + id, "", "75.00 " + s.standard + " false"},
	} {
		if code, out := f.do(step.method, step.path, step.body, false); code != 204 {
			t.Fatal(step, code, out)
		}
		wantStored(t, f, step.method+" "+step.path, opportunityStateSQL, s.opportunity, step.amount)
	}
	f.created("OpportunityLineItem", opportunityJSON(t, lineData(s.opportunity, s.entry, "Quantity", "1", "TotalPrice", "5")))
	if code, out := f.do("DELETE", "sobjects/Opportunity/"+s.opportunity, "", false); code != 204 || lineCount(f, s.opportunity) != 0 {
		t.Fatal(code, out, lineCount(f, s.opportunity))
	}
}
