package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"testing"
)

const (
	entryStateSQL  = "SELECT coalesce(unit_price::text,'null')||' '||is_active::text||' '||use_standard_price::text FROM pricebook_entries WHERE tenant_id=$1 AND id=$2"
	lineStateSQL   = "SELECT list_price::text||' '||unit_price::text||' '||total_price::text||' '||total_exact::text FROM opportunity_line_items WHERE tenant_id=$1 AND id=$2"
	noStandard     = "STANDARD_PRICE_NOT_DEFINED"
	integrityError = "FIELD_INTEGRITY_EXCEPTION"
	requiredError  = "REQUIRED_FIELD_MISSING"
)

// entryMessages are the full answers behind the codes of the two rule tables.
var entryMessages = map[string][2]string{
	noStandard:     {"The product needs an active standard price first", ""},
	requiredError:  {"Required value is missing", "UnitPrice"},
	integrityError: {"Price cannot be negative", "UnitPrice"},
}

func TestPricebookEntryCreateRules(t *testing.T) {
	f := newWriteFixture(t)
	standard, custom := standardBook(t, f), newPricebook(t, f, "Custom")
	n := func(s string) any { return json.Number(s) }
	for i, tc := range []struct {
		name     string
		standard string // "", active or inactive: the product's standard entry of 100.00
		custom   bool
		data     map[string]any
		want     string // the stored state or an error code
	}{
		{"standard", "", false, map[string]any{"UnitPrice": n("100"), "IsActive": true}, "100.00 true false"},
		{"standard drops UseStandardPrice", "", false, map[string]any{"UnitPrice": n("100"), "UseStandardPrice": true}, "100.00 false false"},
		{"standard without a price", "", false, map[string]any{"UseStandardPrice": true}, requiredError},
		{"standard with a null price", "", false, map[string]any{"UnitPrice": nil}, requiredError},
		{"standard with an empty price", "", false, map[string]any{"UnitPrice": ""}, requiredError},
		{"custom", "active", true, map[string]any{"UnitPrice": n("90"), "IsActive": true}, "90.00 true false"},
		{"custom without a price", "active", true, map[string]any{"IsActive": true}, requiredError},
		{"custom without a standard entry", "", true, map[string]any{"UnitPrice": n("90"), "IsActive": true}, noStandard},
		{"inactive custom without a standard entry", "", true, map[string]any{"UnitPrice": n("90")}, noStandard},
		{"custom with an inactive standard entry", "inactive", true, map[string]any{"UnitPrice": n("90"), "IsActive": true}, noStandard},
		{"inactive custom with an inactive standard entry", "inactive", true, map[string]any{"UnitPrice": n("90")}, noStandard},
		{"standard price replaces the sent one", "active", true, map[string]any{"UnitPrice": n("80"), "UseStandardPrice": true}, "100.00 false true"},
		{"standard price fills a missing one", "active", true, map[string]any{"UseStandardPrice": true}, "100.00 false true"},
		{"standard price fills a null one", "active", true, map[string]any{"UnitPrice": nil, "UseStandardPrice": true}, "100.00 false true"},
		{"negative", "", false, map[string]any{"UnitPrice": n("-0.01")}, integrityError},
		{"negative on a custom entry", "active", true, map[string]any{"UnitPrice": n("-0.01")}, integrityError},
		{"negative that would be replaced", "active", true, map[string]any{"UnitPrice": n("-0.01"), "UseStandardPrice": true}, integrityError},
		{"rounds down to zero", "", false, map[string]any{"UnitPrice": n("0.004")}, "0.00 false false"},
		{"rounds up to zero", "", false, map[string]any{"UnitPrice": n("-0.004")}, "0.00 false false"},
		{"rounds to a negative price", "", false, map[string]any{"UnitPrice": n("-0.005")}, integrityError},
		{"beyond a float", "", false, map[string]any{"UnitPrice": n("9007199254740993.01")}, "9007199254740993.01 false false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := fmt.Sprintf("Widget %d", i)
			product := mustCreate(t, f, f.user, "Product2", map[string]any{"Name": name, "ProductCode": "W-1"})
			if tc.standard != "" {
				entry := entryData(standard, product, "100", false)
				entry["IsActive"] = tc.standard == "active"
				mustCreate(t, f, f.user, "PricebookEntry", entry)
			}
			existing := entryCount(f, product)
			data := maps.Clone(tc.data)
			data["Product2Id"], data["Pricebook2Id"] = product, standard
			if tc.custom {
				data["Pricebook2Id"] = custom
			}
			id, e := createAs(t, f, f.user, "PricebookEntry", data)
			if answer, refused := entryMessages[tc.want]; refused {
				wantProblem(t, tc.name, e, tc.want, answer[0], answer[1])
				if got := entryCount(f, product); got != existing {
					t.Fatalf("%d entries, had %d", got, existing)
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			if got := storedText(t, f, entryStateSQL, id); got != tc.want {
				t.Fatalf("stored %q, want %q", got, tc.want)
			}
			if got := storedText(t, f, "SELECT name||' '||product_code FROM pricebook_entries WHERE tenant_id=$1 AND id=$2", id); got != name+" W-1" {
				t.Fatalf("copies %q", got)
			}
		})
	}
}

func TestPricebookEntryUnique(t *testing.T) {
	f := newWriteFixture(t)
	standard, product := standardBook(t, f), newProduct(t, f, "Widget")
	newEntry(t, f, standard, product, "100", false)
	second := entryData(standard, product, "90", false)
	second["IsActive"] = false
	_, e := createAs(t, f, f.user, "PricebookEntry", second)
	wantCode(t, "second entry", e, "DUPLICATE_VALUE")
	newEntry(t, f, newPricebook(t, f, "Custom"), product, "90", false)
}

func TestPricebookEntryUpdateRules(t *testing.T) {
	f := newWriteFixture(t)
	standard, custom := standardBook(t, f), newPricebook(t, f, "Custom")
	n := func(s string) any { return json.Number(s) }
	const empty = "Price cannot be empty"
	follows := map[string]any{"UseStandardPrice": true, "IsActive": true}
	own := map[string]any{"UnitPrice": n("90"), "IsActive": true}
	inactive := map[string]any{"UnitPrice": n("90")}
	for _, tc := range []struct {
		name        string
		entry       map[string]any // the custom entry, or nil to update the standard one
		deactivated bool           // the standard entry is inactive by then
		data        map[string]any
		want        string // the stored state, an error code or a message
	}{
		{"UseStandardPrice on a standard entry", nil, false, map[string]any{"UseStandardPrice": true}, "100.00 true false"},
		{"standard price", nil, false, map[string]any{"UnitPrice": n("120.5")}, "120.50 true false"},
		{"negative standard price", nil, false, map[string]any{"UnitPrice": n("-0.01")}, integrityError},
		{"null standard price", nil, false, map[string]any{"UnitPrice": nil}, empty},
		{"activated", inactive, false, map[string]any{"IsActive": true}, "90.00 true false"},
		{"activated without an active standard entry", inactive, true, map[string]any{"IsActive": true}, noStandard},
		{"already active", own, true, map[string]any{"IsActive": true}, "90.00 true false"},
		{"deactivated", own, true, map[string]any{"IsActive": false}, "90.00 false false"},
		{"own price with an inactive standard entry", own, true, map[string]any{"UnitPrice": n("95")}, "95.00 true false"},
		{"nothing sent about the price", own, false, map[string]any{"IsActive": false}, "90.00 false false"},
		{"sent price on an entry that follows", follows, false, map[string]any{"UnitPrice": n("80")}, "100.00 true true"},
		{"negative price on an entry that follows", follows, false, map[string]any{"UnitPrice": n("-0.01")}, integrityError},
		{"switched on with a negative price", own, false, map[string]any{"UseStandardPrice": true, "UnitPrice": n("-0.01")}, integrityError},
		{"null price on an entry that follows", follows, false, map[string]any{"UnitPrice": nil}, "100.00 true true"},
		{"switched on", own, false, map[string]any{"UseStandardPrice": true}, "100.00 true true"},
		{"switched on with a price", own, false, map[string]any{"UseStandardPrice": true, "UnitPrice": n("80")}, "100.00 true true"},
		{"switched on with an inactive standard entry", own, true, map[string]any{"UseStandardPrice": true}, "100.00 true true"},
		{"switched on and activated with an inactive standard entry", inactive, true, map[string]any{"UseStandardPrice": true, "IsActive": true}, noStandard},
		{"switched off", follows, false, map[string]any{"UseStandardPrice": false}, "100.00 true false"},
		{"switched off with a price", follows, false, map[string]any{"UseStandardPrice": false, "UnitPrice": n("70")}, "70.00 true false"},
		{"switched off with a null price", follows, false, map[string]any{"UseStandardPrice": false, "UnitPrice": nil}, empty},
		{"null price", own, false, map[string]any{"UnitPrice": nil}, empty},
		{"empty price", own, false, map[string]any{"UnitPrice": ""}, empty},
		{"negative price", own, false, map[string]any{"UnitPrice": n("-0.01")}, integrityError},
		{"rounds up to zero", own, false, map[string]any{"UnitPrice": n("-0.004")}, "0.00 true false"},
		{"rounds down to zero", own, false, map[string]any{"UnitPrice": n("0.004")}, "0.00 true false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			product := newProduct(t, f, "Widget")
			first := newEntry(t, f, standard, product, "100", false)
			id := first
			if tc.entry != nil {
				data := maps.Clone(tc.entry)
				data["Product2Id"], data["Pricebook2Id"] = product, custom
				id = mustCreate(t, f, f.user, "PricebookEntry", data)
			}
			if tc.deactivated {
				if e := updateAs(t, f, f.user, "PricebookEntry", first, map[string]any{"IsActive": false}); e != nil {
					t.Fatal(e)
				}
			}
			before := storedText(t, f, entryStateSQL, id)
			e := updateAs(t, f, f.user, "PricebookEntry", id, tc.data)
			answer, refused := entryMessages[tc.want]
			if refused {
				wantProblem(t, tc.name, e, tc.want, answer[0], answer[1])
			} else if tc.want == empty {
				wantProblem(t, tc.name, e, integrityError, empty, "UnitPrice")
			} else if e != nil {
				t.Fatal(e)
			}
			want := tc.want
			if refused || want == empty {
				want = before
			}
			if got := storedText(t, f, entryStateSQL, id); got != want {
				t.Fatalf("stored %q, want %q", got, want)
			}
		})
	}
	wantCode(t, "unknown entry", updateAs(t, f, f.user, "PricebookEntry", "01u000000000999AAA", map[string]any{"IsActive": true}), "NOT_FOUND")
}

