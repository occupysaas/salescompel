package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

// bulkReq sends one request through the real handler.
func (f readFixture) bulkReq(method, path, ctype string, body io.Reader) *httptest.ResponseRecorder {
	f.t.Helper()
	r := httptest.NewRequest(method, apiBase+path, body)
	r.Header.Set("Authorization", "Bearer "+f.token)
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}

func (f readFixture) bulkJSON(method, path, body string) *httptest.ResponseRecorder {
	return f.bulkReq(method, path, "application/json", strings.NewReader(body))
}

func (f readFixture) bulkMap(w *httptest.ResponseRecorder, status int) map[string]any {
	f.t.Helper()
	var m map[string]any
	if w.Code != status || json.Unmarshal(w.Body.Bytes(), &m) != nil {
		f.t.Fatalf("status %d (want %d): %s", w.Code, status, w.Body.String())
	}
	return m
}

func (f readFixture) newIngest(body string) string {
	f.t.Helper()
	if body == "" {
		body = `{"object":"Account","operation":"insert"}`
	}
	return f.bulkMap(f.bulkJSON("POST", "jobs/ingest", body), 200)["id"].(string)
}

// setBulkState forces a state a worker would set (no worker runs in these tests).
func (f readFixture) setBulkState(id, state string) {
	f.sqlAs("UPDATE sc_bulk.jobs SET state=$2 WHERE tenant_id=$1 AND id=$3", f.tenant, state, id)
}

// topKeys lists the keys of a JSON object in document order.
func topKeys(t *testing.T, raw []byte) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, e := dec.Token(); e != nil {
		t.Fatal(e)
	}
	var keys []string
	for dec.More() {
		k, _ := dec.Token()
		keys = append(keys, k.(string))
		var skip json.RawMessage
		if e := dec.Decode(&skip); e != nil {
			t.Fatal(e)
		}
	}
	return keys
}

func bulkTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, e := os.ReadFile("testdata/bulk/" + name)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

// observedBody returns the recorded response body of file's main response,
// or of the variant named variant.
func observedBody(t *testing.T, file, variant string) (int, json.RawMessage) {
	t.Helper()
	var d struct {
		Response struct {
			Status int             `json:"status"`
			Body   json.RawMessage `json:"body"`
		} `json:"response"`
		Variants []struct {
			Case     string `json:"case"`
			Response struct {
				Status int             `json:"status"`
				Body   json.RawMessage `json:"body"`
			} `json:"response"`
		} `json:"variants"`
	}
	if e := json.Unmarshal(bulkTestdata(t, file), &d); e != nil {
		t.Fatal(e)
	}
	for _, v := range d.Variants {
		if v.Case == variant {
			return v.Response.Status, v.Response.Body
		}
	}
	return d.Response.Status, d.Response.Body
}

func sameShape(t *testing.T, label string, got *httptest.ResponseRecorder, file, variant string) {
	t.Helper()
	status, want := observedBody(t, file, variant)
	if got.Code != status {
		t.Fatalf("%s: status %d, observed %d: %s", label, got.Code, status, got.Body.String())
	}
	if g, w := topKeys(t, got.Body.Bytes()), topKeys(t, want); strings.Join(g, ",") != strings.Join(w, ",") {
		t.Fatalf("%s: keys %v, observed %v", label, g, w)
	}
	var gm, wm map[string]any
	_ = json.Unmarshal(got.Body.Bytes(), &gm)
	_ = json.Unmarshal(want, &wm)
	for _, k := range []string{"operation", "object", "state", "concurrencyMode", "contentType", "apiVersion", "lineEnding", "columnDelimiter", "jobType"} {
		if gm[k] != wm[k] {
			t.Fatalf("%s: %s = %v, observed %v", label, k, gm[k], wm[k])
		}
	}
	if id, _ := gm["id"].(string); len(id) != 18 || !strings.HasPrefix(id, "750") {
		t.Fatalf("%s: id %q", label, id)
	}
	if u, ok := gm["contentUrl"].(string); ok && u != "services/data/v65.0/jobs/ingest/"+gm["id"].(string)+"/batches" {
		t.Fatalf("%s: contentUrl %q", label, u)
	}
}

