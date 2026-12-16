package platform

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestOpenAPIDescribesFormulaFields sends every formula field route, and a
// describe that lists a calculated field, through the candidate OpenAPI
// traffic validator.
func TestOpenAPIDescribesFormulaFields(t *testing.T) {
	nodeDir, e := filepath.Abs("../../compat/clients/node")
	if e != nil {
		t.Fatal(e)
	}
	f := newWriteFixture(t)
	other := f.newUser("other", "Standard User")
	var exchanges []map[string]any
	exchange := func(fx readFixture, verb, path, body string, status int) {
		t.Helper()
		w := bodyValidationRequest(t, fx.h, verb, apiBase+path, body, fx.token)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", verb, path, w.Code, w.Body.String())
		}
		request := map[string]any{"contentType": nil}
		if body != "" {
			request["contentType"] = "application/json"
			request["body"] = body
		}
		exchanges = append(exchanges, map[string]any{"method": verb, "path": apiBase + path, "request": request, "response": map[string]any{"status": w.Code, "contentType": w.Header().Get("Content-Type"), "body": w.Body.String()}})
	}
	const base = "candidate/formulaFields"
	const field = `{"object":"Account","name":"Len__c","label":"Length","formula":"LEN(Name)","returnType":"Number","precision":18,"scale":0}`
	a := f.readFixture
	startRuleWorker(t, a.s, a.tenant)
	exchange(a, "POST", base, field, 201)
	exchange(a, "POST", base, `{"object":"Account","name":"Alias__c","label":"Alias","formula":"$Label.Alias","returnType":"Text"}`, 201)
	exchange(a, "POST", base, `{"object":"Account","name":"Bad__c","label":"Bad","formula":"Name =","returnType":"Text"}`, 400)
	exchange(a, "POST", base, field, 400)
	exchange(a, "GET", base+"?object=Account", "", 200)
	exchange(a, "GET", base+"/Account.Len__c", "", 200)
	exchange(a, "GET", base+"/Account.Nope__c", "", 404)
	exchange(a, "PATCH", base+"/Account.Len__c", `{"formula":"LEN(Name) + 1","blankAsZero":false}`, 200)
	exchange(a, "PATCH", base+"/Account.Len__c", `{"formula":"NoSuchField__c"}`, 400)
	exchange(a, "POST", base+"/check", `{"object":"Account","formula":"Name","returnType":"Text"}`, 200)
	exchange(a, "POST", base+"/check", `{"object":"Account","formula":"Name =","returnType":"Text"}`, 200)
	exchange(a, "GET", "sobjects/Account/describe", "", 200)
	exchange(a, "GET", "candidate/sobjects/Account/storedFields", "", 200)
	exchange(a, "DELETE", base+"/Account.Len__c", "", 204)
	exchange(other, "GET", base, "", 403)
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
console.log(n+' formula field exchanges validated');`
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", script)
	cmd.Dir = nodeDir
	cmd.Stdin = bytes.NewReader(b)
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("traffic validation (needs npm ci in compat/clients/node): %v\n%s", e, out)
	}
	t.Log(string(out))
}
