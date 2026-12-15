package platform

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

// flowViewCounts is the number of the tenant's flow definitions and versions.
func flowViewCounts(f readFixture) [2]int {
	f.t.Helper()
	return [2]int{
		f.setupCount("SELECT count(*)::int FROM sc_catalog.flow_definitions WHERE tenant_id=$1"),
		f.setupCount("SELECT count(*)::int FROM sc_catalog.flow_versions WHERE tenant_id=$1"),
	}
}

// compositeFailure returns the status and first errorCode of the only
// subrequest of a Composite response.
func compositeFailure(t *testing.T, code int, body any) (int, string) {
	t.Helper()
	m, _ := body.(map[string]any)
	list, _ := m["compositeResponse"].([]any)
	if code != 200 || len(list) != 1 {
		t.Fatalf("composite: %d %v", code, body)
	}
	sub := list[0].(map[string]any)
	status, _ := sub["httpStatusCode"].(float64)
	errorCode, _ := failure(sub["body"])
	return int(status), errorCode
}

// collectionsFailure returns the first statusCode of the only item of a
// Collections write answer.
func collectionsFailure(t *testing.T, code int, body any) string {
	t.Helper()
	list, _ := body.([]any)
	if code != 200 || len(list) != 1 {
		t.Fatalf("collections: %d %v", code, body)
	}
	item := list[0].(map[string]any)
	errs, _ := item["errors"].([]any)
	if item["success"] != false || len(errs) == 0 {
		t.Fatalf("collections item %v", item)
	}
	statusCode, _ := errs[0].(map[string]any)["statusCode"].(string)
	return statusCode
}

