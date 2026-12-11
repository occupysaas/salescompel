package platform

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompositeTreeOpenAPI(t *testing.T) {
	nodeDir, err := filepath.Abs("../../compat/clients/node")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(nodeDir, "node_modules/tsx")); os.IsNotExist(err) {
		t.Skip("install compat/clients/node dependencies for traffic validation")
	}
	f := newReadFixture(t)
	path := apiBase + "composite/tree/Account"
	var exchanges []map[string]any
	for _, tc := range []struct {
		body   string
		status int
	}{
		{duplicateTreeBody, 400},
		{`{"records":[{"attributes":{"type":"Account","referenceId":"a"},"Name":"Tree","Contacts":{"records":[{"attributes":{"type":"Contact","referenceId":"c"},"LastName":"Tree"}]}}]}`, 201},
		{`{"records":[{"attributes":{"type":"Account","referenceId":"a"},"Bogus":true}]}`, 400},
		{`{"records":[{"attributes":{"type":"Contact","referenceId":"c"}}]}`, 400},
	} {
		r := httptest.NewRequest("POST", path, strings.NewReader(tc.body))
		r.Header.Set("Authorization", "Bearer "+f.token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("got %d: %s", w.Code, w.Body.String())
		}
		exchanges = append(exchanges, map[string]any{
			"method": "POST", "path": path,
			"request":  map[string]any{"contentType": "application/json", "body": tc.body},
			"response": map[string]any{"status": w.Code, "contentType": w.Header().Get("Content-Type"), "body": w.Body.String()},
		})
	}
	data, err := json.Marshal(exchanges)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", `
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {loadCandidateOpenAPI} from "./src/candidate-openapi-contract.ts";
import {createCandidateTrafficValidator} from "./src/candidate-openapi-traffic.ts";
const doc = await loadCandidateOpenAPI();
const op = doc.paths["/services/data/v65.0/composite/tree/{sObject}"]?.post;
assert.ok(op, "missing Composite Tree POST");
assert.deepEqual(op["x-source"], ["t1","t2","t3","t4","t5"]);
const validator = await createCandidateTrafficValidator(doc);
for (const exchange of JSON.parse(readFileSync(0,"utf8"))) {
  for (const part of [exchange.request, exchange.response]) part.body = new TextEncoder().encode(part.body);
  const result = validator.validate(exchange);
  assert.equal(result.operationId, "candidateCompositeTree");
  assert.deepEqual(result.requestIssues, []);
  assert.deepEqual(result.responseIssues, []);
}`)
	cmd.Dir = nodeDir
	cmd.Stdin = bytes.NewReader(data)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
