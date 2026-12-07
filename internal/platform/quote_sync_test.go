package platform

import "testing"

type syncShop struct {
	writeFixture
	lineShop
	q string
}

func newSyncShop(t *testing.T) syncShop {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	return syncShop{f, s, makeQuote(t, f, s, s.standard)}
}

func (s syncShop) sync(t *testing.T, q any) {
	t.Helper()
	opportunityUpdate(t, s.writeFixture, s.opportunity, map[string]any{"SyncedQuoteId": q})
}

func (s syncShop) line(t *testing.T) string {
	t.Helper()
	return mustCreate(t, s.writeFixture, s.user, "QuoteLineItem", quoteLineData(s.q, s.entry, "Quantity", "1", "UnitPrice", "100"))
}

func (s syncShop) edit(t *testing.T, obj, id string, data map[string]any) {
	t.Helper()
	if err := updateAs(t, s.writeFixture, s.user, obj, id, data); err != nil {
		t.Fatal(err)
	}
}

func (s syncShop) remove(t *testing.T, obj, id string) {
	t.Helper()
	if err := deleteAs(t, s.writeFixture, s.user, obj, id); err != nil {
		t.Fatal(err)
	}
}

func (s syncShop) pair(t *testing.T, qline string) string {
	t.Helper()
	return storedText(t, s.writeFixture, `SELECT o.id FROM quote_line_items q JOIN opportunity_line_items o ON o.tenant_id=q.tenant_id AND o.id=q.opportunity_line_item_id WHERE q.tenant_id=$1 AND q.id=$2 AND ROW(q.pricebook_entry_id,q.quantity,q.unit_price,q.discount,q.service_date,q.sort_order,q.total_price,q.total_exact) IS NOT DISTINCT FROM ROW(o.pricebook_entry_id,o.quantity,o.unit_price,o.discount,o.service_date,o.sort_order,o.total_price,o.total_exact) AND q.subtotal=round(o.quantity*o.unit_price,2)`, qline)
}

func TestStartSync(t *testing.T) {
	s := newSyncShop(t)
	a, b := s.line(t), s.line(t)
	old := newLineItem(t, s.writeFixture, s.opportunity, s.customEntry, "Quantity", "1", "UnitPrice", "99")
	s.sync(t, s.q)
	if s.pair(t, a) == old || s.pair(t, b) == old || lineCount(s.writeFixture, s.opportunity) != 2 {
		t.Fatal("replacement lines")
	}
	wantStored(t, s.writeFixture, "opportunity", opportunityStateSQL, s.opportunity, "200.00 "+s.standard+" true")
	wantStored(t, s.writeFixture, "quote", "SELECT is_syncing::text FROM quotes WHERE tenant_id=$1 AND id=$2", s.q, "true")
	s.sync(t, makeQuote(t, s.writeFixture, s.lineShop, s.standard))
	wantStored(t, s.writeFixture, "empty", opportunityStateSQL, s.opportunity, "200.00 "+s.standard+" false")
}

func TestSyncRefusals(t *testing.T) {
	s := newSyncShop(t)
	other := s.lineShop
	other.opportunity = mustCreate(t, s.writeFixture, s.user, "Opportunity", opportunityData())
	data := opportunityData()
	data["SyncedQuoteId"] = s.q
	_, err := createAs(t, s.writeFixture, s.user, "Opportunity", data)
	wantCode(t, "create with SyncedQuoteId", err, fieldRefused)
	cases := []struct{ q, msg string }{{makeQuote(t, s.writeFixture, other, s.standard), "The synced quote must belong to this opportunity"}, {makeQuote(t, s.writeFixture, s.lineShop, ""), "Choose a price book for the quote before syncing"}}
	a := s.line(t)
	s.sync(t, s.q)
	old := s.pair(t, a)
	for _, tc := range cases {
		wantProblem(t, "sync", updateAs(t, s.writeFixture, s.user, "Opportunity", s.opportunity, map[string]any{"SyncedQuoteId": tc.q}), integrityError, tc.msg, "SyncedQuoteId")
		if lineCount(s.writeFixture, s.opportunity) != 1 || s.pair(t, a) != old {
			t.Fatal("refusal changed the opportunity lines")
		}
		wantStored(t, s.writeFixture, "unchanged opportunity", opportunityStateSQL, s.opportunity, "100.00 "+s.standard+" true")
		wantStored(t, s.writeFixture, "active quote", "SELECT is_syncing::text FROM quotes WHERE tenant_id=$1 AND id=$2", s.q, "true")
		wantStored(t, s.writeFixture, "refused quote", "SELECT is_syncing::text FROM quotes WHERE tenant_id=$1 AND id=$2", tc.q, "false")
	}
}

