package platform

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"salescompel/internal/bulk"
)

// runBulkJob processes a closed job as a worker would.
func (f readFixture) runBulkJob(id string) {
	f.t.Helper()
	svc := f.s.Bulk()
	j, e := svc.Get(context.Background(), Principal{Tenant: f.tenant, User: f.user}, bulk.KindIngest, id)
	if e != nil {
		f.t.Fatal(e)
	}
	if e = svc.ProcessIngest(context.Background(), &j, nil); e != nil {
		f.t.Fatal(e)
	}
}

func (f readFixture) closedIngest(body, csv string) string {
	f.t.Helper()
	id := f.newIngest(body)
	if w := f.bulkReq("PUT", "jobs/ingest/"+id+"/batches", "text/csv", strings.NewReader(csv)); w.Code != 201 {
		f.t.Fatal(w.Code, w.Body.String())
	}
	f.bulkMap(f.bulkJSON("PATCH", "jobs/ingest/"+id, `{"state":"UploadComplete"}`), 200)
	return id
}

func TestBulkIngestHTTPResults(t *testing.T) {
	w := newWriteFixture(t)
	f := w.readFixture
	// Open: 204 and no body for all three files (D32-10).
	open := f.newIngest("")
	for _, file := range []string{"successfulResults", "failedResults", "unprocessedrecords"} {
		if rec := f.bulkJSON("GET", "jobs/ingest/"+open+"/"+file, ""); rec.Code != 204 || rec.Body.Len() != 0 {
			t.Fatalf("Open %s: %d %q", file, rec.Code, rec.Body.String())
		}
	}
	id := f.closedIngest(`{"object":"Account","operation":"insert","columnDelimiter":"PIPE"}`, "Name|Description\nHTTP One|x\n|no name\n")
	f.runBulkJob(id)
	ok := f.bulkJSON("GET", "jobs/ingest/"+id+"/successfulResults", "")
	lines := strings.Split(ok.Body.String(), "\n")
	if ok.Code != 200 || ok.Header().Get("Content-Type") != "text/csv; charset=UTF-8" || lines[0] != `"sf__Id"|"sf__Created"|Name|Description` ||
		!strings.HasSuffix(lines[1], `|"true"|"HTTP One"|"x"`) {
		t.Fatalf("successfulResults %d %q", ok.Code, ok.Body.String())
	}
	bad := f.bulkJSON("GET", "jobs/ingest/"+id+"/failedResults/", "")
	if bad.Code != 200 || !strings.HasPrefix(bad.Body.String(), `"sf__Id"|"sf__Error"|Name|Description`+"\n"+`""|"REQUIRED_FIELD_MISSING:`) ||
		!strings.HasSuffix(bad.Body.String(), `|""|"no name"`+"\n") {
		t.Fatalf("failedResults %d %q", bad.Code, bad.Body.String())
	}
	if rec := f.bulkJSON("GET", "jobs/ingest/"+id+"/unprocessedrecords/", ""); rec.Code != 200 || rec.Body.String() != "Name|Description\n" {
		t.Fatalf("unprocessedrecords %d %q", rec.Code, rec.Body.String())
	}
	// gzip when asked.
	r := httptest.NewRequest("GET", apiBase+"jobs/ingest/"+id+"/successfulResults", nil)
	r.Header.Set("Authorization", "Bearer "+f.token)
	r.Header.Set("Accept-Encoding", "gzip, deflate")
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, r)
	zr, e := gzip.NewReader(rec.Body)
	if e != nil || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip: %v %v", e, rec.Header())
	}
	if plain, _ := io.ReadAll(zr); !bytes.Equal(plain, ok.Body.Bytes()) {
		t.Fatalf("gzip body %q", plain)
	}
	// A wrong line ending fails the job; the unprocessed file is the upload
	// with 200, not Salesforce's 500 (D32-17).
	upload := "Name\r\nCRLF one\r\n"
	failed := f.closedIngest("", upload)
	f.runBulkJob(failed)
	if m := f.bulkMap(f.bulkJSON("GET", "jobs/ingest/"+failed, ""), 200); m["state"] != "Failed" ||
		m["errorMessage"] != "ClientInputError : LineEnding is invalid on user data. Current LineEnding setting is LF" {
		t.Fatal(m)
	}
	if rec := f.bulkJSON("GET", "jobs/ingest/"+failed+"/unprocessedrecords", ""); rec.Code != 200 || rec.Body.String() != upload {
		t.Fatalf("unprocessed after line ending failure: %d %q", rec.Code, rec.Body.String())
	}
	if rec := f.bulkJSON("GET", "jobs/ingest/"+failed+"/successfulResults", ""); rec.Code != 200 || rec.Body.Len() != 0 {
		t.Fatalf("successful after line ending failure: %d %q", rec.Code, rec.Body.String())
	}
	// Another user's results are an unknown job (C3-2); so is a query job's.
	other := w.newUser("bulkresults", "Standard User")
	for _, file := range []string{"successfulResults", "failedResults", "unprocessedrecords"} {
		if rec := other.bulkJSON("GET", "jobs/ingest/"+id+"/"+file, ""); rec.Code != 404 || !strings.Contains(rec.Body.String(), `"NOT_FOUND"`) {
			t.Fatalf("other user %s: %d %s", file, rec.Code, rec.Body.String())
		}
	}
	q := f.bulkMap(f.bulkJSON("POST", "jobs/query", `{"operation":"query","query":"SELECT Id FROM Account"}`), 200)["id"].(string)
	if rec := f.bulkJSON("GET", "jobs/query/"+q+"/successfulResults", ""); rec.Code != 404 {
		t.Fatal(rec.Code, rec.Body.String())
	}
	if rec := f.bulkJSON("POST", "jobs/ingest/"+id+"/successfulResults", ""); rec.Code != 405 {
		t.Fatal(rec.Code, rec.Body.String())
	}
}
