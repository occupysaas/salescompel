package platform

import "testing"

func makeQuote(t *testing.T, f writeFixture, s lineShop, book string) string {
	t.Helper()
	data := map[string]any{"Name": "Offer", "OpportunityId": s.opportunity}
	if book != "" {
		data["Pricebook2Id"] = book
	}
	return mustCreate(t, f, f.user, "Quote", data)
}

func quoteLineData(q, entry string, pairs ...string) map[string]any {
	d := numberData(pairs...)
	d["QuoteId"], d["PricebookEntryId"] = q, entry
	return d
}

func TestQuoteDefaults(t *testing.T) {
	for _, numbers := range [][]string{{"00000001", "00000002"}, {"00000001"}} {
		f := newWriteFixture(t)
		s := newLineShop(t, f)
		opportunityUpdate(t, f, s.opportunity, map[string]any{"AccountId": f.account, "Pricebook2Id": s.standard})
		for _, n := range numbers {
			q := makeQuote(t, f, s, "")
			wantStored(t, f, "defaults", "SELECT concat_ws('|',status,quote_number,account_id,pricebook2_id) FROM quotes WHERE tenant_id=$1 AND id=$2", q, "Draft|"+n+"|"+f.account+"|"+s.standard)
			opportunityUpdate(t, f, s.opportunity, map[string]any{"AccountId": nil})
			wantStored(t, f, "updated account", "SELECT coalesce(account_id,'none') FROM quotes WHERE tenant_id=$1 AND id=$2", q, "none")
			opportunityUpdate(t, f, s.opportunity, map[string]any{"AccountId": f.account})
		}
	}
}

func TestQuoteCreateCopiesNoLines(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	for range 2 {
		newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "10")
	}
	q := makeQuote(t, f, s, "")
	wantQuoteTotals(t, f, q, "0|0.00|null|0.00|0.00")
	if n := f.setupCount("SELECT count(*) FROM quote_line_items WHERE tenant_id=$1 AND quote_id=$2", q); n != 0 {
		t.Fatalf("%d copied lines", n)
	}
}

func TestQuotePricebookRules(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	q := makeQuote(t, f, s, s.custom)
	if e := updateAs(t, f, f.user, "Quote", q, map[string]any{"Pricebook2Id": s.standard}); e != nil {
		t.Fatal(e)
	}
	wantStored(t, f, "changed book", "SELECT pricebook2_id FROM quotes WHERE tenant_id=$1 AND id=$2", q, s.standard)
	mustCreate(t, f, f.user, "QuoteLineItem", quoteLineData(q, s.entry, "Quantity", "1", "UnitPrice", "10"))
	wantProblem(t, "has lines", updateAs(t, f, f.user, "Quote", q, map[string]any{"Pricebook2Id": s.custom}), integrityError, "The price book cannot change while the quote has products", "Pricebook2Id")
	newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "1")
	empty := makeQuote(t, f, s, "")
	wantProblem(t, "update mismatch", updateAs(t, f, f.user, "Quote", empty, map[string]any{"Pricebook2Id": s.custom}), integrityError, "The quote's price book must match the opportunity's price book", "Pricebook2Id")
	_, e := createAs(t, f, f.user, "Quote", map[string]any{"Name": "Mismatch", "OpportunityId": s.opportunity, "Pricebook2Id": s.custom})
	wantProblem(t, "mismatch", e, integrityError, "The quote's price book must match the opportunity's price book", "Pricebook2Id")
	if e := updateAs(t, f, f.user, "Pricebook2", s.standard, map[string]any{"IsActive": false}); e != nil {
		t.Fatal(e)
	}
	_, e = createAs(t, f, f.user, "Quote", map[string]any{"Name": "Inactive", "OpportunityId": s.opportunity})
	wantProblem(t, "inactive", e, integrityError, "The price book is not active", "Pricebook2Id")
}

func TestQuoteLinePricing(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	q := makeQuote(t, f, s, s.standard)
	id := mustCreate(t, f, f.user, "QuoteLineItem", quoteLineData(q, s.entry, "Quantity", "2.50", "Discount", "10"))
	_, err := createAs(t, f, f.user, "QuoteLineItem", quoteLineData(q, s.entry, "Quantity", "1", "UnitPrice", "null"))
	wantProblem(t, "explicit null", err, "REQUIRED_FIELD_MISSING", "Required value is missing", "UnitPrice")
	const sql = "SELECT concat_ws('|',product2_id,list_price,unit_price,subtotal,total_price,total_exact) FROM quote_line_items WHERE tenant_id=$1 AND id=$2"
	wantStored(t, f, "entry price", sql, id, s.product+"|100.00|100.00|250.00|225.00|225.00000000")
	if e := updateAs(t, f, f.user, "QuoteLineItem", id, numberData("UnitPrice", "19.99")); e != nil {
		t.Fatal(e)
	}
	wantStored(t, f, "rounded", sql, id, s.product+"|100.00|19.99|49.98|44.98|44.97750000")
	for k, v := range map[string]any{"TotalPrice": 1, "Product2Id": s.product, "QuoteId": q, "PricebookEntryId": s.entry} {
		wantCode(t, k, updateAs(t, f, f.user, "QuoteLineItem", id, map[string]any{k: v}), fieldRefused)
	}
	wantProblem(t, "discount", updateAs(t, f, f.user, "QuoteLineItem", id, numberData("Discount", "101")), integrityError, "Discount must be between 0 and 100", "Discount")
	for _, c := range []struct{ q, e, msg string }{{q, s.customEntry, "The price book entry is not in the quote's price book"}, {makeQuote(t, f, s, ""), s.entry, "Choose a price book for the quote before adding products"}} {
		_, err := createAs(t, f, f.user, "QuoteLineItem", quoteLineData(c.q, c.e, "Quantity", "1"))
		wantProblem(t, "entry", err, integrityError, c.msg, "PricebookEntryId")
	}
}

func TestQuoteDefaultsNullBook(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	opportunityUpdate(t, f, s.opportunity, map[string]any{"Pricebook2Id": s.standard})
	for _, name := range []string{"empty", "with products"} {
		t.Run(name, func(t *testing.T) {
			if name == "with products" {
				newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "10")
			}
			q := mustCreate(t, f, f.user, "Quote", map[string]any{"Name": name, "OpportunityId": s.opportunity, "Pricebook2Id": nil})
			wantStored(t, f, "default", "SELECT coalesce(pricebook2_id,'none') FROM quotes WHERE tenant_id=$1 AND id=$2", q, s.standard)
		})
	}
}
