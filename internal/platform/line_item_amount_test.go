package platform

import (
	"encoding/json"
	"testing"
)

// amountHistory lists the amounts of an opportunity's history rows in order.
const amountHistory = "SELECT string_agg(coalesce(amount::text,'null'),',' ORDER BY created_date,id) FROM opportunity_history WHERE tenant_id=$1 AND opportunity_id=$2"

func TestAmountSumsUnroundedTotals(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	for range 3 {
		newLineItem(t, f, s.opportunity, s.entry, "Quantity", "0.5", "UnitPrice", "19.99")
	}
	wantStored(t, f, "three lines of 9.995", opportunityStateSQL, s.opportunity, "29.99 "+s.standard+" true")
	// Each unit price is rounded, so a sum computed from them would be 100.01.
	second := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	for range 10 {
		newLineItem(t, f, second, s.entry, "Quantity", "1", "Discount", "33.33", "TotalPrice", "10")
	}
	wantStored(t, f, "ten lines of 10", opportunityStateSQL, second, "100.00 "+s.standard+" true")
}

func TestAmountFollowsLines(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	opportunityUpdate(t, f, s.opportunity, numberData("Amount", "500"))
	check := func(step, state, history string) {
		t.Helper()
		wantStored(t, f, step, opportunityStateSQL, s.opportunity, state)
		wantStored(t, f, step, amountHistory, s.opportunity, history)
	}
	update := func(id string, data map[string]any) {
		t.Helper()
		if e := updateAs(t, f, f.user, "OpportunityLineItem", id, data); e != nil {
			t.Fatal(e)
		}
	}
	remove := func(id string) {
		t.Helper()
		if e := deleteAs(t, f, f.user, "OpportunityLineItem", id); e != nil {
			t.Fatal(e)
		}
	}
	with, without := " "+s.standard+" true", " "+s.standard+" false"
	check("no line", "500.00 none false", "null,500.00")
	a := newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "100")
	check("first line", "100.00"+with, "null,500.00,100.00")
	b := newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "TotalPrice", "50")
	check("second line", "150.00"+with, "null,500.00,100.00,150.00")
	update(b, map[string]any{"Description": "Text"})
	update(b, numberData("Quantity", "2"))
	check("held total", "150.00"+with, "null,500.00,100.00,150.00")
	update(a, numberData("UnitPrice", "80"))
	check("new price", "130.00"+with, "null,500.00,100.00,150.00,130.00")
	remove(b)
	check("one line left", "80.00"+with, "null,500.00,100.00,150.00,130.00,80.00")
	remove(a)
	check("last line deleted", "80.00"+without, "null,500.00,100.00,150.00,130.00,80.00")
	opportunityUpdate(t, f, s.opportunity, numberData("Amount", "7"))
	check("amount written again", "7.00"+without, "null,500.00,100.00,150.00,130.00,80.00,7.00")
	opportunityUpdate(t, f, s.opportunity, map[string]any{"Pricebook2Id": nil})
	check("price book cleared", "7.00 none false", "null,500.00,100.00,150.00,130.00,80.00,7.00")
}

func TestFirstLineSetsPricebook(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	newLineItem(t, f, s.opportunity, s.customEntry, "Quantity", "1", "UnitPrice", "10")
	wantStored(t, f, "empty price book", opportunityStateSQL, s.opportunity, "10.00 "+s.custom+" true")
	data := opportunityData()
	data["Pricebook2Id"] = s.custom
	chosen := mustCreate(t, f, f.user, "Opportunity", data)
	newLineItem(t, f, chosen, s.customEntry, "Quantity", "1", "UnitPrice", "10")
	wantStored(t, f, "chosen price book", opportunityStateSQL, chosen, "10.00 "+s.custom+" true")
}

func TestOpportunityPricingWithLines(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "10")
	const nextStep = "SELECT coalesce(next_step,'') FROM opportunities WHERE tenant_id=$1 AND id=$2"
	state, history := "10.00 "+s.standard+" true", "null,10.00"
	for _, tc := range []struct {
		name string
		data map[string]any
		step string
	}{
		{"amount alone", numberData("Amount", "999"), ""},
		{"null amount", numberData("Amount", "null"), ""},
		{"amount and another field", map[string]any{"Amount": json.Number("999"), "NextStep": "Call"}, "Call"},
		{"stored price book", map[string]any{"Pricebook2Id": s.standard, "NextStep": "Meet"}, "Meet"},
		{"stored price book in its short form", map[string]any{"Pricebook2Id": s.standard[:15], "Amount": json.Number("999"), "NextStep": "Sign"}, "Sign"},
	} {
		opportunityUpdate(t, f, s.opportunity, tc.data)
		wantStored(t, f, tc.name, opportunityStateSQL, s.opportunity, state)
		wantStored(t, f, tc.name, nextStep, s.opportunity, tc.step)
		wantStored(t, f, tc.name, amountHistory, s.opportunity, history)
	}
	for name, book := range map[string]any{"another price book": s.custom, "null price book": nil, "empty price book": ""} {
		e := updateAs(t, f, f.user, "Opportunity", s.opportunity, map[string]any{"Pricebook2Id": book, "NextStep": "Lost"})
		wantProblem(t, name, e, integrityError, "The price book cannot change while the opportunity has products", "Pricebook2Id")
		wantStored(t, f, name, opportunityStateSQL, s.opportunity, state)
		wantStored(t, f, name, nextStep, s.opportunity, "Sign")
	}
}

