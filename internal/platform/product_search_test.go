package platform

import (
	"context"
	"slices"
	"testing"

	"salescompel/internal/search"
)

const builtinProductViews = `AllPriceBooks ["Name", "IsActive", "IsStandard"]; AllProducts ["Name", "ProductCode", "IsActive", "Family", "StockKeepingUnit"]; ` +
	`RecentlyViewedPriceBooks ["Name", "IsActive", "IsStandard"]; RecentlyViewedProducts ["Name", "ProductCode", "IsActive", "Family", "StockKeepingUnit"]`

// Products and price books are searchable; their entries and the line items
// are found through them, like contact roles.
func TestProductSearchFollowsWrites(t *testing.T) {
	f := newWriteFixture(t)
	seller := sharingUser(t, f, "product-search", "Standard User")
	found := func(term, object, id string, want bool) {
		t.Helper()
		ids := searchIDs(searchAs(t, f, seller, term, search.FieldClass(""), "SELECT Id FROM "+object))
		if slices.Contains(ids, id) != want {
			t.Errorf("%s in %s: %v, want %s %v", term, object, ids, id, want)
		}
	}
	// The seeded standard price book is found without a backfill.
	found("standard", "Pricebook2", standardBook(t, f), true)
	s := newLineShop(t, f)
	newLineItem(t, f, s.opportunity, s.entry, "Quantity", "1", "UnitPrice", "5")
	found("widget", "Product2", s.product, true)
	found("custom", "Pricebook2", s.custom, true)
	if e := updateAs(t, f, f.user, "Product2", s.product, map[string]any{"Name": "Gadget"}); e != nil {
		t.Fatal(e)
	}
	found("widget", "Product2", s.product, false)
	found("gadget", "Product2", s.product, true)
	// The renamed copies on entries and lines never reach the index.
	var terms int
	if e := f.s.pool.QueryRow(context.Background(), "SELECT count(*) FROM sc_search.field_terms WHERE tenant_id=$1 AND left(record_id,3) IN ('01u','00k')", f.tenant).Scan(&terms); e != nil || terms != 0 {
		t.Fatalf("%d terms of entries and lines (%v)", terms, e)
	}
	wantCode(t, "delete a used product", deleteAs(t, f, f.user, "Product2", s.product), "DELETE_FAILED")
	found("gadget", "Product2", s.product, true)
	for _, r := range [][2]string{{"Opportunity", s.opportunity}, {"Product2", s.product}, {"Pricebook2", s.custom}} {
		if e := deleteAs(t, f, f.user, r[0], r[1]); e != nil {
			t.Fatal(r, e)
		}
		if n := searchCount(t, f.s.pool, f.tenant, r[1]); n != 0 {
			t.Errorf("%s left %d terms", r[0], n)
		}
	}
	// Built-in views exist, with the columns of the page layout. Objects without
	// an owner have no "My" view.
	var views string
	if e := f.s.pool.QueryRow(context.Background(), "SELECT string_agg(v.developer_name||' '||v.columns::text,'; ' ORDER BY v.developer_name) FROM sc_ui.list_views v JOIN sc_catalog.objects o ON o.tenant_id=v.tenant_id AND o.id=v.object_id WHERE v.tenant_id=$1 AND o.api_name IN ('Product2','Pricebook2')", f.tenant).Scan(&views); e != nil || views != builtinProductViews {
		t.Fatalf("built-in views %s (%v)", views, e)
	}
}
