package platform

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestOpenAPIDescribesFlows sends every candidate/flows route through the
// candidate OpenAPI traffic validator.
func TestOpenAPIDescribesFlows(t *testing.T) {
	nodeDir, e := filepath.Abs("../../compat/clients/node")
	if e != nil {
		t.Fatal(e)
	}
	f := newWriteFixture(t)
	startRuleWorker(t, f.s, f.tenant)
	x, _ := deployFlowVersions(t, f.readFixture, "X", "one", "two")
	due := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	parked := addScheduledItem(t, f.readFixture, x, 1, "process", "pending", due, 0, "")
	f.sqlAs("UPDATE sc_flow.scheduled_items SET due_at=NULL WHERE tenant_id=$1", f.tenant)
	running := addScheduledItem(t, f.readFixture, x, 2, "process", "running", due, 1, "")
	addScheduledItem(t, f.readFixture, x, 3, "schedule", "failed", due, 1, "boom")
	other := flowViewUser(f, "flows-openapi-view-all", "Flows_OpenAPI_View_All", "PermissionsViewAllData")
	var exchanges []map[string]any
	exchange := func(fx readFixture, verb, path string, status int) {
		t.Helper()
		w := bodyValidationRequest(t, fx.h, verb, apiBase+flowsPath+path, "", fx.token)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", verb, path, w.Code, w.Body.String())
		}
		var contentType any
		if v := w.Header().Get("Content-Type"); v != "" {
			contentType = v
		}
		exchanges = append(exchanges, map[string]any{"method": verb, "path": apiBase + flowsPath + path, "request": map[string]any{"contentType": nil}, "response": map[string]any{"status": w.Code, "contentType": contentType, "body": w.Body.String()}})
	}
	a := f.readFixture
	exchange(a, "GET", "", 200)
	exchange(a, "GET", "/X", 200)
	exchange(a, "GET", "/Nope", 404)
	restore := withoutFlowViewSupport(t)
	exchange(a, "POST", "/X/versions/1/activate", 409)
	restore()
	exchange(a, "POST", "/X/versions/2/activate", 200)
	exchange(a, "POST", "/X/deactivate", 200)
	exchange(a, "GET", "/X/scheduled", 200)
	exchange(a, "GET", "/Nope/scheduled", 404)
	exchange(a, "DELETE", "/X/scheduled/"+running, 409)
	exchange(a, "DELETE", "/X/scheduled/"+parked, 204)
	exchange(a, "DELETE", "/X/scheduled/"+parked, 404)
	exchange(other, "GET", "", 403)
	exchange(other, "GET", "/X/scheduled", 403)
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
console.log(n+' flow exchanges validated');`
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", script)
	cmd.Dir = nodeDir
	cmd.Stdin = bytes.NewReader(b)
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("traffic validation (needs npm ci in compat/clients/node): %v\n%s", e, out)
	}
	t.Log(string(out))
}
