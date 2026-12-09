package platform

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const (
	storedProductID = "01t000000000001AAA"
	storedEntryID   = "01u000000000001AAA"
)

func standardBook(t *testing.T, f writeFixture) string {
	t.Helper()
	books := queryAs(t, f, f.user, "SELECT Id FROM Pricebook2 WHERE IsStandard = true").Records
	if len(books) != 1 {
		t.Fatal(books)
	}
	return books[0]["Id"].(string)
}

func newPricebook(t *testing.T, f writeFixture, name string) string {
	t.Helper()
	return mustCreate(t, f, f.user, "Pricebook2", map[string]any{"Name": name, "IsActive": true})
}

func newProduct(t *testing.T, f writeFixture, name string) string {
	t.Helper()
	return mustCreate(t, f, f.user, "Product2", map[string]any{"Name": name, "IsActive": true})
}

// entryData is an active entry. An empty price is left out.
func entryData(book, product, price string, useStandard bool) map[string]any {
	data := map[string]any{"Pricebook2Id": book, "Product2Id": product, "IsActive": true, "UseStandardPrice": useStandard}
	if price != "" {
		data["UnitPrice"] = json.Number(price)
	}
	return data
}

func newEntry(t *testing.T, f writeFixture, book, product, price string, useStandard bool) string {
	t.Helper()
	return mustCreate(t, f, f.user, "PricebookEntry", entryData(book, product, price, useStandard))
}

// storedText reads one text value as the database holds it, with the tenant as $1.
func storedText(t *testing.T, f writeFixture, sql string, args ...any) string {
	t.Helper()
	var out string
	if e := f.s.pool.QueryRow(context.Background(), sql, append([]any{f.tenant}, args...)...).Scan(&out); e != nil {
		t.Fatalf("%s: %v", sql, e)
	}
	return out
}

func entryCount(f writeFixture, product string) int {
	f.t.Helper()
	return f.setupCount("SELECT count(*) FROM public.pricebook_entries WHERE tenant_id=$1 AND product2_id=$2", product)
}

func wantProblem(t *testing.T, what string, err error, code, message, fields string) {
	t.Helper()
	var api *APIError
	if !errors.As(err, &api) || api.Code != code || api.Message != message || strings.Join(api.Fields, ",") != fields {
		t.Fatalf("%s: got %v, want %s: %s (%s)", what, err, code, message, fields)
	}
}

func TestProductRenameReachesCopies(t *testing.T) {
	f := newWriteFixture(t)
	opportunity := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	storedLine(t, f, opportunity)
	other := newProduct(t, f, "Other")
	otherEntry := newEntry(t, f, standardBook(t, f), other, "1", false)
	const versions = `SELECT e.xmin::text||' '||l.xmin::text FROM pricebook_entries e JOIN opportunity_line_items l ON l.tenant_id=e.tenant_id AND l.pricebook_entry_id=e.id
		WHERE e.tenant_id=$1 AND e.id=$2`
	before := storedText(t, f, versions, storedEntryID)
	if e := updateAs(t, f, f.user, "Product2", storedProductID, map[string]any{"Description": "New text"}); e != nil {
		t.Fatal(e)
	}
	if after := storedText(t, f, versions, storedEntryID); after != before {
		t.Fatalf("a new description rewrote the copies: %s, was %s", after, before)
	}
	for _, step := range []struct {
		data        map[string]any
		entry, line string
	}{
		{map[string]any{"Name": "Gadget"}, "Gadget|-", "Deal Gadget|-"},
		{map[string]any{"ProductCode": "G-1"}, "Gadget|G-1", "Deal Gadget|G-1"},
		{map[string]any{"Name": "Gizmo", "ProductCode": "G-2"}, "Gizmo|G-2", "Deal Gizmo|G-2"},
		{map[string]any{"ProductCode": nil}, "Gizmo|-", "Deal Gizmo|-"},
	} {
		if e := updateAs(t, f, f.user, "Product2", storedProductID, step.data); e != nil {
			t.Fatal(step.data, e)
		}
		if got := storedText(t, f, "SELECT name||'|'||coalesce(product_code,'-') FROM pricebook_entries WHERE tenant_id=$1 AND id=$2", storedEntryID); got != step.entry {
			t.Errorf("%v: entry %q, want %q", step.data, got, step.entry)
		}
		if got := storedText(t, f, "SELECT name||'|'||coalesce(product_code,'-') FROM opportunity_line_items WHERE tenant_id=$1 AND id=$2", lineItemID); got != step.line {
			t.Errorf("%v: line %q, want %q", step.data, got, step.line)
		}
	}
	if got := storedText(t, f, "SELECT name FROM pricebook_entries WHERE tenant_id=$1 AND id=$2", otherEntry); got != "Other" {
		t.Errorf("another product's entry is now %q", got)
	}
}