func TestAmountOutOfRange(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	const most = "9999999999999999.99"
	newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", most)
	_, e := createAs(t, f, f.user, "OpportunityLineItem", lineData(s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "0.01"))
	wantCode(t, "sum over the range", e, rangeError)
	if n := lineCount(f, s.opportunity); n != 1 {
		t.Fatalf("%d lines", n)
	}
	wantStored(t, f, "after the refusal", opportunityStateSQL, s.opportunity, most+" "+s.standard+" true")
	wantStored(t, f, "after the refusal", amountHistory, s.opportunity, "null,"+most)
}

func TestLineItemBatches(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	record := func(price string) map[string]any {
		data := lineData(s.opportunity, s.entry, "Quantity", "1", "UnitPrice", price)
		data["attributes"] = map[string]any{"type": "OpportunityLineItem"}
		return data
	}
	opportunityUpdate(t, f, s.opportunity, numberData("Amount", "500"))
	step := func(reference string, body map[string]any) map[string]any {
		return map[string]any{"method": "POST", "url": apiBase + "sobjects/OpportunityLineItem", "referenceId": reference, "body": body}
	}
	code, out := f.do("POST", "composite", opportunityJSON(t, map[string]any{"allOrNone": true, "compositeRequest": []any{
		step("good", lineData(s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "10")),
		step("bad", lineData(s.opportunity, s.entry, "Quantity", "0", "UnitPrice", "10")),
	}}), false)
	answer, _ := out.(map[string]any)
	steps, _ := answer["compositeResponse"].([]any)
	if code != 200 || len(steps) != 2 {
		t.Fatal(code, out)
	}
	for i, want := range []string{"PROCESSING_HALTED", integrityError} {
		entry, _ := steps[i].(map[string]any)
		if got, _ := failure(entry["body"]); got != want {
			t.Fatalf("step %d: %v, want %s", i, entry, want)
		}
	}
	if n := lineCount(f, s.opportunity); n != 0 {
		t.Fatalf("Composite left %d lines", n)
	}
	wantStored(t, f, "Composite", opportunityStateSQL, s.opportunity, "500.00 none false")
	wantStored(t, f, "Composite", amountHistory, s.opportunity, "null,500.00")

	// The second line is stored before the roll-up refuses its sum.
	code, out = f.do("POST", "composite/sobjects", opportunityJSON(t, map[string]any{"allOrNone": false,
		"records": []any{record("10"), record("9999999999999999.99"), record("5")}}), false)
	items, _ := out.([]any)
	if code != 200 || len(items) != 3 {
		t.Fatal(code, out)
	}
	for i, want := range []string{"", rangeError, ""} {
		item, _ := items[i].(map[string]any)
		if item["success"] != (want == "") || itemCode(item) != want {
			t.Fatalf("item %d: %v", i, item)
		}
	}
	if n := lineCount(f, s.opportunity); n != 2 {
		t.Fatalf("Collections left %d lines", n)
	}
	wantStored(t, f, "Collections", opportunityStateSQL, s.opportunity, "15.00 "+s.standard+" true")
}

// The history row of a stage change holds the lines' Amount, not a sent one.
func TestStageChangeIgnoresSentAmount(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "10")
	opportunityUpdate(t, f, s.opportunity, map[string]any{"StageName": "Propose", "Amount": json.Number("999")})
	wantStored(t, f, "opportunity", "SELECT stage_name||' '||probability::text||' '||amount::text FROM opportunities WHERE tenant_id=$1 AND id=$2", s.opportunity, "Propose 50 10.00")
	wantStored(t, f, "history", amountHistory, s.opportunity, "null,10.00,10.00")
	wantStored(t, f, "history of the stage", "SELECT string_agg(amount::text,',') FROM opportunity_history WHERE tenant_id=$1 AND opportunity_id=$2 AND stage_name='Propose'", s.opportunity, "10.00")
}
