package platform

import (
	"context"
	"io"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"salescompel/internal/bulk"
)

// Bulk API 1.0 HTTP journeys through the real handler and record service.
// They need TEST_DATABASE_URL and TEST_RECORDS_URL, like the other tests.

var (
	v1IDPattern     = regexp.MustCompile(`<id>([0-9A-Za-z]{18})</id>`)
	v1JSONIDPattern = regexp.MustCompile(`"id":"([0-9A-Za-z]{18})"`)
)

// v1AnyID is the id of an XML or JSON answer.
func v1AnyID(t *testing.T, body string) string {
	t.Helper()
	if m := v1IDPattern.FindStringSubmatch(body); m != nil {
		return m[1]
	}
	if m := v1JSONIDPattern.FindStringSubmatch(body); m != nil {
		return m[1]
	}
	t.Fatalf("no id in %s", body)
	return ""
}

// v1 sends one Bulk API 1.0 request with the session in X-SFDC-Session, as
// 1.0 clients do.
func (f readFixture) v1(method, path, ctype, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	r := httptest.NewRequest(method, bulk1Prefix+"65.0/"+path, rd)
	r.Header.Set("X-SFDC-Session", f.token)
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}

// v1Job creates a job over HTTP and returns its id.
func (f readFixture) v1Job(op, object, ctype, concurrency string) string {
	f.t.Helper()
	body := `<jobInfo xmlns="http://www.force.com/2009/06/asyncapi/dataload"><operation>` + op + `</operation><object>` + object + `</object><contentType>` + ctype + `</contentType>`
	if concurrency != "" {
		body += `<concurrencyMode>` + concurrency + `</concurrencyMode>`
	}
	body += `</jobInfo>`
	w := f.v1("POST", "job", "application/xml", body)
	if w.Code != 200 {
		f.t.Fatalf("create job: %d %s", w.Code, w.Body.String())
	}
	return v1AnyID(f.t, w.Body.String())
}

// v1Batch adds a batch over HTTP and returns its id.
func (f readFixture) v1Batch(jobID, ctype, payload string) string {
	f.t.Helper()
	w := f.v1("POST", "job/"+jobID+"/batch", ctype, payload)
	if w.Code != 201 {
		f.t.Fatalf("add batch: %d %s", w.Code, w.Body.String())
	}
	return v1AnyID(f.t, w.Body.String())
}

// runV1Batch processes one batch as the worker would.
func (f readFixture) runV1Batch(jobID, batchID string) {
	f.t.Helper()
	svc := f.s.Bulk()
	p := Principal{Tenant: f.tenant, User: f.user}
	b, e := svc.GetV1Batch(context.Background(), p, jobID, batchID)
	if e != nil {
		f.t.Fatal(e)
	}
	if b.Kind == bulk.KindQuery {
		e = svc.ProcessQuery(context.Background(), &b, nil)
	} else {
		e = svc.ProcessIngest(context.Background(), &b, nil)
	}
	if e != nil {
		f.t.Fatal(e)
	}
}

func TestV1IngestJourney(t *testing.T) {
	f := newReadFixture(t)
	job := f.v1Job("insert", "Account", "CSV", "")
	batch := f.v1Batch(job, "text/csv", "Name\nV1 one\nV1 two\n")
	if w := f.v1("GET", "job/"+job+"/batch/"+batch, "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "Queued") {
		t.Fatalf("batch info: %d %s", w.Code, w.Body.String())
	}
	if w := f.v1("GET", "job/"+job+"/batch", "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "<batchInfoList") {
		t.Fatalf("batch list: %d %s", w.Code, w.Body.String())
	}
	if w := f.v1("GET", "job/"+job+"/batch/"+batch+"/request", "", ""); w.Code != 200 || w.Body.String() != "Name\nV1 one\nV1 two\n" {
		t.Fatalf("request: %d %q", w.Code, w.Body.String())
	}
	// Close over JSON, as the CLI can.
	if w := f.v1("POST", "job/"+job, "application/json", `{"state":"Closed"}`); w.Code != 200 || !strings.Contains(w.Body.String(), "Closed") {
		t.Fatalf("close: %d %s", w.Code, w.Body.String())
	}
	f.runV1Batch(job, batch)
	w := f.v1("GET", "job/"+job+"/batch/"+batch+"/result", "", "")
	if w.Code != 200 {
		t.Fatalf("result: %d %s", w.Code, w.Body.String())
	}
	if !strings.HasPrefix(w.Body.String(), `"Id","Success","Created","Error"`) {
		t.Fatalf("result header: %s", w.Body.String())
	}
	if lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n"); len(lines) != 3 {
		t.Fatalf("result rows: %s", w.Body.String())
	}
	// The individual result, by row number, and the job's counters.
	if w := f.v1("GET", "job/"+job+"/batch/"+batch+"/result/1", "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"true"`) {
		t.Fatalf("result one: %d %s", w.Code, w.Body.String())
	}
	if w := f.v1("GET", "job/"+job, "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "<numberRecordsProcessed>2</numberRecordsProcessed>") {
		t.Fatalf("job info: %d %s", w.Code, w.Body.String())
	}
	// The 2.0 API does not see the 1.0 job.
	if w := f.bulkReq("GET", "jobs/ingest/"+job, "", strings.NewReader("")); w.Code != 404 {
		t.Fatalf("2.0 get of a 1.0 job: %d %s", w.Code, w.Body.String())
	}
}

