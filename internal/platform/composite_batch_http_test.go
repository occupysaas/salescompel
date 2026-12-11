package platform

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// compositeRaw sends a body to a Composite resource through the real handler
// and returns the status, the Sforce-Limit-Info header and the raw body.
func compositeRaw(f readFixture, method, resource, body string) (int, string, string) {
	f.t.Helper()
	r := httptest.NewRequest(method, apiBase+resource, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+f.token)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w.Code, w.Header().Get("Sforce-Limit-Info"), w.Body.String()
}

// batchResults returns the results of a decoded Batch response body.
func batchResults(t *testing.T, body any) []map[string]any {
	t.Helper()
	list, _ := body.(map[string]any)["results"].([]any)
	out := []map[string]any{}
	for _, r := range list {
		m, _ := r.(map[string]any)
		out = append(out, m)
	}
	return out
}

func sortedKeys(m map[string]json.RawMessage) []string {
	keys := []string{}
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func TestHTTPCompositeBatch(t *testing.T) {
	f := newReadFixture(t)
	code, _, raw := compositeRaw(f, "POST", "composite/batch", batchJSON(accountItem("P51 http batch"), batchItem("GET", "v65.0/sobjects/Account/"+f.account, "")))
	if code != 200 {
		t.Fatalf("batch: %d %s", code, raw)
	}
	if strings.Contains(raw, `"b0"`) || strings.Contains(raw, `"b1"`) || strings.Contains(raw, "referenceId") {
		t.Fatalf("synthetic reference id leaked: %s", raw)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &top); err != nil || !reflect.DeepEqual(sortedKeys(top), []string{"hasErrors", "results"}) {
		t.Fatalf("top-level keys: %v %s", err, raw)
	}
	var results []map[string]json.RawMessage
	if err := json.Unmarshal(top["results"], &results); err != nil || len(results) != 2 {
		t.Fatalf("results: %v %s", err, raw)
	}
	for _, r := range results {
		if !reflect.DeepEqual(sortedKeys(r), []string{"result", "statusCode"}) {
			t.Fatalf("result keys: %s", raw)
		}
	}
	c, body := f.do("GET", "composite/batch", "", false)
	wantFailure(t, "GET batch", c, body, 405, "METHOD_NOT_ALLOWED")
	c, body = f.do("POST", "composite/batch", batchMany(batchGet, 26), false)
	wantFailure(t, "26 subrequests", c, body, 400, "INVALID_COMPOSITE_REQUEST")
}

func TestCompositeBatchCollectionsItemError(t *testing.T) {
	f := newReadFixture(t)
	noType := `{"records":[{"Name":"P51 cbad"}]}`
	standalone, standaloneBody := f.do("POST", "composite/sobjects", noType, false)
	standaloneCode, _ := failure(standaloneBody)
	if standalone != 400 || standaloneCode == "" {
		t.Fatalf("standalone route: %d %v", standalone, standaloneBody)
	}
	code, body := f.do("POST", "composite/batch", batchJSON(
		batchItem("POST", "v65.0/composite/sobjects", noType),
		batchItem("POST", "v65.0/composite/sobjects/Account", `{"ids":["`+f.account+`"],"fields":["Nope__c"]}`),
		accountItem("P51 cok")), false)
	if code != 200 {
		t.Fatalf("batch: %d %v", code, body)
	}
	rs := batchResults(t, body)
	if len(rs) != 3 || body.(map[string]any)["hasErrors"] != true {
		t.Fatalf("results: %v", body)
	}
	if got, _ := failure(rs[0]["result"]); rs[0]["statusCode"] != float64(400) || got != standaloneCode {
		t.Fatalf("collections request error: %v, want 400 %s", rs[0], standaloneCode)
	}
	if got, _ := failure(rs[1]["result"]); rs[1]["statusCode"] != float64(400) || got != "INVALID_FIELD" {
		t.Fatalf("retrieve field error: %v", rs[1])
	}
	if rs[2]["statusCode"] != float64(201) {
		t.Fatalf("create after item errors: %v", rs[2])
	}
	p := Principal{Tenant: f.tenant}
	if countNamed(t, f.s, p, "P51 cok") != 1 || countNamed(t, f.s, p, "P51 cbad") != 0 {
		t.Fatal("rows after collections item errors")
	}
}

// Same access on every path: an unreadable object answers like an unknown
// one, and another tenant's record like an unknown ID.
func TestCompositeBatchPermissions(t *testing.T) {
	f := newReadFixture(t)
	f.profile("Standard User")
	f.revoke("Standard User", "Account")
	code, body := f.do("POST", "composite/batch", batchJSON(
		batchItem("GET", "v65.0/sobjects/Account/"+f.account, ""),
		batchItem("GET", "v65.0/sobjects/Nope__c/"+f.account, ""),
		batchItem("GET", "v65.0/query?q=SELECT+Id+FROM+Contact+LIMIT+1", "")), false)
	if code != 200 {
		t.Fatalf("batch: %d %v", code, body)
	}
	rs := batchResults(t, body)
	if len(rs) != 3 || rs[0]["statusCode"] != float64(404) || rs[1]["statusCode"] != float64(404) || stringJSON(rs[0]["result"]) != stringJSON(rs[1]["result"]) {
		t.Fatalf("hidden object differs from unknown object: %v", body)
	}
	if got, _ := failure(rs[0]["result"]); got != "NOT_FOUND" {
		t.Fatalf("hidden object: %v", rs[0])
	}
	if rs[2]["statusCode"] != float64(200) {
		t.Fatalf("query after item errors: %v", rs[2])
	}

	_, b := principals(t, f.s)
	res, err := f.s.CompositeBatch(context.Background(), b, decodeBatch(t, false,
		batchItem("GET", "v65.0/sobjects/Account/"+f.account, ""),
		batchItem("GET", "v65.0/sobjects/Account/001000000000999AAA", "")))
	if err != nil {
		t.Fatal(err)
	}
	other, unknown := res.Results[0], res.Results[1]
	if other.StatusCode != 404 || unknown.StatusCode != 404 || batchCode(t, other) != "NOT_FOUND" || stringJSON(other.Result) != stringJSON(unknown.Result) {
		t.Fatalf("other tenant's record %+v differs from unknown %+v", other, unknown)
	}
}

// D51-06: a Batch counts one request per subrequest, a Graph counts one.
func TestCompositeAPIUsage(t *testing.T) {
	f := newReadFixture(t)
	usage := func() int64 {
		t.Helper()
		var n int64
		f.sqlScan(&n, "SELECT coalesce(sum(requests),0) FROM sc_setup.api_usage WHERE tenant_id=$1 AND day=(now() AT TIME ZONE 'utc')::date", f.tenant)
		return n
	}
	check := func(what string, code, wantCode int, header string, before, added int64) {
		t.Helper()
		after := usage()
		m := limitInfoPattern.FindStringSubmatch(header)
		if code != wantCode || after != before+added || m == nil || m[1] != strconv.FormatInt(before+added, 10) {
			t.Fatalf("%s: status %d, usage %d then %d (want +%d), header %q", what, code, before, after, added, header)
		}
	}
	before := usage()
	code, header, raw := compositeRaw(f, "POST", "composite/batch", batchJSON(accountItem("P51 usage"), accountItem("P51 usage"), batchItem("GET", "v65.0/sobjects/Account/"+f.account, "")))
	check("batch of 3 "+raw, code, 200, header, before, 3)

	before = usage()
	g := graphJSON(graphOf("g1", create("a", "P51 usage graph"), create("b", "P51 usage graph")),
		graphOf("g2", create("a", "P51 usage graph"), create("b", "P51 usage graph")))
	code, header, raw = compositeRaw(f, "POST", "composite/graph", g)
	check("graph "+raw, code, 200, header, before, 1)

	before = usage()
	code, header, raw = compositeRaw(f, "POST", "composite/batch", "{")
	check("bad batch body "+raw, code, 400, header, before, 1)
}
