package platform

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
)

// genericUpsertFixture creates Keyed__c with Key__c marked External ID.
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
	for _, in := range []metadata.FieldInput{
		{Object: "Keyed__c", Name: "Key__c", Label: "Key", Type: "Text", Length: 40, ExternalID: true},
		{Object: "Keyed__c", Name: "Plain__c", Label: "Plain", Type: "Text", Length: 40},
	} {
		if _, e = metadata.CreateField(ctx, s.pool, p.Tenant, in); e != nil {
			t.Fatal(e)
		}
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

// End to end with no catalog edits: a CustomField with externalId and unique
// is deployed, then REST upserts on it and the unique index refuses a copy.
func TestDeployedExternalIDUpsertEndToEnd(t *testing.T) {
	s := testStore(t)
	p, _ := principals(t, s)
	ctx := context.Background()
	obj := `<CustomObject><label>Deployed</label><pluralLabel>Deployeds</pluralLabel><nameField><label>Title</label><type>Text</type></nameField><sharingModel>Private</sharingModel>` +
		`<fields><fullName>Key__c</fullName><label>Key</label><type>Text</type><length>40</length><externalId>true</externalId><unique>true</unique></fields></CustomObject>`
	manifest := mdapi.Package{Version: "65.0", Types: []mdapi.PackageType{{Name: "CustomObject", Members: []string{"*"}}}}
	var zipped bytes.Buffer
	zw := zip.NewWriter(&zipped)
	for name, data := range map[string]string{"package.xml": string(manifest.Marshal()), "objects/Deployed__c.object": obj} {
		f, e := zw.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		_, _ = f.Write([]byte(data))
	}
	if e := zw.Close(); e != nil {
		t.Fatal(e)
	}
	id, e := metadeploy.StartDeploy(ctx, s.pool, p.Tenant, "test", zipped.Bytes(), mdapi.DeployOptions{RollbackOnError: true})
	if e != nil {
		t.Fatal(e)
	}
	if ran, e := (&metadeploy.Engine{Pool: s.pool}).RunOnce(ctx); !ran || e != nil {
		t.Fatal(ran, e)
	}
	r, e := metadeploy.DeployStatus(ctx, s.pool, p.Tenant, id, true)
	if e != nil || !r.Success {
		t.Fatal(r.ErrorMessage, r.Details, e)
	}
	h := NewHandler(s, "")
	call := func(method, path, body string) *httptest.ResponseRecorder {
		return bodyValidationRequest(t, h, method, apiBase+path, body, "token-"+p.Tenant)
	}
	if w := call("PATCH", "sobjects/Deployed__c/Key__c/D-1", `{"Name":"One"}`); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := call("PATCH", "sobjects/Deployed__c/Key__c/d-1", `{"Name":"Two"}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	// Unique, case-insensitively: a second record with the same key fails.
	if _, e := s.Create(ctx, p, "Deployed__c", map[string]any{"Name": "Dup", "Key__c": "D-1"}); !isAPICode(e, "DUPLICATE_VALUE") {
		t.Fatal(e)
	}
	if _, e := s.Create(ctx, p, "Deployed__c", map[string]any{"Name": "Dup", "Key__c": "d-1"}); !isAPICode(e, "DUPLICATE_VALUE") {
		t.Fatal(e)
	}
	w := call("GET", "sobjects/Deployed__c/describe", "")
	var d struct {
		Fields []struct {
			Name               string
			ExternalID, Unique bool
		}
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &d) != nil {
		t.Fatal(w.Code)
	}
	found := false
	for _, f := range d.Fields {
		if f.Name == "Key__c" {
			found = f.ExternalID && f.Unique
		}
	}
	if !found {
		t.Fatal("describe does not report externalId and unique")
	}
}

func isAPICode(err error, code string) bool {
	var api *APIError
	return errors.As(err, &api) && api.Code == code
}