func TestBulkHTTPCreate(t *testing.T) {
	f := newReadFixture(t)
	sameShape(t, "ingest", f.bulkJSON("POST", "jobs/ingest", `{"object":"Account","operation":"insert","lineEnding":"LF"}`), "ingest-create.json", "")
	sameShape(t, "query", f.bulkJSON("POST", "jobs/query", `{"operation":"query","query":"SELECT Id, Name FROM Account"}`), "query-create.json", "")
	// With every option but assignmentRuleId: columnDelimiter echoes,
	// externalIdFieldName appears. An assignmentRuleId must now name a Lead rule
	// on a Lead job (D76-10, TestBulkAssignmentRuleIDInvalid).
	m := f.bulkMap(f.bulkJSON("POST", "jobs/ingest", `{"object":"Account","operation":"insert","columnDelimiter":"PIPE","lineEnding":"CRLF"}`), 200)
	if m["columnDelimiter"] != "PIPE" || m["lineEnding"] != "CRLF" {
		t.Fatal(m)
	}
}

func TestBulkHTTPUploadCloseGetDelete(t *testing.T) {
	f := newReadFixture(t)
	id := f.newIngest("")
	w := f.bulkReq("PUT", "jobs/ingest/"+id+"/batches", "text/csv; charset=UTF-8", strings.NewReader("Name\nBulk One\n"))
	if w.Code != 201 || w.Body.Len() != 0 {
		t.Fatal(w.Code, w.Body.String())
	}
	m := f.bulkMap(f.bulkJSON("GET", "jobs/ingest/"+id, ""), 200)
	if m["state"] != "Open" || m["numberRecordsProcessed"] != float64(0) || m["jobType"] != "V2Ingest" {
		t.Fatal(m)
	}
	closed := f.bulkJSON("PATCH", "jobs/ingest/"+id, `{"state":"UploadComplete"}`)
	if m = f.bulkMap(closed, 200); m["state"] != "UploadComplete" || m["jobType"] != nil || m["contentUrl"] != nil {
		t.Fatal(m)
	}
	// Abort: a second open job.
	other := f.newIngest("")
	if m = f.bulkMap(f.bulkJSON("PATCH", "jobs/ingest/"+other, `{"state":"Aborted"}`), 200); m["state"] != "Aborted" {
		t.Fatal(m)
	}
	// A running job cannot be deleted; an aborted one can, once.
	if w = f.bulkJSON("DELETE", "jobs/ingest/"+id, ""); w.Code != 400 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = f.bulkJSON("DELETE", "jobs/ingest/"+other, ""); w.Code != 204 || w.Body.Len() != 0 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = f.bulkJSON("GET", "jobs/ingest/"+other, ""); w.Code != 404 {
		t.Fatal(w.Code, w.Body.String())
	}
}

// A job of one kind is not found under the other's path, and a query job
// aborts and deletes like an ingest job.
func TestBulkHTTPQueryJobLifecycle(t *testing.T) {
	f := newReadFixture(t)
	q := f.bulkMap(f.bulkJSON("POST", "jobs/query", `{"operation":"query","query":"SELECT Id FROM Account"}`), 200)["id"].(string)
	if w := f.bulkJSON("GET", "jobs/ingest/"+q, ""); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if m := f.bulkMap(f.bulkJSON("GET", "jobs/query/"+q, ""), 200); m["jobType"] != "V2Query" || m["totalProcessingTime"] == nil {
		t.Fatal(m)
	}
	if m := f.bulkMap(f.bulkJSON("PATCH", "jobs/query/"+q, `{"state":"Aborted"}`), 200); m["state"] != "Aborted" {
		t.Fatal(m)
	}
	if w := f.bulkJSON("DELETE", "jobs/query/"+q, ""); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
}

// Chunked transfer (no Content-Length) uploads, as the pinned clients send it.
func TestBulkHTTPUploadChunked(t *testing.T) {
	f := newReadFixture(t)
	id := f.newIngest("")
	r := httptest.NewRequest("PUT", apiBase+"jobs/ingest/"+id+"/batches", io.NopCloser(strings.NewReader("Name\nChunked\n")))
	r.ContentLength = -1
	r.TransferEncoding = []string{"chunked"}
	r.Header.Set("Authorization", "Bearer "+f.token)
	r.Header.Set("Content-Type", "text/csv")
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
}

// bulkSource yields n bytes of CSV-ish data without holding them.
type bulkSource struct{ left, read int64 }