// The service never leaves a custom entry without its standard one, so this
// one is stored directly.
func TestPricebookEntrySwitchNeedsStandardEntry(t *testing.T) {
	f := newWriteFixture(t)
	custom, product := newPricebook(t, f, "Custom"), newProduct(t, f, "Widget")
	if _, e := f.s.pool.Exec(context.Background(), "INSERT INTO pricebook_entries(tenant_id,id,pricebook2_id,product2_id,name,unit_price,is_active) VALUES($1,$2,$3,$4,'Widget',90,true)", f.tenant, storedEntryID, custom, product); e != nil {
		t.Fatal(e)
	}
	wantCode(t, "switched on", updateAs(t, f, f.user, "PricebookEntry", storedEntryID, map[string]any{"UseStandardPrice": true}), noStandard)
	if got := storedText(t, f, entryStateSQL, storedEntryID); got != "90.00 true false" {
		t.Fatal(got)
	}
}

// pricedLine stores a line whose total cannot be derived from its other values,
// so that any recalculation shows.
func pricedLine(t *testing.T, f writeFixture, id, opportunity, entry string) {
	t.Helper()
	if _, e := f.s.pool.Exec(context.Background(), `INSERT INTO opportunity_line_items(tenant_id,id,opportunity_id,pricebook_entry_id,product2_id,name,quantity,list_price,unit_price,total_price,total_exact)
		SELECT tenant_id,$2,$3,id,product2_id,'Line',3,unit_price,42,10,10.00000001 FROM pricebook_entries WHERE tenant_id=$1 AND id=$4`, f.tenant, id, opportunity, entry); e != nil {
		t.Fatal(e)
	}
}

