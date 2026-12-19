package platform

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestOpenAPIDescribesRules sends every validation rule route through the
// candidate OpenAPI traffic validator.
func TestOpenAPIDescribesRules(t *testing.T) {
	nodeDir, e := filepath.Abs("../../compat/clients/node")
	if e != nil {
		t.Fatal(e)
	}
	f := newWriteFixture(t)
	startRuleWorker(t, f.s, f.tenant)
	other := f.newUser("other", "Standard User")
	var exchanges []map[string]any
	exchange := func(fx readFixture, verb, path, body string, status int) {
		t.Helper()
		w := bodyValidationRequest(t, fx.h, verb, apiBase+rulesPath+path, body, fx.token)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", verb, path, w.Code, w.Body.String())
		}
		request := map[string]any{"contentType": nil}
		if body != "" {
			request["contentType"] = "application/json"
			request["body"] = body
		}
		exchanges = append(exchanges, map[string]any{"method": verb, "path": apiBase + rulesPath + path, "request": request, "response": map[string]any{"status": w.Code, "contentType": w.Header().Get("Content-Type"), "body": w.Body.String()}})
	}
	a := f.readFixture
	exchange(a, "POST", "", ruleBody, 201)
	exchange(a, "POST", "", `{"object":"Account","name":"Later","formula":"$Label.Later <> null","errorMessage":"m"}`, 201)
	exchange(a, "POST", "", `{"object":"Account","name":"Bad","formula":"Name =","errorMessage":"m"}`, 400)
	exchange(a, "POST", "", ruleBody, 400)
	exchange(a, "GET", "?object=Account", "", 200)
	exchange(a, "GET", "/Account.Verify", "", 200)
	exchange(a, "GET", "/Account.Nope", "", 404)
	exchange(a, "PATCH", "/Account.Verify", `{"name":"Renamed","active":true}`, 200)
	exchange(a, "PATCH", "/Account.Renamed", `{"formula":"NoSuchField__c > 0"}`, 400)
	exchange(a, "POST", "/check", `{"object":"Account","formula":"TRUE"}`, 200)
	exchange(a, "POST", "/check", `{"object":"Account","formula":"Name ="}`, 200)
	exchange(a, "POST", "/test", `{"object":"Account","formula":"TRUE"}`, 200)
	exchange(a, "POST", "/test", `{"object":"Account","formula":"Name ="}`, 400)
	exchange(a, "POST", "/test", `{"object":"Account","formula":"ISCHANGED(Name)"}`, 400)
	exchange(a, "DELETE", "/Account.Renamed", "", 204)
	exchange(other, "GET", "", "", 403)
	exchange(other, "POST", "/test", `{"object":"Account","formula":"TRUE"}`, 403)
	b, e := json.Marshal(exchanges)
	if e != nil {
		t.Fatal(e)
	}
	script := `import {readFileSync} from 'node:fs';
import {loadCandidateOpenAPI} from './src/candidate-openapi-contract.ts';
import {createCandidateTrafficValidator} from './src/candidate-openapi-traffic.ts';
const validator=await createCandidateTrafficValidator(await loadCandidateOpenAPI());
let n=0;
for (const exchange of JSON.parse(readFileSync(0,'utf8'))) {
 if (exchange.request.body !== undefined) exchange.request.body=new TextEncoder().encode(exchange.request.body);
 exchange.response.body=new TextEncoder().encode(exchange.response.body);
 const result=validator.validate(exchange);
 if (result.requestIssues.length || result.responseIssues.length) throw new Error(JSON.stringify({method:exchange.method,path:exchange.path,...result,body:new TextDecoder().decode(exchange.response.body)}));
 n++;
}
console.log(n+' validation rule exchanges validated');`
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", script)
	cmd.Dir = nodeDir
	cmd.Stdin = bytes.NewReader(b)
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("traffic validation (needs npm ci in compat/clients/node): %v\n%s", e, out)
	}
	t.Log(string(out))
}
