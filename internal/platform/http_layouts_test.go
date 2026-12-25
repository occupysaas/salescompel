package platform

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/layout"
	"salescompel/internal/metadata"
)

func layoutResponse(t *testing.T, f readFixture) map[string]any {
	t.Helper()
	code, body := f.do("GET", "sobjects/Account/describe/layouts", "", false)
	if code != 200 {
		t.Fatalf("describe/layouts: %d %v", code, body)
	}
	return body.(map[string]any)
}

func TestDescribeLayoutsShape(t *testing.T) {
	f := newReadFixture(t)
	response := layoutResponse(t, f)
	layouts := response["layouts"].([]any)
	if len(layouts) != 1 || response["recordTypeSelectorRequired"] != false {
		t.Fatal(response)
	}
	l := layouts[0].(map[string]any)
	if id, _ := l["id"].(string); len(id) != 18 || !strings.HasPrefix(id, "00h") {
		t.Fatal(l)
	}
	sections := l["detailLayoutSections"].([]any)
	section := sections[0].(map[string]any)
	if section["heading"] != "Account Information" || section["columns"] != float64(2) || section["rows"] != float64(7) || section["useHeading"] != true {
		t.Fatal(section)
	}
	item := section["layoutRows"].([]any)[0].(map[string]any)["layoutItems"].([]any)[0].(map[string]any)
	component := item["layoutComponents"].([]any)[0].(map[string]any)
	if component["type"] != "Field" || component["value"] != "Name" || item["label"] != "Name" || item["editableForNew"] != true || item["editableForUpdate"] != true || item["required"] != true || item["placeholder"] != false {
		t.Fatal(item)
	}
	if len(l["editLayoutSections"].([]any)) != 0 {
		t.Fatal(l)
	}
	related := l["relatedLists"].([]any)[0].(map[string]any)
	if related["name"] != "Contacts" || related["label"] != "Contacts" || related["sobject"] != "Contact" || related["field"] != "AccountId" || related["limitRows"] != float64(5) {
		t.Fatal(related)
	}
	col := related["columns"].([]any)[0].(map[string]any)
	if col["field"] != "Contact.Name" || col["name"] != "Name" || col["label"] != "Full Name" {
		t.Fatal(col)
	}
	sort := related["sort"].([]any)[0].(map[string]any)
	if sort["column"] != "Name" || sort["ascending"] != true {
		t.Fatal(sort)
	}
	mappings := response["recordTypeMappings"].([]any)
	if len(mappings) != 1 {
		t.Fatal(mappings)
	}
	m := mappings[0].(map[string]any)
	if m["recordTypeId"] != "012000000000000AAA" || m["layoutId"] != l["id"] || m["name"] != "Master" || m["available"] != true || m["defaultRecordTypeMapping"] != true {
		t.Fatal(m)
	}
}

func TestLayoutSkipsMissingAndUnreadableItems(t *testing.T) {
	f := newReadFixture(t)
	ctx := context.Background()
	_, e := metadata.CreateField(ctx, f.s.pool, f.tenant, metadata.FieldInput{Object: "Account", Name: "Removed__c", Label: "Removed", Type: "Text", Length: 40})
	if e != nil {
		t.Fatal(e)
	}
	b := layout.DefaultBody("Account")
	b.Detail[0].Rows = append(b.Detail[0].Rows, []string{"Removed__c"})
	b.Edit = b.Detail
	raw, _ := json.Marshal(b)
	if _, e = f.s.SetLayout(ctx, f.tenant, "Account", "Assigned", raw); e != nil {
		t.Fatal(e)
	}
	if e = f.s.AssignLayout(ctx, f.tenant, "Account", "Standard User", "Assigned"); e != nil {
		t.Fatal(e)
	}
	if e = metadata.DeleteField(ctx, f.s.pool, f.tenant, "Account", "Removed__c"); e != nil {
		t.Fatal(e)
	}
	e = f.s.tenantTx(ctx, f.tenant, func(tx pgx.Tx, _ metadata.Snapshot) error {
		_, e := tx.Exec(ctx, `UPDATE sc_setup.field_permissions f SET permissions_read=false,permissions_edit=false FROM sc_setup.profiles p WHERE p.tenant_id=$1 AND p.name='Standard User' AND f.tenant_id=p.tenant_id AND f.parent_id=p.permission_set_id AND f.field='Account.Phone'`, f.tenant)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `UPDATE sc_setup.field_permissions f SET permissions_edit=false FROM sc_setup.profiles p WHERE p.tenant_id=$1 AND p.name='Standard User' AND f.tenant_id=p.tenant_id AND f.parent_id=p.permission_set_id AND f.field='Account.Website'`, f.tenant)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, "UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1", f.tenant)
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	f.profile("Standard User")
	l := layoutResponse(t, f)["layouts"].([]any)[0].(map[string]any)
	for _, key := range []string{"detailLayoutSections", "editLayoutSections"} {
		found := false
		for _, section := range l[key].([]any) {
			for _, row := range section.(map[string]any)["layoutRows"].([]any) {
				items := row.(map[string]any)["layoutItems"].([]any)
				if len(items) == 0 {
					t.Fatal("empty layoutItems", l)
				}
				for _, v := range items {
					item := v.(map[string]any)
					name := item["layoutComponents"].([]any)[0].(map[string]any)["value"]
					if name == "Phone" || name == "Removed__c" {
						t.Fatal("leaked field", item)
					}
					if name == "Website" {
						found = true
						if item["editableForUpdate"] != false || item["editableForNew"] != false {
							t.Fatal("read-only", item)
						}
					}
				}
			}
		}
		if !found {
			t.Fatal("missing readable Website", l)
		}
	}
	// Hidden child objects cannot leak through related-list metadata.
	f.revoke("Standard User", "Contact")
	if related := layoutResponse(t, f)["layouts"].([]any)[0].(map[string]any)["relatedLists"].([]any); len(related) != 2 || related[0].(map[string]any)["name"] != "Opportunities" || related[1].(map[string]any)["name"] != "ChildAccounts" {
		t.Fatal(related)
	}
}