func (c *bulkSource) Read(p []byte) (int, error) {
	if c.left <= 0 {
		return 0, io.EOF
	}
	n := int64(len(p))
	if n > c.left {
		n = c.left
	}
	for i := range p[:n] {
		p[i] = 'a'
	}
	c.left -= n
	c.read += n
	return int(n), nil
}

func TestBulkHTTPUploadTooLarge(t *testing.T) {
	f := newReadFixture(t)
	svc := f.s.Bulk()
	svc.UploadLimit = 3 << 20 // the hook stands in for 100 MB
	t.Cleanup(func() { svc.UploadLimit = 0 })
	id := f.newIngest("")
	src := &bulkSource{left: 64 << 20}
	w := f.bulkReq("PUT", "jobs/ingest/"+id+"/batches", "text/csv", src)
	var errs []map[string]any
	if json.Unmarshal(w.Body.Bytes(), &errs) != nil || w.Code != 413 || len(errs) != 1 || errs[0]["errorCode"] != "BULK_API_ERROR" ||
		!strings.Contains(errs[0]["message"].(string), "exceeds the limit") {
		t.Fatal(w.Code, w.Body.String())
	}
	if src.read >= 16<<20 {
		t.Fatalf("read %d bytes before refusing", src.read)
	}
	// Nothing was stored: the job still takes its upload.
	if w = f.bulkReq("PUT", "jobs/ingest/"+id+"/batches", "text/csv", strings.NewReader("Name\nx\n")); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestBulkHTTPMultipartCreate(t *testing.T) {
	f := newReadFixture(t)
	body := "------B\r\nContent-Disposition: form-data; name=\"job\"\r\nContent-Type: application/json\r\n\r\n" +
		`{"object":"Account","operation":"insert","lineEnding":"LF"}` + "\r\n------B\r\nContent-Disposition: form-data; name=\"content\"; filename=\"content\"\r\nContent-Type: text/csv\r\n\r\nName\nMP1\n\r\n------B--\r\n"
	w := f.bulkReq("POST", "jobs/ingest", "multipart/form-data; boundary=----B", strings.NewReader(body))
	sameShape(t, "multipart", w, "ingest-create.json", "multipart")
	id := f.bulkMap(w, 200)["id"].(string)
	// The upload is stored: the job is closed and a second PUT is refused.
	if w = f.bulkReq("PUT", "jobs/ingest/"+id+"/batches", "text/csv", strings.NewReader("Name\nx\n")); w.Code != 400 {
		t.Fatal(w.Code, w.Body.String())
	}
}

// One request cannot leave a row of open jobs behind (F48-28).
func TestBulkHTTPMultipartOneJob(t *testing.T) {
	part := func(name, contentType, body string) string {
		return "------B\r\nContent-Disposition: form-data; name=\"" + name + "\"\r\nContent-Type: " + contentType + "\r\n\r\n" + body + "\r\n"
	}
	job, content := part("job", "application/json", bulkIngestJob), part("content", "text/csv", "Name\nMP2\n")
	for name, body := range map[string]string{"job twice": job + job + content, "job after content": job + content + job} {
		f := newReadFixture(t)
		w := f.bulkReq("POST", "jobs/ingest", "multipart/form-data; boundary=----B", strings.NewReader(body+"------B--\r\n"))
		if w.Code != 400 || !strings.Contains(w.Body.String(), `"errorCode":"API_ERROR"`) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
		var states string
		f.sqlScan(&states, "SELECT coalesce(string_agg(state, ','), '') FROM sc_bulk.jobs WHERE tenant_id=$1", f.tenant)
		if states != "Aborted" {
			t.Errorf("%s: job states %q, want one Aborted", name, states)
		}
		// The refused request keeps no upload, also when its content part was stored.
		var stored int
		f.sqlScan(&stored, "SELECT coalesce(sum(length(data)), 0)::int + count(*)::int FROM sc_bulk.files WHERE tenant_id=$1", f.tenant)
		if stored != 0 {
			t.Errorf("%s: %d bytes and rows of the upload are left", name, stored)
		}
	}
}

// A multipart create whose body ends before the closing boundary is the
// client's error, and leaves no open job and no upload behind.
func TestBulkHTTPMultipartCutShort(t *testing.T) {
	job := "------B\r\nContent-Disposition: form-data; name=\"job\"\r\nContent-Type: application/json\r\n\r\n" + bulkIngestJob
	content := "\r\n------B\r\nContent-Disposition: form-data; name=\"content\"\r\nContent-Type: text/csv\r\n\r\nName\nMP3\n"
	for name, body := range map[string]string{"in the job part": job, "in the content part": job + content} {
		f := newReadFixture(t)
		w := f.bulkReq("POST", "jobs/ingest", "multipart/form-data; boundary=----B", strings.NewReader(body))
		if w.Code != 400 || !strings.Contains(w.Body.String(), `"errorCode":"API_ERROR"`) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
		var left int
		f.sqlScan(&left, "SELECT (SELECT count(*) FROM sc_bulk.jobs WHERE tenant_id=$1 AND state<>'Aborted')::int + (SELECT count(*) FROM sc_bulk.files WHERE tenant_id=$1)::int", f.tenant)
		if left != 0 {
			t.Errorf("%s: %d open jobs and upload rows are left", name, left)
		}
	}
}

// A job part over 1 MiB is refused as a whole; its first 1 MiB is not taken
// for the job.
func TestBulkHTTPMultipartJobPartLimit(t *testing.T) {
	part := func(body string) string {
		return "------B\r\nContent-Disposition: form-data; name=\"job\"\r\nContent-Type: application/json\r\n\r\n" + body + "\r\n------B--\r\n"
	}
	f := newReadFixture(t)
	for name, tc := range map[string]struct {
		pad  int
		want string
	}{"at the limit": {1<<20 - len(bulkIngestJob), `"errorCode":"INVALIDJOB"`}, "one byte over": {1<<20 - len(bulkIngestJob) + 1, `"errorCode":"JSON_PARSER_ERROR"`}} {
		w := f.bulkReq("POST", "jobs/ingest", "multipart/form-data; boundary=----B", strings.NewReader(part(bulkIngestJob+strings.Repeat(" ", tc.pad))))
		if w.Code != 400 || !strings.Contains(w.Body.String(), tc.want) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	var open int
	f.sqlScan(&open, "SELECT count(*)::int FROM sc_bulk.jobs WHERE tenant_id=$1 AND state<>'Aborted'", f.tenant)
	if open != 0 {
		t.Errorf("%d jobs left open", open)
	}
}

// goneAfter ends the request's context once its text is read, as a client does
// that resets the stream.
type goneAfter struct {
	io.Reader
	cancel context.CancelFunc
}

func (g goneAfter) Read(b []byte) (int, error) {
	n, e := g.Reader.Read(b)
	if e == io.EOF {
		g.cancel()
		return n, context.Canceled
	}
	return n, e
}

// A client that goes away after the job part leaves no open job (F48-28).
func TestBulkHTTPMultipartClientGone(t *testing.T) {
	f := newReadFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	body := "------B\r\nContent-Disposition: form-data; name=\"job\"\r\nContent-Type: application/json\r\n\r\n" + bulkIngestJob + "\r\n------B\r\n"
	r := httptest.NewRequest("POST", apiBase+"jobs/ingest", goneAfter{strings.NewReader(body), cancel}).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer "+f.token)
	r.Header.Set("Content-Type", "multipart/form-data; boundary=----B")
	f.h.ServeHTTP(httptest.NewRecorder(), r)
	var states string
	f.sqlScan(&states, "SELECT coalesce(string_agg(state, ','), '') FROM sc_bulk.jobs WHERE tenant_id=$1", f.tenant)
	if states != "Aborted" {
		t.Fatalf("job states %q, want one Aborted", states)
	}
}

func TestBulkHTTPListPaging(t *testing.T) {
	f := newReadFixture(t)
	svc := f.s.Bulk()
	svc.ListPageSize = 2
	t.Cleanup(func() { svc.ListPageSize = 0 })
	var ids []string
	for range 5 {
		ids = append(ids, f.newIngest(""))
	}
	seen := map[string]bool{}
	path, pages := "jobs/ingest?jobType=V2Ingest", 0
	for path != "" {
		w := f.bulkJSON("GET", path, "")
		m := f.bulkMap(w, 200)
		if k := topKeys(t, w.Body.Bytes()); strings.Join(k, ",") != "done,nextRecordsUrl,records" {
			t.Fatal(k)
		}
		for _, r := range m["records"].([]any) {
			seen[r.(map[string]any)["id"].(string)] = true
		}
		pages++
		next, _ := m["nextRecordsUrl"].(string)
		if (next == "") != (m["done"] == true) {
			t.Fatal(m)
		}
		path = strings.TrimPrefix(next, apiBase)
	}
	if pages != 3 || len(seen) != 5 {
		t.Fatalf("%d pages, %d jobs", pages, len(seen))
	}
	for _, id := range ids {
		if !seen[id] {
			t.Fatal("missing", id)
		}
	}
	// Unfiltered ingest list on its last page has no nextRecordsUrl key (D32-08).
	svc.ListPageSize = 0
	w := f.bulkJSON("GET", "jobs/ingest", "")
	if k := topKeys(t, w.Body.Bytes()); strings.Join(k, ",") != "done,records" {
		t.Fatal(k)
	}
	// A query list always carries nextRecordsUrl: null.
	w = f.bulkJSON("GET", "jobs/query", "")
	if k := topKeys(t, w.Body.Bytes()); strings.Join(k, ",") != "done,nextRecordsUrl,records" || f.bulkMap(w, 200)["nextRecordsUrl"] != nil {
		t.Fatal(w.Body.String())
	}
	if w = f.bulkJSON("GET", "jobs/ingest?isPkChunkingEnabled=true", ""); len(f.bulkMap(w, 200)["records"].([]any)) != 0 {
		t.Fatal(w.Body.String())
	}
}

func TestBulkHTTPLimitInfoAndUsage(t *testing.T) {
	f := newReadFixture(t)
	count := func() (n int64) {
		f.sqlScan(&n, "SELECT coalesce(sum(requests),0) FROM sc_setup.api_usage WHERE tenant_id=$1", f.tenant)
		return
	}
	id := f.newIngest("")
	reqs := []struct{ m, path, ct, body string }{
		{"POST", "jobs/ingest", "application/json", `{"object":"Account","operation":"insert"}`},
		{"PUT", "jobs/ingest/" + id + "/batches", "text/csv", "Name\nx\n"},
		{"GET", "jobs/ingest/" + id, "", ""},
		{"GET", "jobs/ingest", "", ""},
		{"GET", "jobs/query", "", ""},
		{"PATCH", "jobs/ingest/" + id, "application/json", `{"state":"Aborted"}`},
		{"DELETE", "jobs/ingest/" + id, "", ""},
		{"GET", "jobs/ingest/nope", "", ""},
	}
	for _, c := range reqs {
		before := count()
		w := f.bulkReq(c.m, c.path, c.ct, strings.NewReader(c.body))
		if !regexp.MustCompile(`^api-usage=\d+/\d+$`).MatchString(w.Header().Get("Sforce-Limit-Info")) {
			t.Fatalf("%s %s: no Sforce-Limit-Info (status %d)", c.m, c.path, w.Code)
		}
		if after := count(); after != before+1 {
			t.Fatalf("%s %s: api_usage %d -> %d", c.m, c.path, before, after)
		}
	}
	// Without a token nothing is counted and nothing is reachable.
	r := httptest.NewRequest("GET", apiBase+"jobs/ingest", nil)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
}

// Another user's jobs are not found (D32-05).
func TestBulkHTTPVisibility(t *testing.T) {
	w := newWriteFixture(t)
	other := w.newUser("bulkbob", "Standard User")
	id := w.newIngest("")
	if rec := other.bulkJSON("GET", "jobs/ingest/"+id, ""); rec.Code == 200 {
		t.Fatal("another user read the job")
	}
	if rec := other.bulkJSON("GET", "jobs/ingest", ""); rec.Code == 200 && strings.Contains(rec.Body.String(), id) {
		t.Fatal("another user listed the job")
	}
}

func TestBulkHTTPDeletedJobIsGone(t *testing.T) {
	f := newReadFixture(t)
	id := f.newIngest("")
	f.bulkJSON("PATCH", "jobs/ingest/"+id, `{"state":"Aborted"}`)
	if w := f.bulkJSON("DELETE", "jobs/ingest/"+id, ""); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if w := f.bulkJSON("GET", "jobs/ingest/"+id, ""); w.Code != 404 || !strings.Contains(w.Body.String(), "The requested resource does not exist") {
		t.Fatal(w.Code, w.Body.String())
	}
}
