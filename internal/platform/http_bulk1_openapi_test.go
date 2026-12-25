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

// TestBulk1OpenAPI validates real Bulk API 1.0 handler exchanges with the
// candidate traffic validator. Node dependencies stay optional.
func TestBulk1OpenAPI(t *testing.T) {
	nodeDir, e := filepath.Abs("../../compat/clients/node")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(nodeDir, "node_modules/tsx")); e != nil {
		t.Skip("install compat/clients/node dependencies for traffic validation")
	}
	f := newReadFixture(t)
	var exchanges []map[string]any
	// call sends one 1.0 request and records it for the validator.
	call := func(method, path, ctype, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, bulk1Prefix+"65.0/"+path, strings.NewReader(body))
		req.Header.Set("X-SFDC-Session", f.token)
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
		}
		request := map[string]any{"contentType": nil}
		if ctype != "" {
			request["contentType"] = ctype
		}
		if body != "" {
			request["body"] = body
		}
		var ct any
		if v := rec.Header().Get("Content-Type"); v != "" {
			ct = v
		}
		exchanges = append(exchanges, map[string]any{"method": method, "path": bulk1Prefix + "65.0/" + path,
			"request": request, "response": map[string]any{"status": rec.Code, "contentType": ct, "body": rec.Body.String()}})
		return rec
	}
	const (
		xmlType  = "text/xml"
		jsonType = "application/json"
		csvType  = "text/csv"
	)
	jobXML := `<jobInfo xmlns="http://www.force.com/2009/06/asyncapi/dataload"><operation>insert</operation><object>Account</object><contentType>CSV</contentType></jobInfo>`
	job := v1AnyID(t, call("POST", "job", xmlType, jobXML, 200).Body.String())
	call("GET", "job/"+job, "", "", 200)
	batch := v1AnyID(t, call("POST", "job/"+job+"/batch", csvType, "Name\nOpenAPI one\n", 201).Body.String())
	call("GET", "job/"+job+"/batch", "", "", 200)
	call("GET", "job/"+job+"/batch/"+batch, "", "", 200)
	call("GET", "job/"+job+"/batch/"+batch+"/request", "", "", 200)
	f.runV1Batch(job, batch)
	call("GET", "job/"+job+"/batch/"+batch+"/result", "", "", 200)
	call("GET", "job/"+job+"/batch/"+batch+"/result/1", "", "", 200)
	call("POST", "job/"+job, jsonType, `{"state":"Closed"}`, 200)
	call("DELETE", "job/"+job, "", "", 204)

	// A JSON job: JSON answers throughout, a JSON batch and an abort.
	jw := call("POST", "job", jsonType, `{"operation":"insert","object":"Contact","contentType":"JSON"}`, 200)
	jsonJob := v1AnyID(t, jw.Body.String())
	call("GET", "job/"+jsonJob, "", "", 200)
	call("POST", "job/"+jsonJob, jsonType, `{"state":"Aborted"}`, 200)

	// A query job: the result-list and one page.
	qj := v1AnyID(t, call("POST", "job", xmlType, `<jobInfo xmlns="http://www.force.com/2009/06/asyncapi/dataload"><operation>query</operation><object>Account</object><contentType>CSV</contentType></jobInfo>`, 200).Body.String())
	qb := v1AnyID(t, call("POST", "job/"+qj+"/batch", csvType, "SELECT Id, Name FROM Account", 201).Body.String())
	f.runV1Batch(qj, qb)
	call("GET", "job/"+qj+"/batch/"+qb+"/result", "", "", 200)
	call("GET", "job/"+qj+"/batch/"+qb+"/result/1", "", "", 200)

	input, e := json.Marshal(exchanges)
	if e != nil {
		t.Fatal(e)
	}
	script := `import {readFileSync} from 'node:fs';
import {loadCandidateOpenAPI} from './src/candidate-openapi-contract.ts';
import {createCandidateTrafficValidator} from './src/candidate-openapi-traffic.ts';
const validator=await createCandidateTrafficValidator(await loadCandidateOpenAPI());
const seen=new Set();
for (const exchange of JSON.parse(readFileSync(0,'utf8'))) {
 exchange.request.body=exchange.request.body===undefined?undefined:new TextEncoder().encode(exchange.request.body);
 exchange.response.body=new TextEncoder().encode(exchange.response.body);
 const result=validator.validate(exchange);
 if (result.requestIssues.length || result.responseIssues.length) throw new Error(JSON.stringify({method:exchange.method,path:exchange.path,...result}));
 seen.add(result.operationId);
}
if (seen.size!==10) throw new Error('operations seen: '+[...seen].sort().join(','));
console.log('Bulk API 1.0 exchanges validated, 10 operations');`
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", script)
	cmd.Dir = nodeDir
	cmd.Stdin = bytes.NewReader(input)
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("candidate traffic: %v\n%s", e, out)
	}
	t.Log(string(out))
}