func TestDescribeLayoutsByRecordType(t *testing.T) {
	f := newReadFixture(t)
	code, body := f.do("GET", "sobjects/Account/describe/layouts/012000000000000AAA", "", false)
	if code != 200 {
		t.Fatal(code, body)
	}
	single := body.(map[string]any)
	collection := layoutResponse(t, f)["layouts"].([]any)[0]
	if stringJSON(single) != stringJSON(collection) {
		t.Fatal(single, collection)
	}
	id := rtFixture(t, f, "Account", true, true, false)
	code, body = f.do("GET", "sobjects/Account/describe/layouts/"+id, "", false)
	if code != 200 || stringJSON(body) != stringJSON(collection) {
		t.Fatal(code, body)
	}
	code, body = f.do("GET", "sobjects/Account/describe/layouts/"+id[:15], "", false)
	if code != 200 || stringJSON(body) != stringJSON(collection) {
		t.Fatal(code, body)
	}
	other := rtFixture(t, f, "Contact", true, true, false)
	code, body = f.do("GET", "sobjects/Account/describe/layouts/"+other, "", false)
	wantFailure(t, "other object", code, body, 404, "NOT_FOUND")
	for _, suffix := range []string{"/012000000000001AAA", "/012000000000000AAA/extra"} {
		code, body = f.do("GET", "sobjects/Account/describe/layouts"+suffix, "", false)
		wantFailure(t, suffix, code, body, 404, "NOT_FOUND")
	}
	// REST answers a malformed id as not found (D99-07).
	code, body = f.do("GET", "sobjects/Account/describe/layouts/012abc", "", false)
	wantFailure(t, "malformed id", code, body, 404, "NOT_FOUND")
	code, body = f.do("POST", "sobjects/Account/describe/layouts", "", false)
	wantFailure(t, "method", code, body, 405, "METHOD_NOT_ALLOWED")
	f.profile("Standard User")
	f.revoke("Standard User", "Account")
	for _, suffix := range []string{"", "/012000000000000AAA"} {
		code, body = f.do("GET", "sobjects/Account/describe/layouts"+suffix, "", false)
		wantFailure(t, "hidden", code, body, 404, "NOT_FOUND")
	}
}

func TestDescribeLayoutsStaticGenerated(t *testing.T) {
	s := testStore(t)
	p, _ := principals(t, s)
	f := readFixture{t: t, s: s, h: NewHandler(s, ""), tenant: p.Tenant, token: "token-" + p.Tenant}
	stored := layoutResponse(t, f)["layouts"].([]any)[0].(map[string]any)["id"]
	if stored == "00h000000000000AAA" {
		t.Fatal("expected stored default")
	}
	if e := s.DeleteLayout(context.Background(), p.Tenant, "Account", "Account Layout"); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		l := layoutResponse(t, f)["layouts"].([]any)[0].(map[string]any)
		if l["id"] != "00h000000000000AAA" || len(l["detailLayoutSections"].([]any)) != 1 {
			t.Fatal(l)
		}
	}
}

func TestDescribeLayoutsRuntimeIsolation(t *testing.T) {
	f := newReadFixture(t)
	urls := limitedURLs(t)
	runtime, e := OpenRuntime(context.Background(), StoreConfig{urls[0], urls[1]})
	if e != nil {
		t.Fatal(e)
	}
	defer runtime.Close()
	f.h = NewHandler(runtime, "")
	l := layoutResponse(t, f)["layouts"].([]any)[0].(map[string]any)
	related := l["relatedLists"].([]any)
	if len(related) != 3 || related[0].(map[string]any)["name"] != "Contacts" || related[1].(map[string]any)["name"] != "Opportunities" || related[2].(map[string]any)["name"] != "ChildAccounts" {
		t.Fatal(l)
	}
	f.profile("Read Only")
	l = layoutResponse(t, f)["layouts"].([]any)[0].(map[string]any)
	for _, s := range l["detailLayoutSections"].([]any) {
		for _, row := range s.(map[string]any)["layoutRows"].([]any) {
			for _, v := range row.(map[string]any)["layoutItems"].([]any) {
				item := v.(map[string]any)
				if item["editableForNew"] != false || item["editableForUpdate"] != false {
					t.Fatal(item)
				}
			}
		}
	}
	f.profile("Minimum Access")
	code, body := f.do("GET", "sobjects/Account/describe/layouts", "", false)
	wantFailure(t, "API disabled", code, body, 403, "API_CURRENTLY_DISABLED")
}
