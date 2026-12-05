package platform

import (
	"encoding/json"
	"strings"
	"testing"
)

// The queries of the app's line item form and of its related lists
// (web/src/records/line-item.ts and layout.ts), as a seller sends them.
func TestLineItemFormQueries(t *testing.T) {
	f := newWriteFixture(t)
	seller := sharingUser(t, f, "line-form", "Standard User")
	s := newLineShop(t, f)
	newLineItem(t, f, s.opportunity, s.customEntry, "Quantity", "2", "UnitPrice", "90")
	inactive := newProduct(t, f, "Retired")
	newEntry(t, f, s.standard, inactive, "5", false)
	retired := newEntry(t, f, s.custom, inactive, "5", false)
	if e := updateAs(t, f, f.user, "PricebookEntry", retired, map[string]any{"IsActive": false}); e != nil {
		t.Fatal(e)
	}
	query := func(q string, rows int, want ...string) {
		t.Helper()
		res := queryAs(t, f, seller, q)
		raw, e := json.Marshal(res)
		if e != nil || res.TotalSize != rows {
			t.Errorf("%s: %d rows, want %d: %s (%v)", q, res.TotalSize, rows, raw, e)
		}
		for _, text := range want {
			if !strings.Contains(string(raw), text) {
				t.Errorf("%s: no %s in %s", q, text, raw)
			}
		}
	}
	const entries = "SELECT Id,Name,Pricebook2.Name,ProductCode,UnitPrice FROM PricebookEntry WHERE IsActive = true AND Pricebook2.IsActive = true"
	query("SELECT Pricebook2Id FROM Opportunity WHERE Id = '"+s.opportunity+"'", 1, s.custom)
	query(entries+" AND Pricebook2Id = '"+s.custom+"' ORDER BY Name, Id LIMIT 200", 1, s.customEntry, `"UnitPrice":90`, `"ProductCode":"W-1"`)
	query(entries+" ORDER BY Name, Id LIMIT 200", 3, s.entry, s.customEntry, `"Name":"Standard Price Book"`, `"Name":"Custom"`)
	query("SELECT Id,Pricebook2Id,UnitPrice,UseStandardPrice,IsActive,Pricebook2.Name FROM PricebookEntry WHERE Product2Id = '"+s.product+"' ORDER BY Pricebook2Id NULLS LAST, Id LIMIT 5", 2, s.entry, s.customEntry)
	query("SELECT Id,Product2Id,ProductCode,UnitPrice,UseStandardPrice,IsActive,Product2.Name FROM PricebookEntry WHERE Pricebook2Id = '"+s.custom+"' ORDER BY Name NULLS LAST, Id LIMIT 5", 2, s.customEntry, retired)
	query("SELECT Id,Name,Quantity,UnitPrice,TotalPrice FROM OpportunityLineItem WHERE OpportunityId = '"+s.opportunity+"' ORDER BY Name NULLS LAST, Id LIMIT 5", 1, `"TotalPrice":180`)

	// An inactive price book offers nothing.
	if e := updateAs(t, f, f.user, "Pricebook2", s.custom, map[string]any{"IsActive": false}); e != nil {
		t.Fatal(e)
	}
	query(entries+" AND Pricebook2Id = '"+s.custom+"' ORDER BY Name, Id LIMIT 200", 0)
}
