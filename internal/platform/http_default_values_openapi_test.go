package platform

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"

	"salescompel/internal/metadata"
)

// TestOpenAPIDefaultValues sends the defaultValues route's answers through
// the candidate OpenAPI traffic validator.
func TestOpenAPIDefaultValues(t *testing.T) {
	nodeDir, e := filepath.Abs("../../compat/clients/node")
	if e != nil {
		t.Fatal(e)
	}
	f := newWriteFixture(t)
	defaultField(t, f, metadata.FieldInput{Name: "Dv_Text__c", Type: "Text", Length: 20}, `"x"`)
	defaultField(t, f, metadata.FieldInput{Name: "Dv_Num__c", Type: "Number", Precision: 18, Scale: 2}, "1/3")
	defaultField(t, f, metadata.FieldInput{Name: "Dv_At__c", Type: "DateTime"}, "NOW()")
	var exchanges []map[string]any
	exchange := func(fx readFixture, object string, status int) {
		t.Helper()
		target := apiBase + "candidate/sobjects/" + object + "/defaultValues"
		w := bodyValidationRequest(t, fx.h, "GET", target, "", fx.token)
		if w.Code != status {
			t.Fatalf("GET %s: %d %s", object, w.Code, w.Body.String())
		}
		exchanges = append(exchanges, map[string]any{"method": "GET", "path": target, "request": map[string]any{"contentType": nil},
			"response": map[string]any{"status": w.Code, "contentType": w.Header().Get("Content-Type"), "body": w.Body.String()}})
	}
	exchange(f.readFixture, "Account", 200)
	exchange(f.newUser("dv-openapi", "Standard User"), "Account", 200)
	exchange(f.newUser("dv-openapi-ro", "Read Only"), "Account", 403)
	exchange(f.readFixture, "Nope__c", 404)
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
 exchange.response.body=new TextEncoder().encode(exchange.response.body);
 const result=validator.validate(exchange);
 if (result.requestIssues.length || result.responseIssues.length) throw new Error(JSON.stringify({method:exchange.method,path:exchange.path,...result,body:new TextDecoder().decode(exchange.response.body)}));
 n++;
}
console.log(n+' default value exchanges validated');`
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", script)
	cmd.Dir = nodeDir
	cmd.Stdin = bytes.NewReader(b)
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("traffic validation (needs npm ci in compat/clients/node): %v\n%s", e, out)
	}
	t.Log(string(out))
}