func TestV1XMLJobAndJSONJob(t *testing.T) {
	f := newReadFixture(t)
	// An XML job takes an XML payload and answers XML.
	job := f.v1Job("insert", "Contact", "XML", "")
	batch := f.v1Batch(job, "application/xml", `<sObjects xmlns="http://www.force.com/2009/06/asyncapi/dataload"><sObject><LastName>Xml One</LastName></sObject></sObjects>`)
	if w := f.v1("GET", "job/"+job, "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "<contentType>XML</contentType>") {
		t.Fatalf("xml job info: %d %s", w.Code, w.Body.String())
	}
	if w := f.v1("GET", "job/"+job+"/batch/"+batch+"/request", "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "<sObject>") {
		t.Fatalf("xml request: %d %s", w.Code, w.Body.String())
	}
	f.runV1Batch(job, batch)
	if w := f.v1("GET", "job/"+job+"/batch/"+batch+"/result", "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "<results") {
		t.Fatalf("xml result: %d %s", w.Code, w.Body.String())
	}
	// A JSON job is created with JSON and answers JSON.
	w := f.v1("POST", "job", "application/json", `{"operation":"insert","object":"Contact","contentType":"JSON"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"Open"`) {
		t.Fatalf("json create: %d %s", w.Code, w.Body.String())
	}
	jsonJob := v1AnyID(t, w.Body.String())
	if w := f.v1("GET", "job/"+jsonJob, "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"contentType":"JSON"`) {
		t.Fatalf("json job info: %d %s", w.Code, w.Body.String())
	}
	batch = f.v1Batch(jsonJob, "application/json", `[{"LastName":"Json One"}]`)
	f.runV1Batch(jsonJob, batch)
	if w := f.v1("GET", "job/"+jsonJob+"/batch/"+batch+"/result", "", ""); w.Code != 200 || !strings.HasPrefix(w.Body.String(), "[") {
		t.Fatalf("json result: %d %s", w.Code, w.Body.String())
	}
}

func TestV1QueryJourney(t *testing.T) {
	f := newReadFixture(t)
	f.created("Account", `{"Name":"V1 query one"}`)
	job := f.v1Job("query", "Account", "CSV", "")
	batch := f.v1Batch(job, "text/csv", "SELECT Id, Name FROM Account")
	f.runV1Batch(job, batch)
	w := f.v1("GET", "job/"+job+"/batch/"+batch+"/result", "", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<result-list") || !strings.Contains(w.Body.String(), "<result>1</result>") {
		t.Fatalf("result list: %d %s", w.Code, w.Body.String())
	}
	w = f.v1("GET", "job/"+job+"/batch/"+batch+"/result/1", "", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "V1 query one") || !strings.Contains(w.Body.String(), `"Id"`) {
		t.Fatalf("query page: %d %s", w.Code, w.Body.String())
	}
}

func TestV1AbortAndStates(t *testing.T) {
	f := newReadFixture(t)
	job := f.v1Job("insert", "Account", "CSV", "Serial")
	batch := f.v1Batch(job, "text/csv", "Name\nAbort me\n")
	if w := f.v1("POST", "job/"+job, "application/xml", `<jobInfo xmlns="http://www.force.com/2009/06/asyncapi/dataload"><state>Aborted</state></jobInfo>`); w.Code != 200 || !strings.Contains(w.Body.String(), "<state>Aborted</state>") {
		t.Fatalf("abort: %d %s", w.Code, w.Body.String())
	}
	if w := f.v1("GET", "job/"+job+"/batch/"+batch, "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "Not Processed") {
		t.Fatalf("aborted batch: %d %s", w.Code, w.Body.String())
	}
	if w := f.v1("POST", "job/"+job, "application/json", `{"state":"Closed"}`); w.Code != 400 {
		t.Fatalf("close of an aborted job: %d %s", w.Code, w.Body.String())
	}
}

func TestV1Errors(t *testing.T) {
	f := newReadFixture(t)
	if w := f.v1("GET", "job/750000000000001AAA", "", ""); w.Code != 404 || !strings.Contains(w.Body.String(), "InvalidJob") {
		t.Fatalf("unknown job: %d %s", w.Code, w.Body.String())
	}
	if w := f.v1("DELETE", "job", "", ""); w.Code != 405 {
		t.Fatalf("wrong method: %d", w.Code)
	}
	if w := f.v1("POST", "job", "text/plain", "x"); w.Code != 415 {
		t.Fatalf("wrong media type: %d %s", w.Code, w.Body.String())
	}
	if w := f.v1("POST", "job", "application/json", `{"operation":"merge","object":"Account"}`); w.Code != 400 {
		t.Fatalf("bad operation: %d %s", w.Code, w.Body.String())
	}
	// Every request needs a session.
	r := httptest.NewRequest("POST", bulk1Prefix+"65.0/job", strings.NewReader(""))
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != 401 || !strings.Contains(w.Body.String(), "InvalidSessionId") {
		t.Fatalf("no session: %d %s", w.Code, w.Body.String())
	}
	// Only 65.0 is served.
	r = httptest.NewRequest("POST", bulk1Prefix+"44.0/job", strings.NewReader(""))
	r.Header.Set("X-SFDC-Session", f.token)
	w = httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatalf("old version: %d %s", w.Code, w.Body.String())
	}
}

// A refusal before the 1.0 dispatcher still answers in the 1.0 fault shape.
func TestV1RefusalsUseV1Faults(t *testing.T) {
	f := newReadFixture(t)
	f.profile("Minimum Access")
	w := f.v1("GET", "job/750000000000001AAA", "", "")
	if w.Code != 403 || !strings.Contains(w.Body.String(), "<exceptionCode>API_CURRENTLY_DISABLED</exceptionCode>") {
		t.Fatalf("API disabled: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), `"errorCode"`) {
		t.Fatalf("REST error on a 1.0 path: %s", w.Body.String())
	}
}
