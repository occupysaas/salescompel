package platform

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"testing"
)

// TestOpenAPIDescribesEmailDeliverability sends the access level routes and
// the email settings through the candidate OpenAPI traffic validator.
func TestOpenAPIDescribesEmailDeliverability(t *testing.T) {
	f := newWriteFixture(t)
	reader := f.newUser("deliverability-openapi", "Read Only")
	var exchanges []map[string]any
	exchange := func(fx readFixture, verb, path, body string, status int) {
		t.Helper()
		w := bodyValidationRequest(t, fx.h, verb, apiBase+path, body, fx.token)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", verb, path, w.Code, w.Body.String())
		}
		request := map[string]any{"contentType": nil}
		if body != "" {
			request = map[string]any{"contentType": "application/json", "body": body}
		}
		var contentType any
		if v := w.Header().Get("Content-Type"); v != "" {
			contentType = v
		}
		exchanges = append(exchanges, map[string]any{"method": verb, "path": apiBase + path, "request": request, "response": map[string]any{"status": w.Code, "contentType": contentType, "body": w.Body.String()}})
	}
	a := f.readFixture
	exchange(a, "GET", deliverabilityPath, "", 200)
	exchange(a, "PUT", deliverabilityPath, `{"accessLevel":"system"}`, 200)
	exchange(a, "GET", "candidate/email/settings", "", 200)
	exchange(reader, "GET", deliverabilityPath, "", 403)
	exchange(reader, "PUT", deliverabilityPath, `{"accessLevel":"all"}`, 403)
	b, err := json.Marshal(exchanges)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", `import {readFileSync} from 'node:fs';
import {loadCandidateOpenAPI} from './src/candidate-openapi-contract.ts';
import {createCandidateTrafficValidator} from './src/candidate-openapi-traffic.ts';
const validator=await createCandidateTrafficValidator(await loadCandidateOpenAPI());
for (const exchange of JSON.parse(readFileSync(0,'utf8'))) {
 exchange.response.body=new TextEncoder().encode(exchange.response.body);
 if (exchange.request.body!==undefined) exchange.request.body=new TextEncoder().encode(exchange.request.body);
 const result=validator.validate(exchange);
 if (result.requestIssues.length || result.responseIssues.length) throw new Error(JSON.stringify({method:exchange.method,path:exchange.path,...result}));
}`)
	cmd.Dir = "../../compat/clients/node"
	cmd.Stdin = bytes.NewReader(b)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("traffic validation (needs npm ci in compat/clients/node): %v\n%s", err, out)
	}
}
