package platform

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestOpenAPIDescribesDuplicateResult sends refused duplicate saves on each
// REST route through the candidate OpenAPI traffic validator.
func TestOpenAPIDescribesDuplicateResult(t *testing.T) {
	nodeDir, e := filepath.Abs("../../compat/clients/node")
	if e != nil {
		t.Fatal(e)
	}
	f := newReadFixture(t)
	f.saved("Account", `{"Name":"Orange Sporting Company","Phone":"(415) 555-1234"}`, nil)
	f.saved("Contact", `{"FirstName":"Ada","LastName":"Lovelace","Email":"ada@example.com","AccountId":"`+f.account+`"}`, nil)
	var exchanges []map[string]any
	exchange := func(path, body string, headers map[string]string, status int) {
		t.Helper()
		w := f.send("POST", path, body, headers)
		if w.Code != status || !bytes.Contains(w.Body.Bytes(), []byte(`"duplicateResult"`)) {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		exchanges = append(exchanges, map[string]any{"method": "POST", "path": apiBase + path,
			"request":  map[string]any{"contentType": "application/json", "body": body},
			"response": map[string]any{"status": w.Code, "contentType": w.Header().Get("Content-Type"), "body": w.Body.String()}})
	}
	details := map[string]string{"Content-Type": "application/json", "Sforce-Duplicate-Rule-Header": "includeRecordDetails=true"}
	plain := map[string]string{"Content-Type": "application/json"}
	const account = `{"Name":"Orange Sporting Inc","Phone":"415-555-1234"}`
	exchange("sobjects/Account", account, plain, 400)
	exchange("sobjects/Account", account, details, 400)
	exchange("sobjects/Contact", `{"FirstName":"Ada","LastName":"Lovelace","Email":"ADA@example.com"}`, details, 400)
	exchange("composite/sobjects", `{"allOrNone":false,"records":[{"attributes":{"type":"Account"},"Name":"Orange Sporting Inc","Phone":"415-555-1234"}]}`, details, 200)
	exchange("composite/tree/Account", `{"records":[{"attributes":{"type":"Account","referenceId":"r1"},"Name":"Orange Sporting Inc","Phone":"415-555-1234"}]}`, plain, 400)
	exchange("composite", `{"compositeRequest":[{"method":"POST","url":"/services/data/v65.0/sobjects/Account","referenceId":"a","body":`+account+`}]}`, plain, 200)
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
 exchange.request.body=new TextEncoder().encode(exchange.request.body);
 exchange.response.body=new TextEncoder().encode(exchange.response.body);
 const result=validator.validate(exchange);
 if (result.requestIssues.length || result.responseIssues.length) throw new Error(JSON.stringify({path:exchange.path,...result,body:new TextDecoder().decode(exchange.response.body)}));
 n++;
}
console.log(n+' duplicate result exchanges validated');`
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", script)
	cmd.Dir = nodeDir
	cmd.Stdin = bytes.NewReader(b)
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("traffic validation (needs npm ci in compat/clients/node): %v\n%s", e, out)
	}
	t.Log(string(out))
}
