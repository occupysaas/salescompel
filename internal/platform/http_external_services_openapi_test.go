package platform

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestExternalServiceSetupOpenAPI sends a short copy of the External
// Services Setup requests through the candidate OpenAPI traffic validator.
// The two downloads are left out: their bodies are the documents, one of
// them YAML, which the JSON traffic model does not read.
func TestExternalServiceSetupOpenAPI(t *testing.T) {
	nodeDir, e := filepath.Abs("../../compat/clients/node")
	if e != nil {
		t.Fatal(e)
	}
	c := newSvcFixture(t, true)
	plain := c.f.newUser("plain", "Standard User")
	var exchanges []map[string]any
	exchange := func(fx readFixture, verb, path string, body any, status int) {
		t.Helper()
		text := ""
		if body != nil {
			text = jsonText(body)
		}
		code, out := c.send(fx, verb, path, text)
		if code != status {
			t.Fatalf("%s %s: %d %s", verb, path, code, svcText(out))
		}
		request := map[string]any{"contentType": nil}
		if text != "" {
			request["contentType"] = "application/json"
			request["body"] = text
		}
		contentType := "application/json"
		if status == 204 {
			contentType = ""
		}
		exchanges = append(exchanges, map[string]any{"method": verb, "path": apiBase + "candidate/" + path, "request": request,
			"response": map[string]any{"status": code, "contentType": contentType, "body": out}})
	}
	a := c.f.readFixture
	callout := map[string]any{"label": "Get Order", "method": "GET", "path": "/orders/{id}", "responseSample": `{"id":"x"}`}
	exchange(a, "POST", "externalServices", createOrders(), 201)
	exchange(a, "POST", "externalServices", createOrders(), 400)
	exchange(a, "GET", "externalServices", nil, 200)
	exchange(a, "GET", "externalServices/Orders", nil, 200)
	exchange(a, "GET", "externalServices/Missing", nil, 404)
	exchange(a, "PATCH", "externalServices/Orders", map[string]any{"label": "Orders 2"}, 200)
	exchange(a, "PATCH", "externalServices/Orders", map[string]any{"name": "Other"}, 400)
	exchange(a, "POST", "externalServices/validate", map[string]any{"name": "Checked", "label": "Checked", "namedCredential": "Nope", "schema": xmlDoc()}, 200)
	exchange(a, "POST", "externalServices/httpCallout/infer", map[string]any{"name": "Shop", "httpCallout": callout}, 200)
	exchange(a, "DELETE", "externalServices/Orders", nil, 204)
	exchange(a, "DELETE", "externalServices/Orders", nil, 404)
	exchange(plain, "GET", "externalServices", nil, 403)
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
 if (result.requestIssues.length || result.responseIssues.length) throw new Error(JSON.stringify({method:exchange.method,path:exchange.path,...result}));
 n++;
}
console.log(n+' external service exchanges validated');`
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", script)
	cmd.Dir = nodeDir
	cmd.Stdin = bytes.NewReader(b)
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("traffic validation (needs npm ci in compat/clients/node): %v\n%s", e, svcText(string(out)))
	}
	t.Log(string(out))
}
