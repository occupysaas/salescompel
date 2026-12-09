package platform

import (
	"testing"
)

const (
	opportunityTable = "public.opportunities"
	bookTable        = "public.pricebooks"
	lineTable        = "public.opportunity_line_items"
)

// wantRace expects the first write to succeed and the second to answer code, or
// to succeed when code is empty.
func wantRace(t *testing.T, firstErr, secondErr error, code string) {
	t.Helper()
	if firstErr != nil {
		t.Fatalf("first write: %v", firstErr)
	}
	if code != "" {
		wantCode(t, "second write", secondErr, code)
	} else if secondErr != nil {
		t.Fatalf("second write: %v", secondErr)
	}
}

// Both writes of a case need the lock of one opportunity. An empty want means
// that the opportunity is gone.
func TestConcurrentLineWrites(t *testing.T) {
	f := newWriteFixture(t)
	shop := newLineShop(t, f)
	line := func(opportunity, entry, price string) productWrite {
		return raceCreate("OpportunityLineItem", lineData(opportunity, entry, "Quantity", "1", "UnitPrice", price))
	}
	amount := func(opportunity string) productWrite {
		return raceUpdate("Opportunity", opportunity, numberData("Amount", "999"))
	}
	book := func(opportunity string) productWrite {
		return raceUpdate("Opportunity", opportunity, map[string]any{"Pricebook2Id": shop.custom})
	}
	for _, tc := range []struct {
		name       string
		stored     bool // the opportunity starts with lines of 10 and 20
		writes     func(opportunity, ten, twenty string) (first, second productWrite)
		secondCode string
		want       string
		lines      int
	}{
		{"two creates", false, func(o, _, _ string) (productWrite, productWrite) {
			return line(o, shop.entry, "10"), line(o, shop.entry, "5")
		}, "", "15.00 " + shop.standard + " true", 2},
		{"update, then delete of another line", true, func(_, ten, twenty string) (productWrite, productWrite) {
			return raceUpdate("OpportunityLineItem", ten, numberData("UnitPrice", "7")), raceDelete("OpportunityLineItem", twenty)
		}, "", "7.00 " + shop.standard + " true", 1},
		{"delete, then update of another line", true, func(_, ten, twenty string) (productWrite, productWrite) {
			return raceDelete("OpportunityLineItem", twenty), raceUpdate("OpportunityLineItem", ten, numberData("UnitPrice", "7"))
		}, "", "7.00 " + shop.standard + " true", 1},
		{"update, then the same line's quantity", true, func(_, ten, _ string) (productWrite, productWrite) {
			return raceUpdate("OpportunityLineItem", ten, numberData("TotalPrice", "40")), raceUpdate("OpportunityLineItem", ten, numberData("Quantity", "2"))
		}, "", "60.00 " + shop.standard + " true", 2},
		{"delete, then update of the same line", true, func(_, ten, _ string) (productWrite, productWrite) {
			return raceDelete("OpportunityLineItem", ten), raceUpdate("OpportunityLineItem", ten, numberData("UnitPrice", "7"))
		}, "ENTITY_IS_DELETED", "20.00 " + shop.standard + " true", 1}, // D30-13
		{"first line, then amount", false, func(o, _, _ string) (productWrite, productWrite) {
			return line(o, shop.entry, "10"), amount(o)
		}, "", "10.00 " + shop.standard + " true", 1},
		{"amount, then first line", false, func(o, _, _ string) (productWrite, productWrite) {
			return amount(o), line(o, shop.entry, "10")
		}, "", "10.00 " + shop.standard + " true", 1},
		{"first line, then price book", false, func(o, _, _ string) (productWrite, productWrite) {
			return line(o, shop.entry, "10"), book(o)
		}, integrityError, "10.00 " + shop.standard + " true", 1},
		{"price book, then first line", false, func(o, _, _ string) (productWrite, productWrite) {
			return book(o), line(o, shop.entry, "10")
		}, integrityError, "null " + shop.custom + " false", 0},
		// The precondition is checked in the update's own lock order: a lock on
		// the line before the opportunity would deadlock with the cascade.
		{"opportunity delete, then conditional PATCH of a line", true, func(o, ten, _ string) (productWrite, productWrite) {
			return raceDelete("Opportunity", o), raceUpdateIf("OpportunityLineItem", ten, numberData("UnitPrice", "7"))
		}, "ENTITY_IS_DELETED", "", 0},
		{"opportunity delete, then line", false, func(o, _, _ string) (productWrite, productWrite) {
			return raceDelete("Opportunity", o), line(o, shop.entry, "10")
		}, "ENTITY_IS_DELETED", "", 0}, // D30-13
	} {
		t.Run(tc.name, func(t *testing.T) {
			opportunity, ten, twenty := mustCreate(t, f, f.user, "Opportunity", opportunityData()), "", ""
			if tc.stored {
				ten = newLineItem(t, f, opportunity, shop.entry, "Quantity", "1", "UnitPrice", "10")
				twenty = newLineItem(t, f, opportunity, shop.entry, "Quantity", "1", "UnitPrice", "20")
			}
			first, second := tc.writes(opportunity, ten, twenty)
			firstErr, secondErr := raceOnRow(t, f, opportunityTable, opportunity, f.user, first, second)
			wantRace(t, firstErr, secondErr, tc.secondCode)
			if n := lineCount(f, opportunity); n != tc.lines {
				t.Fatalf("%d lines, want %d", n, tc.lines)
			}
			if tc.want != "" {
				wantStored(t, f, tc.name, opportunityStateSQL, opportunity, tc.want)
			} else if n := f.setupCount("SELECT count(*) FROM public.opportunities WHERE tenant_id=$1 AND id=$2", opportunity); n != 0 {
				t.Fatal("the opportunity is still there")
			}
		})
	}
}