func TestEntryPriceChangeReachesFollowersAndLines(t *testing.T) {
	f := newWriteFixture(t)
	const lineStandard, lineFollower, lineOwn = "00k000000000002AAA", "00k000000000003AAA", "00k000000000004AAA"
	standard, custom, second := standardBook(t, f), newPricebook(t, f, "Custom"), newPricebook(t, f, "Second")
	product, other := newProduct(t, f, "Widget"), newProduct(t, f, "Other")
	first := newEntry(t, f, standard, product, "100", false)
	follower, own := newEntry(t, f, custom, product, "80", true), newEntry(t, f, second, product, "90", false)
	newEntry(t, f, standard, other, "100", false)
	otherFollower := newEntry(t, f, custom, other, "", true)
	opportunity := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	pricedLine(t, f, lineStandard, opportunity, first)
	pricedLine(t, f, lineFollower, opportunity, follower)
	pricedLine(t, f, lineOwn, opportunity, own)
	check := func(step string, want map[string]string) {
		t.Helper()
		for id, price := range want {
			sql := lineStateSQL
			switch id {
			case follower, otherFollower:
				sql, price = entryStateSQL, price+" true true"
			case first, own:
				sql, price = entryStateSQL, price+" true false"
			default:
				price += " 42.00 10.00 10.00000001"
			}
			if got := storedText(t, f, sql, id); got != price {
				t.Errorf("%s: %s is %q, want %q", step, id, got, price)
			}
		}
	}
	check("created", map[string]string{first: "100.00", follower: "100.00", own: "90.00", lineStandard: "100.00", lineFollower: "100.00", lineOwn: "90.00", otherFollower: "100.00"})
	if e := updateAs(t, f, f.user, "PricebookEntry", first, map[string]any{"UnitPrice": json.Number("120.50")}); e != nil {
		t.Fatal(e)
	}
	check("standard price", map[string]string{first: "120.50", follower: "120.50", own: "90.00", lineStandard: "120.50", lineFollower: "120.50", lineOwn: "90.00", otherFollower: "100.00"})
	if e := updateAs(t, f, f.user, "PricebookEntry", own, map[string]any{"UnitPrice": json.Number("95")}); e != nil {
		t.Fatal(e)
	}
	check("custom price", map[string]string{first: "120.50", follower: "120.50", own: "95.00", lineStandard: "120.50", lineFollower: "120.50", lineOwn: "95.00", otherFollower: "100.00"})
}

