package platform

import "testing"

func wantQuoteTotals(t *testing.T, f writeFixture, q, want string) {
	t.Helper()
	wantStored(t, f, "totals", "SELECT concat_ws('|',line_item_count,subtotal,coalesce(discount::text,'null'),total_price,grand_total) FROM quotes WHERE tenant_id=$1 AND id=$2", q, want)
}

func TestQuoteTotals(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	q := makeQuote(t, f, s, s.standard)
	id := mustCreate(t, f, f.user, "QuoteLineItem", quoteLineData(q, s.entry, "Quantity", "2", "Discount", "25"))
	wantQuoteTotals(t, f, q, "1|200.00|25.00|150.00|150.00")
	for _, step := range []struct {
		object, id string
		data       map[string]any
		want       string
	}{
		{"QuoteLineItem", id, numberData("UnitPrice", "20"), "1|40.00|25.00|30.00|30.00"},
		{"Quote", q, numberData("Tax", "3", "ShippingHandling", "4"), "1|40.00|25.00|30.00|37.00"},
		{"Quote", q, numberData("Tax", "null"), "1|40.00|25.00|30.00|34.00"},
	} {
		if e := updateAs(t, f, f.user, step.object, step.id, step.data); e != nil {
			t.Fatal(e)
		}
		wantQuoteTotals(t, f, q, step.want)
	}
	if e := deleteAs(t, f, f.user, "QuoteLineItem", id); e != nil {
		t.Fatal(e)
	}
	wantQuoteTotals(t, f, q, "0|0.00|null|0.00|4.00")
	for _, k := range []string{"LineItemCount", "Subtotal", "Discount", "TotalPrice", "GrandTotal"} {
		wantCode(t, k, updateAs(t, f, f.user, "Quote", q, numberData(k, "9")), fieldRefused)
	}
}

func TestQuoteLineDoesNotTouchOpportunity(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	oppLine := newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "7")
	q := makeQuote(t, f, s, "")
	id := mustCreate(t, f, f.user, "QuoteLineItem", quoteLineData(q, s.entry, "Quantity", "2"))
	if e := updateAs(t, f, f.user, "QuoteLineItem", id, numberData("UnitPrice", "3")); e != nil {
		t.Fatal(e)
	}
	if e := deleteAs(t, f, f.user, "QuoteLineItem", id); e != nil {
		t.Fatal(e)
	}
	wantStored(t, f, "opportunity", opportunityStateSQL, s.opportunity, "7.00 "+s.standard+" true")
	wantStored(t, f, "original line", linePriceSQL, oppLine, "1.00 null 7.00 7.00 7.00000000")
	if n := lineCount(f, s.opportunity); n != 1 {
		t.Fatalf("%d opportunity lines", n)
	}
}

func TestQuoteTotalsConcurrent(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	q := makeQuote(t, f, s, s.standard)
	errs := make(chan error, 20)
	for range 20 {
		go func() {
			_, e := createAs(t, f, f.user, "QuoteLineItem", quoteLineData(q, s.entry, "Quantity", "2", "UnitPrice", "19.99", "Discount", "10"))
			errs <- e
		}()
	}
	for range 20 {
		if e := <-errs; e != nil {
			t.Error(e)
		}
	}
	wantQuoteTotals(t, f, q, "20|799.60|10.01|719.60|719.60")
	wantStored(t, f, "fresh sum", "SELECT concat_ws('|',count(*),sum(subtotal),sum(total_price)) FROM quote_line_items WHERE tenant_id=$1 AND quote_id=$2", q, "20|799.60|719.60")
}

func TestQuoteQuantityRepricesLineAndQuote(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	for _, tc := range []struct {
		name, initialDiscount     string
		update                    map[string]any
		subtotal, total, discount string
	}{
		{"quantity", "0", numberData("Quantity", "3"), "300.00", "300.00", "0.00"},
		{"quantity and discount", "0", numberData("Quantity", "4", "Discount", "25"), "400.00", "300.00", "25.00"},
		{"fully discounted quantity", "100", numberData("Quantity", "2"), "200.00", "0.00", "100.00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := makeQuote(t, f, s, s.standard)
			id := mustCreate(t, f, f.user, "QuoteLineItem", quoteLineData(q, s.entry, "Quantity", "1", "UnitPrice", "100", "Discount", tc.initialDiscount))
			if err := updateAs(t, f, f.user, "QuoteLineItem", id, tc.update); err != nil {
				t.Fatal(err)
			}
			wantStored(t, f, "line", "SELECT concat_ws('|',unit_price,subtotal,total_price) FROM quote_line_items WHERE tenant_id=$1 AND id=$2", id, "100.00|"+tc.subtotal+"|"+tc.total)
			wantQuoteTotals(t, f, q, "1|"+tc.subtotal+"|"+tc.discount+"|"+tc.total+"|"+tc.total)
		})
	}
}

func TestQuoteDiscountClampsRoundingDifference(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	q := makeQuote(t, f, s, s.standard)
	id := mustCreate(t, f, f.user, "QuoteLineItem", quoteLineData(q, s.entry, "Quantity", "3", "UnitPrice", "33.33"))
	if _, err := f.s.pool.Exec(t.Context(), "UPDATE quote_line_items SET total_price=100,total_exact=100 WHERE tenant_id=$1 AND id=$2", f.tenant, id); err != nil {
		t.Fatal(err)
	}
	if err := updateAs(t, f, f.user, "Quote", q, numberData("Tax", "2")); err != nil {
		t.Fatal(err)
	}
	wantQuoteTotals(t, f, q, "1|99.99|0.00|100.00|102.00")
}
