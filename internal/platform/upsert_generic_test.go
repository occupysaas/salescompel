package platform

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	"salescompel/internal/metadata"
)

// genericUpsertFixture creates Keyed__c with Key__c marked External ID (the
// field admin has no switch for it yet, so the stored definition is set).
func genericUpsertFixture(t *testing.T) (*Store, Principal, func(method, path, body string) *httptest.ResponseRecorder) {
	t.Helper()
	s := testStore(t)
	p, _ := principals(t, s)
	ctx := context.Background()
	o, e := metadata.CreateObject(ctx, s.pool, p.Tenant, metadata.ObjectInput{Name: "Keyed__c", Label: "Keyed", PluralLabel: "Keyeds"})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _, _ = s.pool.Exec(ctx, "DROP TABLE "+o.TableSQL()) })
	for _, name := range []string{"Key__c", "Plain__c"} {
		if _, e = metadata.CreateField(ctx, s.pool, p.Tenant, metadata.FieldInput{Object: "Keyed__c", Name: name, Label: name, Type: "Text", Length: 40}); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = s.pool.Exec(ctx, `UPDATE sc_catalog.fields f SET definition=jsonb_set(f.definition::jsonb,'{field,externalId}','true')
		WHERE f.tenant_id=$1 AND f.api_name='Key__c' AND f.object_id=(SELECT id FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Keyed__c')`, p.Tenant); e != nil {
		t.Fatal(e)
	}
	h := NewHandler(s, "")
	return s, p, func(method, path, body string) *httptest.ResponseRecorder {
		return bodyValidationRequest(t, h, method, apiBase+path, body, "token-"+p.Tenant)
	}
}