func TestSyncSwitch(t *testing.T) {
	s := newSyncShop(t)
	a := s.line(t)
	s.sync(t, s.q)
	old := s.q
	s.q = makeQuote(t, s.writeFixture, s.lineShop, s.standard)
	b := s.line(t)
	s.sync(t, s.q)
	s.pair(t, b)
	if lineCount(s.writeFixture, s.opportunity) != 1 {
		t.Fatal("expected only the new quote line")
	}
	wantStored(t, s.writeFixture, "new quote", "SELECT is_syncing::text FROM quotes WHERE tenant_id=$1 AND id=$2", s.q, "true")
	wantStored(t, s.writeFixture, "old quote", "SELECT is_syncing::text FROM quotes WHERE tenant_id=$1 AND id=$2", old, "false")
	wantStored(t, s.writeFixture, "old link", "SELECT coalesce(opportunity_line_item_id,'none') FROM quote_line_items WHERE tenant_id=$1 AND id=$2", a, "none")
}

func TestMirrorFromQuote(t *testing.T) {
	s := newSyncShop(t)
	s.sync(t, s.q)
	a := s.line(t)
	s.pair(t, a)
	fields := numberData("Quantity", "3", "SortOrder", "7")
	fields["ServiceDate"], fields["Description"] = "2027-01-01", "private"
	s.edit(t, "QuoteLineItem", a, fields)
	o := s.pair(t, a)
	wantStored(t, s.writeFixture, "mirrored amount", opportunityStateSQL, s.opportunity, "300.00 "+s.standard+" true")
	wantStored(t, s.writeFixture, "exact", linePriceSQL, o, "3.00 null 100.00 300.00 300.00000000")
	wantStored(t, s.writeFixture, "description", "SELECT coalesce(description,'none') FROM opportunity_line_items WHERE tenant_id=$1 AND id=$2", o, "none")
	s.remove(t, "QuoteLineItem", a)
	if lineCount(s.writeFixture, s.opportunity) != 0 {
		t.Fatal("mirror not removed")
	}
}

func TestMirrorFromOpportunity(t *testing.T) {
	s := newSyncShop(t)
	s.sync(t, s.q)
	o := newLineItem(t, s.writeFixture, s.opportunity, s.entry, "Quantity", "3", "TotalPrice", "100")
	wantQuoteTotals(t, s.writeFixture, s.q, "1|99.99|0.00|100.00|100.00")
	a := storedText(t, s.writeFixture, "SELECT id FROM quote_line_items WHERE tenant_id=$1 AND opportunity_line_item_id=$2", o)
	s.pair(t, a)
	s.edit(t, "OpportunityLineItem", o, numberData("Quantity", "1", "UnitPrice", "100"))
	s.edit(t, "OpportunityLineItem", o, numberData("Quantity", "3"))
	s.pair(t, a)
	wantStored(t, s.writeFixture, "retained exact total", linePriceSQL, o, "3.00 null 33.33 100.00 100.00000000")
	s.remove(t, "OpportunityLineItem", o)
	wantQuoteTotals(t, s.writeFixture, s.q, "0|0.00|null|0.00|0.00")
}