func TestStandardEntryDelete(t *testing.T) {
	f := newWriteFixture(t)
	standard, custom, second := standardBook(t, f), newPricebook(t, f, "Custom"), newPricebook(t, f, "Second")
	product, other := newProduct(t, f, "Widget"), newProduct(t, f, "Other")
	first := newEntry(t, f, standard, product, "100", false)
	used, unused := newEntry(t, f, custom, product, "90", false), newEntry(t, f, second, product, "80", false)
	newEntry(t, f, standard, other, "100", false)
	newEntry(t, f, custom, other, "90", false)
	opportunity := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	pricedLine(t, f, lineItemID, opportunity, used)
	kept := func(step string, want int) {
		t.Helper()
		if n, m := entryCount(f, product), entryCount(f, other); n != want || m != 2 {
			t.Fatalf("%s: %d entries, want %d; another product has %d", step, n, want, m)
		}
	}

	const referenced = "Record is referenced by another record"
	wantProblem(t, "used custom entry", deleteAs(t, f, f.user, "PricebookEntry", used), "DELETE_FAILED", referenced, "")
	code, out := f.do("DELETE", "sobjects/PricebookEntry/"+first, "", false)
	wantFailure(t, "standard entry with a used custom one", code, out, 400, "DELETE_FAILED")
	kept("single delete", 3)
	code, out = f.do("DELETE", "composite/sobjects?ids="+first+","+f.account+"&allOrNone=false", "", false)
	items, _ := out.([]any)
	if code != 200 || len(items) != 2 {
		t.Fatal(code, out)
	}
	refused, _ := items[0].(map[string]any)
	deleted, _ := items[1].(map[string]any)
	if refused["success"] != false || itemCode(refused) != "DELETE_FAILED" || deleted["success"] != true {
		t.Fatal(out)
	}
	kept("Collections delete", 3)
	if n := f.setupCount("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND id=$2", f.account); n != 0 {
		t.Fatal("the unrelated record is still there")
	}

	if e := deleteAs(t, f, f.user, "PricebookEntry", unused); e != nil {
		t.Fatal(e)
	}
	kept("custom entry", 2)
	if _, e := f.s.pool.Exec(context.Background(), "DELETE FROM opportunity_line_items WHERE tenant_id=$1", f.tenant); e != nil {
		t.Fatal(e)
	}
	if e := deleteAs(t, f, f.user, "PricebookEntry", first); e != nil {
		t.Fatal(e)
	}
	kept("standard entry", 0)
	wantCode(t, "deleted with the standard entry", deleteAs(t, f, f.user, "PricebookEntry", used), "ENTITY_IS_DELETED") // D30-13
	wantCode(t, "malformed id", deleteAs(t, f, f.user, "PricebookEntry", "bad"), "NOT_FOUND")
}

