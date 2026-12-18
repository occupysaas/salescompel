package platform

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"testing"
	"time"
)

// TestOpenAPIDescribesFlowFailures sends the run log and error email routes
// through the candidate OpenAPI traffic validator.
func TestOpenAPIDescribesFlowFailures(t *testing.T) {
	f := newErrorMailFixture(t)
	viewer := flowViewUser(f.writeFixture, "failures-openapi", "Failures_OpenAPI", "PermissionsViewAllData")
	f.flush(f.failure(time.Now()))
	f.s.SetMailer(nil)
	f.flush(f.failure(time.Now()))
	f.addFailures("0IA", "X", 1, time.Now(), 0)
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
	exchange(a, "GET", flowFailuresPath, "", 200)
	exchange(a, "GET", flowFailuresPath+"?flow=X&before=0IA000000000000001", "", 200)
	exchange(a, "GET", flowFailuresPath+"?before=nope", "", 400)
	exchange(a, "GET", flowFailuresPath+"/0IA000000000000001", "", 200)
	exchange(a, "DELETE", flowFailuresPath+"/0IA000000000000001", "", 204)
	exchange(a, "GET", flowFailuresPath+"/0IA000000000000001", "", 404)
	exchange(a, "DELETE", flowFailuresPath+"/0IA000000000000001", "", 404)
	exchange(a, "PUT", flowErrorEmailPath, `{"recipients":["ops@example.com"]}`, 200)
	exchange(a, "PUT", flowErrorEmailPath, `{"recipients":["nope"]}`, 400)
	exchange(a, "GET", flowErrorEmailPath, "", 200)
	exchange(viewer, "GET", flowFailuresPath, "", 403)
	exchange(viewer, "GET", flowFailuresPath+"/nope", "", 403)
	exchange(viewer, "GET", flowErrorEmailPath, "", 403)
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