func TestConcurrentPricebookDeleteAndFirstLine(t *testing.T) {
	for _, deleteFirst := range []bool{true, false} {
		f := newWriteFixture(t)
		s := newLineShop(t, f)
		remove := raceDelete("Pricebook2", s.custom)
		add := raceCreate("OpportunityLineItem", lineData(s.opportunity, s.customEntry, "Quantity", "1", "UnitPrice", "10"))
		const books = "SELECT count(*) FROM public.pricebooks b JOIN public.pricebook_entries e ON e.tenant_id=b.tenant_id AND e.pricebook2_id=b.id WHERE b.tenant_id=$1 AND b.id=$2"
		if deleteFirst {
			firstErr, secondErr := raceOnRow(t, f, bookTable, s.custom, f.user, remove, add)
			// The price is in the recycle bin with its price book (D30-13).
			wantRace(t, firstErr, secondErr, "ENTITY_IS_DELETED")
			wantStored(t, f, "delete first", opportunityStateSQL, s.opportunity, "null none false")
			if n, m := f.setupCount(books, s.custom), lineCount(f, s.opportunity); n != 0 || m != 0 {
				t.Fatalf("delete first: %d price books, %d lines", n, m)
			}
			continue
		}
		firstErr, secondErr := raceOnRow(t, f, bookTable, s.custom, f.user, add, remove)
		wantRace(t, firstErr, secondErr, "DELETE_FAILED")
		wantStored(t, f, "line first", opportunityStateSQL, s.opportunity, "10.00 "+s.custom+" true")
		if n, m := f.setupCount(books, s.custom), lineCount(f, s.opportunity); n != 1 || m != 1 {
			t.Fatalf("line first: %d price books, %d lines", n, m)
		}
	}
}

// The line with the higher id is stored first, so that a cascade without the
// ordered locks would reach it before the held one and deadlock.
func TestConcurrentOpportunityDeleteAndPriceChange(t *testing.T) {
	const low, high = "00k000000000002AAA", "00k000000000009AAA"
	for _, deleteFirst := range []bool{true, false} {
		f := newWriteFixture(t)
		s := newLineShop(t, f)
		pricedLine(t, f, high, s.opportunity, s.entry)
		pricedLine(t, f, low, s.opportunity, s.entry)
		first, second := raceUpdate("PricebookEntry", s.entry, numberData("UnitPrice", "120")), raceDelete("Opportunity", s.opportunity)
		if deleteFirst {
			first, second = second, first
		}
		firstErr, secondErr := raceOnRow(t, f, lineTable, low, f.user, first, second)
		wantRace(t, firstErr, secondErr, "")
		wantStored(t, f, "price", entryStateSQL, s.entry, "120.00 true false")
		if n := f.setupCount("SELECT count(*) FROM public.opportunities WHERE tenant_id=$1 AND id=$2", s.opportunity); n != 0 || lineCount(f, s.opportunity) != 0 {
			t.Fatalf("delete first %v: %d opportunities, %d lines", deleteFirst, n, lineCount(f, s.opportunity))
		}
	}
}