func TestRESTUpsertCustomObject(t *testing.T) {
	s, p, call := genericUpsertFixture(t)
	w := call("PATCH", "sobjects/Keyed__c/Key__c/K-1", `{"Name":"One","Plain__c":"a"}`)
	var created map[string]any
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &created) != nil || created["created"] != true || created["success"] != true {
		t.Fatal(w.Code, w.Body.String())
	}
	id := created["id"].(string)
	if w.Header().Get("Location") != apiBase+"sobjects/Keyed__c/"+id {
		t.Fatal("Location", w.Header().Get("Location"))
	}
	w = call("PATCH", "sobjects/Keyed__c/Key__c/k-1", `{"Plain__c":"b"}`)
	var updated map[string]any
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &updated) != nil || updated["created"] != false || updated["id"] != id || updated["success"] != true {
		t.Fatal(w.Code, w.Body.String())
	}
	if w.Header().Get("Location") != apiBase+"sobjects/Keyed__c/"+id {
		t.Fatal("Location", w.Header().Get("Location"))
	}
	row, e := s.Read(context.Background(), p, "Keyed__c", id)
	if e != nil || row["Plain__c"] != "b" || row["Key__c"] != "K-1" {
		t.Fatal(row, e)
	}
	// An Id key updates by Id.
	if w = call("PATCH", "sobjects/Keyed__c/Id/"+id, `{"Plain__c":"c"}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	// Errors as observed: not a key field, a key in the body, a bad Id.
	for _, tc := range []struct {
		path, body, code string
		status           int
	}{
		{"sobjects/Keyed__c/Plain__c/x", `{"Name":"z"}`, "NOT_FOUND", 404},
		{"sobjects/Keyed__c/Nope__c/x", `{"Name":"z"}`, "NOT_FOUND", 404},
		{"sobjects/Keyed__c/Key__c/x", `{"Key__c":"x"}`, "INVALID_FIELD", 400},
		{"sobjects/Keyed__c/Id/zzz", `{"Name":"z"}`, "MALFORMED_ID", 400},
	} {
		w = call("PATCH", tc.path, tc.body)
		var items []map[string]any
		if w.Code != tc.status || json.Unmarshal(w.Body.Bytes(), &items) != nil || len(items) != 1 || items[0]["errorCode"] != tc.code {
			t.Fatal(tc.path, w.Code, w.Body.String())
		}
	}
}

// upsert-multiple-match.json: several matches answer 300 with record URLs.
func TestRESTUpsertMultipleMatchesIs300(t *testing.T) {
	s, p, call := genericUpsertFixture(t)
	ctx := context.Background()
	var ids []string
	for _, name := range []string{"A", "B"} {
		id, e := s.Create(ctx, p, "Keyed__c", map[string]any{"Name": name, "Key__c": "dup"})
		if e != nil {
			t.Fatal(e)
		}
		ids = append(ids, id)
	}
	raw, e := os.ReadFile("testdata/bulk/upsert-multiple-match.json")
	if e != nil {
		t.Fatal(e)
	}
	var fixture struct{ Response struct{ Status int } }
	if e = json.Unmarshal(raw, &fixture); e != nil {
		t.Fatal(e)
	}
	w := call("PATCH", "sobjects/Keyed__c/Key__c/dup", `{"Name":"changed"}`)
	var body []string
	if w.Code != fixture.Response.Status || json.Unmarshal(w.Body.Bytes(), &body) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if ids[0] > ids[1] {
		ids[0], ids[1] = ids[1], ids[0]
	}
	want := []string{apiBase + "sobjects/Keyed__c/" + ids[0], apiBase + "sobjects/Keyed__c/" + ids[1]}
	if !reflect.DeepEqual(body, want) {
		t.Fatal(body, want)
	}
}

func TestCompositeUpsertCustomObject(t *testing.T) {
	s, p, _ := genericUpsertFixture(t)
	out, err := s.Composite(context.Background(), p, partial(
		sub31("PATCH", "sobjects/Keyed__c/Key__c/C-1", "first", map[string]any{"Name": "One"}),
		sub31("PATCH", "sobjects/Keyed__c/Key__c/c-1", "second", map[string]any{"Name": "Two"}),
		sub31("PATCH", "sobjects/Keyed__c/Plain__c/c-1", "bad", map[string]any{"Name": "Two"}),
	))
	if err != nil {
		t.Fatal(err)
	}
	r := out.CompositeResponse
	first, _ := r[0].Body.(map[string]any)
	second, _ := r[1].Body.(map[string]any)
	if r[0].HTTPStatusCode != 201 || first["created"] != true || r[1].HTTPStatusCode != 200 || second["created"] != false || second["id"] != first["id"] {
		t.Fatalf("%+v %+v", r[0], r[1])
	}
	if r[2].HTTPStatusCode != 404 || entryCode(t, r[2]) != "NOT_FOUND" {
		t.Fatalf("%+v", r[2])
	}
}

func TestCollectionsUpsertCustomObject(t *testing.T) {
	_, _, call := genericUpsertFixture(t)
	rec := func(key, name string) string {
		return `{"attributes":{"type":"Keyed__c"},"Key__c":"` + key + `","Name":"` + name + `"}`
	}
	w := call("PATCH", "composite/sobjects/Keyed__c/Key__c", `{"allOrNone":false,"records":[`+rec("L-1", "One")+`,`+rec("L-2", "Two")+`]}`)
	var res []map[string]any
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil || len(res) != 2 || res[0]["created"] != true || res[1]["created"] != true {
		t.Fatal(w.Code, w.Body.String())
	}
	w = call("PATCH", "composite/sobjects/Keyed__c/Key__c", `{"allOrNone":false,"records":[`+rec("l-1", "Uno")+`,`+rec("L-3", "Three")+`,{"attributes":{"type":"Keyed__c"},"Name":"nokey"}]}`)
	var again []map[string]any
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &again) != nil || len(again) != 3 {
		t.Fatal(w.Code, w.Body.String())
	}
	if again[0]["created"] != false || again[0]["id"] != res[0]["id"] || again[1]["created"] != true || again[2]["success"] != false {
		t.Fatal(w.Body.String())
	}
	// A record of another object type is a request error.
	w = call("PATCH", "composite/sobjects/Keyed__c/Key__c", `{"records":[{"attributes":{"type":"Account"},"Key__c":"x"}]}`)
	if w.Code != 400 {
		t.Fatal(w.Code, w.Body.String())
	}
}
