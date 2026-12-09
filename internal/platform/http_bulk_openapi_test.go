package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"salescompel/internal/bulk"
)

// TestBulkOpenAPI validates real Bulk handler exchanges (Plan 32) with the
// candidate traffic validator. Node dependencies stay optional.
func TestBulkOpenAPI(t *testing.T) {
	nodeDir, e := filepath.Abs("../../compat/clients/node")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(nodeDir, "node_modules/tsx")); e != nil {
		t.Skip("install compat/clients/node dependencies for traffic validation")
	}
	w := newWriteFixture(t)
	f := w.readFixture
	var exchanges []map[string]any
	call := func(method, path, ctype, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		var rec *httptest.ResponseRecorder
		if ctype == "" && body == "" {
			rec = f.bulkReq(method, path, "", strings.NewReader(""))
		} else {
			rec = f.bulkReq(method, path, ctype, strings.NewReader(body))
		}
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
		exchanges = append(exchanges, map[string]any{"method": method, "path": apiBase + path, "request": request,
			"response": map[string]any{"status": rec.Code, "contentType": ct, "body": rec.Body.String()}})
		return rec
	}
	id := func(rec *httptest.ResponseRecorder) string {
		var m map[string]any
		if e := json.Unmarshal(rec.Body.Bytes(), &m); e != nil {
			t.Fatal(e)
		}
		return m["id"].(string)
	}
	const js = "application/json"

	// Ingest: create, upload, info, close, results, list, abort, delete.
	open := id(call("POST", "jobs/ingest", js, `{"object":"Account","operation":"insert"}`, 200))
	call("GET", "jobs/ingest/"+open, "", "", 200)
	call("GET", "jobs/ingest/"+open+"/successfulResults", "", "", 204)
	call("PUT", "jobs/ingest/"+open+"/batches", "text/csv", "Name\nOpenAPI one\n,\n", 201)
	call("PUT", "jobs/ingest/"+open+"/batches", "text/csv", "Name\nagain\n", 400)
	call("PATCH", "jobs/ingest/"+open, js, `{"state":"UploadComplete"}`, 200)
	f.runBulkJob(open)
	call("GET", "jobs/ingest/"+open, "", "", 200)
	for _, file := range []string{"successfulResults", "failedResults", "unprocessedrecords"} {
		call("GET", "jobs/ingest/"+open+"/"+file, "", "", 200)
	}
	call("GET", "jobs/ingest", "", "", 200)
	call("GET", "jobs/ingest?isPkChunkingEnabled=false&jobType=V2Ingest", "", "", 200)
	multi := "------B\r\nContent-Disposition: form-data; name=\"job\"\r\nContent-Type: application/json\r\n\r\n" +
		`{"object":"Account","operation":"insert","lineEnding":"LF"}` + "\r\n------B\r\nContent-Disposition: form-data; name=\"content\"; filename=\"content\"\r\nContent-Type: text/csv\r\n\r\nName\nMP1\n\r\n------B--\r\n"
	call("POST", "jobs/ingest", "multipart/form-data; boundary=----B", multi, 200)
	upsert := id(call("POST", "jobs/ingest", js, `{"object":"Contact","operation":"insert","columnDelimiter":"PIPE","lineEnding":"CRLF"}`, 200))
	call("PATCH", "jobs/ingest/"+upsert, js, `{"state":"Aborted"}`, 200)
	call("DELETE", "jobs/ingest/"+upsert, "", "", 204)
	call("GET", "jobs/ingest/"+upsert, "", "", 404)
	// A wrong media type is outside the declared request media, so it is not recorded.
	if rec := f.bulkReq("PUT", "jobs/ingest/"+open+"/batches", "application/json", strings.NewReader("[]")); rec.Code != 409 {
		t.Fatal(rec.Code, rec.Body.String())
	}
	call("POST", "jobs/ingest", js, `{"object":"Account","operation":"insert","lineEnding":"LF","columnDelimiter":"COMMA","contentType":"CSV"}`, 200)
	call("POST", "jobs/ingest", js, `{"object":"Nope__c","operation":"insert"}`, 400)

	// Query: create, run, info, results in pages, list, delete.
	q := id(call("POST", "jobs/query", js, `{"operation":"query","query":"SELECT Id, Name FROM Account"}`, 200))
	j, e := f.s.Bulk().Get(context.Background(), Principal{Tenant: f.tenant, User: f.user}, bulk.KindQuery, q)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.s.Bulk().ProcessQuery(context.Background(), &j, nil); e != nil {
		t.Fatal(e)
	}
	call("GET", "jobs/query/"+q, "", "", 200)
	call("GET", "jobs/query/"+q+"/results", "", "", 200)
	call("GET", "jobs/query/"+q+"/results?maxRecords=1", "", "", 200)
	call("GET", "jobs/query", "", "", 200)
	call("PATCH", "jobs/query/"+q, js, `{"state":"Aborted"}`, 400)
	call("DELETE", "jobs/query/"+q, "", "", 204)
	call("GET", "jobs/query/"+q, "", "", 404)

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
if (seen.size!==15) throw new Error('operations seen: '+[...seen].sort().join(','));
console.log('Bulk exchanges validated, 15 operations');`
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", script)
	cmd.Dir = nodeDir
	cmd.Stdin = bytes.NewReader(input)
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("candidate traffic: %v\n%s", e, out)
	}
	t.Log(string(out))
}