// Here the custom entries are already gone when the standard one is refused.
func TestUsedStandardEntryDeleteLeavesEveryEntry(t *testing.T) {
	f := newWriteFixture(t)
	product := newProduct(t, f, "Widget")
	first := newEntry(t, f, standardBook(t, f), product, "100", false)
	newEntry(t, f, newPricebook(t, f, "Custom"), product, "90", false)
	newEntry(t, f, newPricebook(t, f, "Second"), product, "", true)
	pricedLine(t, f, lineItemID, mustCreate(t, f, f.user, "Opportunity", opportunityData()), first)
	code, out := f.do("DELETE", "sobjects/PricebookEntry/"+first, "", false)
	wantFailure(t, "used standard entry", code, out, 400, "DELETE_FAILED")
	if n := entryCount(f, product); n != 3 {
		t.Fatalf("single delete: %d entries, want 3", n)
	}
	code, out = f.do("DELETE", "composite/sobjects?ids="+first+","+f.account+"&allOrNone=false", "", false)
	items, _ := out.([]any)
	if code != 200 || len(items) != 2 {
		t.Fatal(code, out)
	}
	refused, _ := items[0].(map[string]any)
	deleted, _ := items[1].(map[string]any)
	if refused["success"] != false || itemCode(refused) != "DELETE_FAILED" || deleted["success"] != true {
		t.Fatal(out)
	}
	if n := entryCount(f, product); n != 3 {
		t.Fatalf("Collections delete: %d entries, want 3", n)
	}
}

func TestStandardUserCannotWriteCatalog(t *testing.T) {
	f := newWriteFixture(t)
	std := sharingUser(t, f, "catalog-std", "Standard User")
	standard, custom, product := standardBook(t, f), newPricebook(t, f, "Custom"), newProduct(t, f, "Widget")
	entry := newEntry(t, f, standard, product, "100", false)
	for _, tc := range []struct {
		object, id string
		data       map[string]any
	}{
		{"Product2", product, map[string]any{"Name": "Mine"}},
		{"Pricebook2", custom, map[string]any{"Name": "Mine"}},
		{"PricebookEntry", entry, map[string]any{"Pricebook2Id": custom, "Product2Id": product, "IsActive": false}},
	} {
		_, e := createAs(t, f, std, tc.object, tc.data)
		wantCode(t, "create "+tc.object, e, "INSUFFICIENT_ACCESS_OR_READONLY")
		wantCode(t, "update "+tc.object, updateAs(t, f, std, tc.object, tc.id, map[string]any{"IsActive": false}), "INSUFFICIENT_ACCESS_OR_READONLY")
		wantCode(t, "delete "+tc.object, deleteAs(t, f, std, tc.object, tc.id), "INSUFFICIENT_ACCESS_OR_READONLY")
	}
	if got := storedText(t, f, entryStateSQL, entry); got != "100.00 true false" {
		t.Fatal(got)
	}
}

