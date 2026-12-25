package platform

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestCredentialSetupOpenAPI sends a short copy of the credential Setup
// requests through the candidate OpenAPI traffic validator. Secret values
// here are plain test text, not the marker.
func TestCredentialSetupOpenAPI(t *testing.T) {
	nodeDir, e := filepath.Abs("../../compat/clients/node")
	if e != nil {
		t.Fatal(e)
	}
	c := newCredFixture(t)
	plain := c.f.newUser("plain", "Standard User")
	var exchanges []map[string]any
	exchange := func(fx readFixture, verb, path, body string, status int) {
		t.Helper()
		code, out := c.send(fx, verb, path, body)
		if code != status {
			t.Fatalf("%s %s: %d %s", verb, path, code, safeText(out))
		}
		request := map[string]any{"contentType": nil}
		if body != "" {
			request["contentType"] = "application/json"
			request["body"] = body
		}
		contentType := "application/json"
		if status == 204 {
			contentType = ""
		}
		exchanges = append(exchanges, map[string]any{"method": verb, "path": apiBase + "candidate/" + path, "request": request,
			"response": map[string]any{"status": code, "contentType": contentType, "body": out}})
	}
	a := c.f.readFixture
	exchange(a, "POST", "externalCredentials", fmt.Sprintf(setupExtBasic, ""), 201)
	exchange(a, "POST", "namedCredentials", fmt.Sprintf(setupAPI, "Setup Api"), 201)
	exchange(a, "POST", "namedCredentials", fmt.Sprintf(setupLegacy, "Password", ""), 201)
	exchange(a, "GET", "namedCredentials", "", 200)
	exchange(a, "GET", "externalCredentials", "", 200)
	exchange(a, "GET", "namedCredentials/SetupApi", "", 200)
	exchange(a, "GET", "externalCredentials/SetupExt", "", 200)
	exchange(a, "PATCH", "namedCredentials/SetupApi", fmt.Sprintf(setupAPI, "Setup Api 2"), 200)
	exchange(a, "PATCH", "externalCredentials/SetupExt", fmt.Sprintf(setupExtBasic, ""), 200)
	exchange(a, "PATCH", "externalCredentials/SetupExt/principals/P1/secrets", `{"Username":"user","Password":"openapi-value"}`, 200)
	exchange(a, "PATCH", "externalCredentials/SetupExt/principals/P1/secrets", `{"Password":null}`, 200)
	exchange(a, "PATCH", "externalCredentials/SetupExt/principals/P1/secrets", `{"Token":"x"}`, 400)
	exchange(a, "PATCH", "namedCredentials/SetupLegacy/secrets", `{"Password":"openapi-value"}`, 200)
	exchange(a, "POST", "externalCredentials", `{"name":"setupext","label":"x","protocol":"Basic"}`, 400)
	exchange(a, "DELETE", "externalCredentials/SetupExt", "", 400)
	exchange(a, "DELETE", "namedCredentials/SetupApi", "", 204)
	exchange(a, "GET", "namedCredentials/SetupApi", "", 404)
	exchange(a, "DELETE", "externalCredentials/SetupExt", "", 204)
	exchange(plain, "GET", "externalCredentials", "", 403)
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
console.log(n+' credential exchanges validated');`
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", script)
	cmd.Dir = nodeDir
	cmd.Stdin = bytes.NewReader(b)
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("traffic validation (needs npm ci in compat/clients/node): %v\n%s", e, out)
	}
	t.Log(string(out))
}