// TestFlowViewsRefuseWrites: Modify All Data reads the views but writes
// neither through REST, Composite, Collections nor Bulk, and no row changes
// (Review Focus 2). The codes are what each path answers for an object that
// is not createable, updateable or deletable (records writeAccess, D33-31;
// bulk validateIngest); Collections delete finds no object by the key prefix
// of an ID, since the views have none.
func TestFlowViewsRefuseWrites(t *testing.T) {
	f := newWriteFixture(t)
	def, versions := deployFlowVersions(t, f.readFixture, "Flow_View_Writes", "One")
	before := flowViewCounts(f.readFixture)
	for _, c := range []struct{ object, id string }{{"FlowDefinitionView", def}, {"FlowVersionView", versions[0]}} {
		// REST
		code, body := f.do("POST", "sobjects/"+c.object, `{"Label":"x"}`, false)
		wantFailure(t, c.object+" REST create", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
		code, body = f.do("PATCH", "sobjects/"+c.object+"/"+c.id, `{"Label":"x"}`, false)
		wantFailure(t, c.object+" REST update", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
		code, body = f.do("DELETE", "sobjects/"+c.object+"/"+c.id, "", false)
		wantFailure(t, c.object+" REST delete", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")

		// Composite
		sub := func(method, path, data string) string {
			req := `{"allOrNone":false,"compositeRequest":[{"method":"` + method + `","url":"/services/data/v65.0/sobjects/` + path + `","referenceId":"r"`
			if data != "" {
				req += `,"body":` + data
			}
			return req + `}]}`
		}
		for _, s := range []struct{ method, path, data string }{
			{"POST", c.object, `{"Label":"x"}`},
			{"PATCH", c.object + "/" + c.id, `{"Label":"x"}`},
			{"DELETE", c.object + "/" + c.id, ""},
		} {
			code, body = f.do("POST", "composite", sub(s.method, s.path, s.data), false)
			if status, errorCode := compositeFailure(t, code, body); status != 403 || errorCode != "INSUFFICIENT_ACCESS_OR_READONLY" {
				t.Fatalf("%s Composite %s: %d %s", c.object, s.method, status, errorCode)
			}
		}

		// Collections
		code, body = f.do("POST", "composite/sobjects", `{"allOrNone":false,"records":[{"attributes":{"type":"`+c.object+`"},"Label":"x"}]}`, false)
		if got := collectionsFailure(t, code, body); got != "INSUFFICIENT_ACCESS_OR_READONLY" {
			t.Fatalf("%s Collections create: %s", c.object, got)
		}
		code, body = f.do("PATCH", "composite/sobjects", `{"allOrNone":false,"records":[{"attributes":{"type":"`+c.object+`"},"Id":"`+c.id+`","Label":"x"}]}`, false)
		if got := collectionsFailure(t, code, body); got != "INSUFFICIENT_ACCESS_OR_READONLY" {
			t.Fatalf("%s Collections update: %s", c.object, got)
		}
		code, body = f.do("DELETE", "composite/sobjects?ids="+c.id, "", false)
		if got := collectionsFailure(t, code, body); got != "MALFORMED_ID" {
			t.Fatalf("%s Collections delete: %s", c.object, got)
		}

		// Bulk: the job is refused when it is created.
		for operation, need := range map[string]string{"insert": "create", "update": "update", "delete": "delete"} {
			w := f.bulkJSON("POST", "jobs/ingest", `{"object":"`+c.object+`","operation":"`+operation+`"}`)
			var out any
			if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
				t.Fatalf("bulk %s: %s", operation, w.Body.String())
			}
			wantFailure(t, c.object+" Bulk "+operation, w.Code, out, 400, "INVALIDJOB")
			if !strings.Contains(w.Body.String(), "No "+need+" access for object:"+c.object) {
				t.Fatalf("bulk %s: %s", operation, w.Body.String())
			}
		}
	}
	if after := flowViewCounts(f.readFixture); after != before {
		t.Fatalf("rows %v, then %v", before, after)
	}
}

// TestFlowViewsNotRetrieveable: neither view is read by ID, through REST,
// Composite or Collections; each answers as an unknown object does (O1,
// D33-02). Account still is.
func TestFlowViewsNotRetrieveable(t *testing.T) {
	f := newWriteFixture(t)
	def, versions := deployFlowVersions(t, f.readFixture, "Flow_View_Retrieve", "One")
	for _, c := range []struct{ object, id string }{{"FlowVersionView", versions[0]}, {"FlowDefinitionView", def}} {
		code, body := f.do("GET", "sobjects/"+c.object+"/"+c.id, "", false)
		wantFailure(t, c.object+" REST retrieve", code, body, 404, "NOT_FOUND")
		code, body = f.do("GET", "composite/sobjects/"+c.object+"?ids="+c.id+"&fields=Id", "", false)
		wantFailure(t, c.object+" Collections retrieve", code, body, 404, "NOT_FOUND")
		code, body = f.do("POST", "composite", `{"allOrNone":false,"compositeRequest":[{"method":"GET","url":"/services/data/v65.0/sobjects/`+c.object+`/`+c.id+`","referenceId":"r"}]}`, false)
		if status, errorCode := compositeFailure(t, code, body); status != 404 || errorCode != "NOT_FOUND" {
			t.Fatalf("%s Composite retrieve: %d %s", c.object, status, errorCode)
		}
	}
	if code, body := f.do("GET", "sobjects/Account/"+f.account, "", false); code != 200 {
		t.Fatal(code, body)
	}
	if code, body := f.do("GET", "composite/sobjects/Account?ids="+f.account+"&fields=Id", "", false); code != 200 {
		t.Fatal(code, body)
	}
}

// TestFlowViewsDescribe: both views are queryable, not createable,
// updateable, deletable or retrieveable, and list only the planned fields
// (D3, D4, O1). Other objects have no retrieveable key.
func TestFlowViewsDescribe(t *testing.T) {
	f := newWriteFixture(t)
	want := map[string][]metadata.Field{
		"FlowDefinitionView": metadata.FlowDefinitionViewFields(),
		"FlowVersionView":    metadata.FlowVersionViewFields(),
	}
	for object, fields := range want {
		code, body := f.do("GET", "sobjects/"+object+"/describe", "", false)
		d, _ := body.(map[string]any)
		if code != 200 || d["name"] != object || d["queryable"] != true || d["createable"] != false || d["updateable"] != false ||
			d["deletable"] != false || d["retrieveable"] != false || d["searchable"] != false {
			t.Fatalf("%s describe: %d %v", object, code, body)
		}
		var got, names []string
		for _, x := range d["fields"].([]any) {
			fd := x.(map[string]any)
			got = append(got, fd["name"].(string))
			if fd["createable"] != false || fd["updateable"] != false {
				t.Fatalf("%s.%s is writable", object, fd["name"])
			}
		}
		for _, fl := range fields {
			names = append(names, fl.Name)
		}
		sort.Strings(got)
		sort.Strings(names)
		if !reflect.DeepEqual(got, names) {
			t.Fatalf("%s fields %v, want %v", object, got, names)
		}
		if rel, _ := d["childRelationships"].([]any); len(rel) != 0 {
			t.Fatalf("%s child relationships %v", object, rel)
		}
	}
	code, body := f.do("GET", "sobjects/Account/describe", "", false)
	if _, has := body.(map[string]any)["retrieveable"]; code != 200 || has {
		t.Fatalf("Account describe: %d retrieveable %v", code, has)
	}
	code, body = f.do("GET", "sobjects", "", false)
	if code != 200 {
		t.Fatal(code, body)
	}
	for _, x := range body.(map[string]any)["sobjects"].([]any) {
		o := x.(map[string]any)
		r, has := o["retrieveable"]
		if metadata.IsFlowView(o["name"].(string)) != has || has && r != false {
			t.Fatalf("global describe %s: retrieveable %v %v", o["name"], r, has)
		}
	}
}