// A lookup target that the caller cannot read answers like an unknown one.
func TestHiddenCatalogLookups(t *testing.T) {
	f := newWriteFixture(t)
	const unknownProduct, unknownBook = "01t000000000999AAA", "01s000000000999AAA"
	const unavailable = "Relationship is unavailable or still referenced"
	maker := sharingUser(t, f, "entry-maker", "Standard User")
	set := f.created("PermissionSet", `{"Name":"Entry_Maker","Label":"Entry maker"}`)
	f.created("ObjectPermissions", `{"ParentId":"`+set+`","SobjectType":"PricebookEntry","PermissionsRead":true,"PermissionsCreate":true}`)
	f.created("FieldPermissions", `{"ParentId":"`+set+`","SobjectType":"PricebookEntry","Field":"PricebookEntry.UnitPrice","PermissionsRead":true,"PermissionsEdit":true}`)
	f.created("PermissionSetAssignment", `{"AssigneeId":"`+maker+`","PermissionSetId":"`+set+`"}`)
	standard, product := standardBook(t, f), newProduct(t, f, "Widget")
	refusedEntry := func(what, user, book, product, field string) {
		t.Helper()
		_, e := createAs(t, f, user, "PricebookEntry", entryData(book, product, "5", false))
		wantProblem(t, what, e, "INVALID_CROSS_REFERENCE_KEY", unavailable, field)
	}
	mustCreate(t, f, maker, "PricebookEntry", entryData(standard, newProduct(t, f, "Readable"), "5", false))
	refusedEntry("unknown product", maker, standard, unknownProduct, "Product2Id")
	refusedEntry("unknown price book", maker, unknownBook, product, "Pricebook2Id")
	f.revoke("Standard User", "Product2")
	refusedEntry("hidden product", maker, standard, product, "Product2Id")
	refusedEntry("unknown product without Read", maker, standard, unknownProduct, "Product2Id")

	opportunity := mustCreate(t, f, maker, "Opportunity", opportunityData())
	refusedOpportunity := func(what, book string) {
		t.Helper()
		data := opportunityData()
		data["Pricebook2Id"] = book
		_, e := createAs(t, f, maker, "Opportunity", data)
		wantProblem(t, what+", create", e, "INVALID_CROSS_REFERENCE_KEY", unavailable, "Pricebook2Id")
		for _, data := range []map[string]any{{"Pricebook2Id": book}, {"Pricebook2Id": book, "StageName": "Propose"}} {
			wantProblem(t, what+", update", updateAs(t, f, maker, "Opportunity", opportunity, data), "INVALID_CROSS_REFERENCE_KEY", unavailable, "Pricebook2Id")
		}
	}
	refusedOpportunity("unknown price book", unknownBook)
	if e := updateAs(t, f, maker, "Opportunity", opportunity, map[string]any{"Pricebook2Id": standard}); e != nil {
		t.Fatal(e)
	}
	f.revoke("Standard User", "Pricebook2")
	refusedOpportunity("hidden price book", standard)
	refusedOpportunity("unknown price book without Read", unknownBook)
	refusedEntry("hidden price book", maker, standard, product, "Pricebook2Id")
	if e := updateAs(t, f, maker, "Opportunity", opportunity, map[string]any{"Pricebook2Id": nil}); e != nil {
		t.Fatalf("clearing the price book: %v", e)
	}
}
