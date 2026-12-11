package platform

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestCompositeGraphBatchOpenAPI validates real Composite Graph and Composite
// Batch exchanges (Plan 51) with the candidate traffic validator. Node
// dependencies stay optional; a skip is not a pass.
func TestCompositeGraphBatchOpenAPI(t *testing.T) {
	nodeDir, e := filepath.Abs("../../compat/clients/node")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(nodeDir, "node_modules/tsx")); e != nil {
		t.Skip("install compat/clients/node dependencies for traffic validation")
	}
	f := newReadFixture(t)
	var exchanges []map[string]any
	// call sends one request through the real handler, records the exchange
	// with the request issues the validator must report, and returns the
	// decoded body and the Allow header.
	call := func(method, resource, body string, status int, issues ...string) (any, string) {
		t.Helper()
		r := httptest.NewRequest(method, apiBase+resource, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+f.token)
		request := map[string]any{"contentType": nil}
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
			request["contentType"] = "application/json"
			request["body"] = body
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", method, resource, w.Code, w.Body.String())
		}
		var ct any
		if v := w.Header().Get("Content-Type"); v != "" {
			ct = v
		}
		if issues == nil {
			issues = []string{}
		}
		exchanges = append(exchanges, map[string]any{"method": method, "path": apiBase + resource, "request": request,
			"response": map[string]any{"status": w.Code, "contentType": ct, "body": w.Body.String()}, "requestIssues": issues})
		var out any
		if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
			t.Fatalf("%s %s: %v %s", method, resource, e, w.Body.String())
		}
		return out, w.Header().Get("Allow")
	}
	wantCode := func(what string, body any, want string) {
		t.Helper()
		if got, _ := failure(body); got != want {
			t.Fatalf("%s: error code %q, want %q: %v", what, got, want, body)
		}
	}
	methodNotAllowed := func(resource string) {
		t.Helper()
		body, allow := call("GET", resource, "", 405, "method")
		wantCode("GET "+resource, body, "METHOD_NOT_ALLOWED")
		if allow != "POST" {
			t.Fatalf("GET %s: Allow %q", resource, allow)
		}
	}

	// Graph: one graph commits, one fails and rolls back; then 405 and an
	// envelope error the schema cannot express (a repeated graphId).
	contact := graphNode("POST", "v65.0/sobjects/Contact", "c", `{"LastName":"P51 openapi","AccountId":"@{a.id}"}`)
	bad := graphNode("POST", "v65.0/sobjects/Contact", "bad", `{"Bogus":true}`)
	body, _ := call("POST", "composite/graph", graphJSON(
		graphOf("ok", create("a", "P51 openapi graph"), contact),
		graphOf("failed", create("a", "P51 openapi graph"), bad)), 200)
	graphs, _ := body.(map[string]any)["graphs"].([]any)
	var successful []any
	for _, g := range graphs {
		successful = append(successful, g.(map[string]any)["isSuccessful"])
	}
	if !reflect.DeepEqual(successful, []any{true, false}) {
		t.Fatalf("graph outcomes: %v", body)
	}
	methodNotAllowed("composite/graph")
	body, _ = call("POST", "composite/graph", graphJSON(graphOf("g", create("a", "P51 x")), graphOf("g", create("a", "P51 x"))), 400)
	wantCode("repeated graphId", body, "INVALID_COMPOSITE_REQUEST")

	// Batch: haltOnError gives 201, 400, 412; a second batch has a 204 next
	// to a record read and a query; then 405 and two envelope errors.
	statuses := func(what string, body any, want ...float64) {
		t.Helper()
		var got []float64
		for _, r := range batchResults(t, body) {
			code, _ := r["statusCode"].(float64)
			got = append(got, code)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: statuses %v, want %v: %v", what, got, want, body)
		}
	}
	halting := []string{
		accountItem("P51 openapi batch"),
		batchItem("POST", "v65.0/sobjects/Contact", `{"Bogus":true}`),
		accountItem("P51 openapi halted"),
	}
	body, _ = call("POST", "composite/batch", `{"haltOnError":true,"batchRequests":[`+strings.Join(halting, ",")+`]}`, 200)
	statuses("haltOnError", body, 201, 400, 412)
	wantCode("halted", batchResults(t, body)[2]["result"], "BATCH_PROCESSING_HALTED")
	body, _ = call("POST", "composite/batch", batchJSON(
		batchItem("PATCH", "v65.0/sobjects/Account/"+f.account, `{"Name":"P51 openapi patched"}`),
		batchItem("GET", "v65.0/sobjects/Account/"+f.account+"?fields=Name", ""),
		batchItem("GET", "v65.0/query?q=SELECT+Id+FROM+Account+LIMIT+1", "")), 200)
	statuses("204 batch", body, 204, 200, 200)
	if r := batchResults(t, body)[0]; r["result"] != nil {
		t.Fatalf("204 result: %v", r)
	}
	methodNotAllowed("composite/batch")
	body, _ = call("POST", "composite/batch", batchJSON(batchItem("GET", "v65.0/sobjects/Account/"+f.account, `{"Name":"P51 x"}`)), 400)
	wantCode("GET with richInput", body, "INVALID_COMPOSITE_REQUEST")
	body, _ = call("POST", "composite/batch", "{", 400, "request-json")
	wantCode("malformed batch", body, "JSON_PARSER_ERROR")

	input, e := json.Marshal(exchanges)
	if e != nil {
		t.Fatal(e)
	}
	script := `import {readFileSync} from 'node:fs';
import {loadCandidateOpenAPI} from './src/candidate-openapi-contract.ts';
import {createCandidateTrafficValidator} from './src/candidate-openapi-traffic.ts';
const validator=await createCandidateTrafficValidator(await loadCandidateOpenAPI());
const seen=new Set();
for (const exchange of JSON.parse(readFileSync(0,'utf8'))) {
 const want=exchange.requestIssues;
 delete exchange.requestIssues;
 exchange.request.body=exchange.request.body===undefined?undefined:new TextEncoder().encode(exchange.request.body);
 exchange.response.body=new TextEncoder().encode(exchange.response.body);
 const result=validator.validate(exchange);
 if (JSON.stringify(result.requestIssues)!==JSON.stringify(want) || result.responseIssues.length) throw new Error(JSON.stringify({method:exchange.method,path:exchange.path,want,...result}));
 if (result.operationId) seen.add(result.operationId);
}
const ids=[...seen].sort().join(',');
if (ids!=='candidateCompositeBatch,candidateCompositeGraph') throw new Error('operations seen: '+ids);
console.log('Composite Graph and Batch exchanges validated, 2 operations');`
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", script)
	cmd.Dir = nodeDir
	cmd.Stdin = bytes.NewReader(input)
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("candidate traffic: %v\n%s", e, out)
	}
	t.Log(string(out))
}