func TestMirrorRefusalRollsBack(t *testing.T) {
	s := newSyncShop(t)
	a := s.line(t)
	o := newLineItem(t, s.writeFixture, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "5")
	s.edit(t, "PricebookEntry", s.entry, map[string]any{"IsActive": false})
	wantProblem(t, "start", updateAs(t, s.writeFixture, s.user, "Opportunity", s.opportunity, map[string]any{"SyncedQuoteId": s.q}), integrityError, "The price book entry is not active", "PricebookEntryId")
	wantStored(t, s.writeFixture, "rolled back quote link", "SELECT coalesce(opportunity_line_item_id,'none') FROM quote_line_items WHERE tenant_id=$1 AND id=$2", a, "none")
	wantStored(t, s.writeFixture, "rolled back opportunity link", "SELECT coalesce(synced_quote_id,'none') FROM opportunities WHERE tenant_id=$1 AND id=$2", s.opportunity, "none")
	wantStored(t, s.writeFixture, "original", linePriceSQL, o, "1.00 null 5.00 5.00 5.00000000")
}

func TestStopSync(t *testing.T) {
	s := newSyncShop(t)
	a := s.line(t)
	s.sync(t, s.q)
	o := s.pair(t, a)
	s.sync(t, nil)
	wantStored(t, s.writeFixture, "retained amount", opportunityStateSQL, s.opportunity, "100.00 "+s.standard+" true")
	wantStored(t, s.writeFixture, "stopped", "SELECT is_syncing::text FROM quotes WHERE tenant_id=$1 AND id=$2", s.q, "false")
	wantStored(t, s.writeFixture, "cleared link", "SELECT coalesce(opportunity_line_item_id,'none') FROM quote_line_items WHERE tenant_id=$1 AND id=$2", a, "none")
	s.remove(t, "QuoteLineItem", a)
	wantStored(t, s.writeFixture, "retained", linePriceSQL, o, "1.00 null 100.00 100.00 100.00000000")
}

func TestDeleteSyncedPair(t *testing.T) {
	for _, obj := range []string{"Opportunity", "Quote"} {
		s := newSyncShop(t)
		s.line(t)
		s.sync(t, s.q)
		if obj == "Opportunity" {
			s.remove(t, obj, s.opportunity)
			if lineCount(s.writeFixture, s.opportunity) != 0 || s.setupCount("SELECT count(*) FROM quotes WHERE tenant_id=$1 AND id=$2", s.q) != 0 || s.setupCount("SELECT count(*) FROM quote_line_items WHERE tenant_id=$1 AND quote_id=$2", s.q) != 0 {
				t.Fatal("cascade")
			}
		} else {
			s.remove(t, obj, s.q)
			wantStored(t, s.writeFixture, "unlinked", "SELECT coalesce(synced_quote_id,'none') FROM opportunities WHERE tenant_id=$1 AND id=$2", s.opportunity, "none")
			if lineCount(s.writeFixture, s.opportunity) != 1 {
				t.Fatal("lost line")
			}
		}
	}
}

func TestSyncedQuotePricebookChange(t *testing.T) {
	s := newSyncShop(t)
	s.sync(t, s.q)
	s.edit(t, "Quote", s.q, map[string]any{"Pricebook2Id": s.custom})
	wantStored(t, s.writeFixture, "book", "SELECT pricebook2_id FROM opportunities WHERE tenant_id=$1 AND id=$2", s.opportunity, s.custom)
}

func TestSyncedPricebookRefusals(t *testing.T) {
	s := newSyncShop(t)
	s.sync(t, s.q)
	t.Run("clear quote", func(t *testing.T) {
		wantProblem(t, "clear", updateAs(t, s.writeFixture, s.user, "Quote", s.q, map[string]any{"Pricebook2Id": nil}), integrityError, "The price book cannot change while the quote is syncing", "Pricebook2Id")
	})
	t.Run("change opportunity", func(t *testing.T) {
		wantProblem(t, "change", updateAs(t, s.writeFixture, s.user, "Opportunity", s.opportunity, map[string]any{"Pricebook2Id": s.custom}), integrityError, "The price book cannot change while a quote is syncing", "Pricebook2Id")
	})
}