// Each rename waits for the line, and must then use the other's new name.
func TestConcurrentRenames(t *testing.T) {
	for _, opportunityFirst := range []bool{true, false} {
		f := newWriteFixture(t)
		s := newLineShop(t, f)
		line := newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "10")
		first, second := raceUpdate("Product2", s.product, map[string]any{"Name": "Gadget"}), raceUpdate("Opportunity", s.opportunity, map[string]any{"Name": "Big deal"})
		if opportunityFirst {
			first, second = second, first
		}
		firstErr, secondErr := raceOnRow(t, f, lineTable, line, f.user, first, second)
		wantRace(t, firstErr, secondErr, "")
		wantStored(t, f, "both renames", lineNameSQL, line, "Big deal Gadget")
	}
}

// A caller who loses the opportunity while waiting for it is refused.
func TestConcurrentTransferAndLineWrite(t *testing.T) {
	f := newWriteFixture(t)
	s := newLineShop(t, f)
	seller := sharingUser(t, f, "line-seller", "Standard User")
	setOWD(t, f, "Opportunity", "None")
	for _, tc := range []struct {
		name, code string
		write      func(opportunity, line string) productWrite
	}{
		{"create", "INVALID_CROSS_REFERENCE_KEY", func(opportunity, _ string) productWrite {
			return raceCreate("OpportunityLineItem", lineData(opportunity, s.entry, "Quantity", "1", "UnitPrice", "7"))
		}},
		{"update", "NOT_FOUND", func(_, line string) productWrite {
			return raceUpdate("OpportunityLineItem", line, numberData("UnitPrice", "7"))
		}},
		{"delete", "NOT_FOUND", func(_, line string) productWrite { return raceDelete("OpportunityLineItem", line) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opportunity := sharedOpportunity(t, f, seller, "")
			line := newLineItem(t, f, opportunity, s.entry, "Quantity", "1", "UnitPrice", "10")
			transfer := raceUpdate("Opportunity", opportunity, map[string]any{"OwnerId": f.user})
			firstErr, secondErr := raceOnRow(t, f, opportunityTable, opportunity, seller, transfer, tc.write(opportunity, line))
			wantRace(t, firstErr, secondErr, tc.code)
			wantStored(t, f, tc.name, opportunityStateSQL, opportunity, "10.00 "+s.standard+" true")
			wantStored(t, f, tc.name, linePriceSQL, line, "1.00 null 10.00 10.00 10.00000000")
		})
	}
}

// A line copies its product's name and code, so a rename that commits first
// must reach it, and one that waits must find it.
func TestConcurrentProductRenameAndLine(t *testing.T) {
	f := newWriteFixture(t)
	for _, renameFirst := range []bool{true, false} {
		shop := lineShop{standard: standardBook(t, f), product: newProduct(t, f, "Widget")}
		shop.entry = newEntry(t, f, shop.standard, shop.product, "100", false)
		opportunity := mustCreate(t, f, f.user, "Opportunity", opportunityData())
		name := storedText(t, f, "SELECT name FROM opportunities WHERE tenant_id=$1 AND id=$2", opportunity)
		first := raceUpdate("Product2", shop.product, map[string]any{"Name": "Gadget", "ProductCode": "G-1"})
		second := raceCreate("OpportunityLineItem", lineData(opportunity, shop.entry, "Quantity", "1", "UnitPrice", "10"))
		if !renameFirst {
			first, second = second, first
		}
		firstErr, secondErr := raceOnProduct(t, f, shop.product, first, second)
		wantRace(t, firstErr, secondErr, "")
		wantStored(t, f, "line", "SELECT name||' '||product_code FROM opportunity_line_items WHERE tenant_id=$1 AND opportunity_id=$2", opportunity, name+" Gadget G-1")
	}
}