func TestProductDelete(t *testing.T) {
	f := newWriteFixture(t)
	opportunity := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	storedLine(t, f, opportunity)
	wantProblem(t, "used product", deleteAs(t, f, f.user, "Product2", storedProductID), "DELETE_FAILED", "Record is referenced by another record", "")
	if n := f.setupCount(`SELECT count(*) FROM public.products pr JOIN public.pricebook_entries e ON e.tenant_id=pr.tenant_id AND e.product2_id=pr.id
		JOIN public.opportunity_line_items l ON l.tenant_id=e.tenant_id AND l.pricebook_entry_id=e.id WHERE pr.tenant_id=$1 AND pr.id=$2`, storedProductID); n != 1 {
		t.Fatalf("the refused delete left %d lines with entry and product", n)
	}
	unused := newProduct(t, f, "Unused")
	newEntry(t, f, standardBook(t, f), unused, "10", false)
	newEntry(t, f, newPricebook(t, f, "Custom"), unused, "9", false)
	if e := deleteAs(t, f, f.user, "Product2", unused); e != nil {
		t.Fatal(e)
	}
	if n := entryCount(f, unused); n != 0 {
		t.Fatalf("%d entries left", n)
	}
	if n := entryCount(f, storedProductID); n != 1 {
		t.Fatalf("another product has %d entries", n)
	}
	wantCode(t, "deleted twice", deleteAs(t, f, f.user, "Product2", unused), "ENTITY_IS_DELETED") // D30-13
	wantCode(t, "malformed id", deleteAs(t, f, f.user, "Product2", "bad"), "NOT_FOUND")
}

func TestStandardPricebookKept(t *testing.T) {
	f := newWriteFixture(t)
	book := standardBook(t, f)
	if e := updateAs(t, f, f.user, "Pricebook2", book, map[string]any{"Name": "List prices", "IsActive": false}); e != nil {
		t.Fatal(e)
	}
	wantProblem(t, "standard price book", deleteAs(t, f, f.user, "Pricebook2", book), "DELETE_FAILED", "The standard price book cannot be deleted", "")
	if got := storedText(t, f, "SELECT name||' '||is_active::text||' '||is_standard::text FROM pricebooks WHERE tenant_id=$1 AND id=$2", book); got != "List prices false true" {
		t.Fatal(got)
	}
	code, out := f.do("POST", "sobjects/Pricebook2", `{"Name":"Second","IsStandard":true}`, false)
	wantFailure(t, "create with IsStandard", code, out, 400, "INVALID_FIELD_FOR_INSERT_UPDATE")
	wantFields(t, "create with IsStandard", out, "IsStandard")
	custom := newPricebook(t, f, "Custom")
	code, out = f.do("PATCH", "sobjects/Pricebook2/"+custom, `{"IsStandard":true}`, false)
	wantFailure(t, "update of IsStandard", code, out, 400, "INVALID_FIELD_FOR_INSERT_UPDATE")
	wantFields(t, "update of IsStandard", out, "IsStandard")
}

func TestPricebookDelete(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	used, unused, product := newPricebook(t, f, "Used"), newPricebook(t, f, "Unused"), newProduct(t, f, "Widget")
	newEntry(t, f, standardBook(t, f), product, "10", false)
	newEntry(t, f, used, product, "9", false)
	newEntry(t, f, unused, product, "8", false)
	data := opportunityData()
	data["Pricebook2Id"] = used
	opportunity := mustCreate(t, f, f.user, "Opportunity", data)

	// The refusal must not wait for an opportunity that another write holds.
	holder, e := f.s.pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer holder.Rollback(ctx)
	var locked string
	if e = holder.QueryRow(ctx, "SELECT id FROM opportunities WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.tenant, opportunity).Scan(&locked); e != nil {
		t.Fatal(e)
	}
	e = as(t, f, f.user, func(s *Store, p Principal) error {
		if _, e := s.tx.Exec(ctx, "SET LOCAL lock_timeout='2s'"); e != nil {
			return e
		}
		return s.recordTx(p).Delete(ctx, "Pricebook2", used)
	})
	wantProblem(t, "used price book", e, "DELETE_FAILED", "Record is referenced by another record", "")
	if e = holder.Rollback(ctx); e != nil {
		t.Fatal(e)
	}
	if n := entryCount(f, product); n != 3 {
		t.Fatalf("the refused delete left %d entries", n)
	}
	if e = deleteAs(t, f, f.user, "Pricebook2", unused); e != nil {
		t.Fatal(e)
	}
	if n := f.setupCount("SELECT count(*) FROM public.pricebook_entries WHERE tenant_id=$1 AND pricebook2_id=$2", unused); n != 0 || entryCount(f, product) != 2 {
		t.Fatalf("%d entries of the deleted price book, %d of the product", n, entryCount(f, product))
	}
	wantCode(t, "deleted twice", deleteAs(t, f, f.user, "Pricebook2", unused), "ENTITY_IS_DELETED") // D30-13
}
