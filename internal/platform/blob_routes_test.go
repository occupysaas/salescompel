package platform

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"salescompel/internal/bulk"
	"salescompel/internal/files"
	"salescompel/internal/records"
)

func setTestBlobStore(t *testing.T, s *Store) {
	t.Helper()
	records.SetBlobStore(files.NewPostgres(s.pool))
	t.Cleanup(func() { records.SetBlobStore(nil) })
}

// rawGet sends a GET and returns the recorder, for bodies that are not JSON.
func (f readFixture) rawGet(path, token string) *httptest.ResponseRecorder {
	f.t.Helper()
	r := httptest.NewRequest("GET", apiBase+path, nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}

func (f readFixture) attachment(content, contentType string) string {
	f.t.Helper()
	body := `{"Name":"a.txt","ParentId":"` + f.account + `","Body":"` + base64.StdEncoding.EncodeToString([]byte(content)) + `"`
	if contentType != "" {
		body += `,"ContentType":"` + contentType + `"`
	}
	code, out := f.do("POST", "sobjects/Attachment", body+"}", false)
	if code != 201 {
		f.t.Fatal(code, out)
	}
	return out.(map[string]any)["id"].(string)
}

func TestDownloadBody(t *testing.T) {
	f := newWriteFixture(t)
	setTestBlobStore(t, f.s)
	id := f.attachment("hello world", "text/plain")
	w := f.rawGet("sobjects/Attachment/"+id+"/Body", f.token)
	if w.Code != 200 || w.Body.String() != "hello world" {
		t.Fatalf("%d %q", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/plain" {
		t.Fatalf("content type %q", ct)
	}
	if w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Content-Disposition") != "" {
		t.Fatalf("headers %v", w.Header())
	}
	// No ContentType: the literal Salesforce serves.
	id = f.attachment("raw", "")
	if w = f.rawGet("sobjects/Attachment/"+id+"/Body", f.token); w.Header().Get("Content-Type") != "application/octetstream" {
		t.Fatalf("default type %q", w.Header().Get("Content-Type"))
	}

	code, out := f.do("POST", "sobjects/ContentVersion", `{"Title":"t","PathOnClient":"t.txt","VersionData":"`+base64.StdEncoding.EncodeToString([]byte("version bytes"))+`"}`, false)
	if code != 201 {
		t.Fatal(code, out)
	}
	vid := out.(map[string]any)["id"].(string)
	w = f.rawGet("sobjects/ContentVersion/"+vid+"/VersionData", f.token)
	if w.Code != 200 || w.Body.String() != "version bytes" || w.Header().Get("Content-Type") != "application/octetstream" {
		t.Fatalf("version: %d %q %q", w.Code, w.Body.String(), w.Header().Get("Content-Type"))
	}
}

func TestDownloadUnreadable404(t *testing.T) {
	f := newWriteFixture(t)
	setTestBlobStore(t, f.s)
	id := f.attachment("secret", "text/plain")
	for _, path := range []string{
		"sobjects/Attachment/001000000000000AAA/Body",
		"sobjects/Attachment/nonsense/Body",
		"sobjects/ContentVersion/068000000000000AAA/VersionData",
		"sobjects/Attachment/" + id + "/Other",
	} {
		w := f.rawGet(path, f.token)
		if w.Code != 404 || !strings.Contains(w.Body.String(), "NOT_FOUND") {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
	// A second tenant's token cannot read it either.
	other := newWriteFixture(t)
	if w := other.rawGet("sobjects/Attachment/"+id+"/Body", other.token); w.Code != 404 {
		t.Fatalf("other tenant: %d", w.Code)
	}
}

func TestBase64InvalidRejected(t *testing.T) {
	f := newWriteFixture(t)
	setTestBlobStore(t, f.s)
	code, out := f.do("POST", "sobjects/Attachment", `{"Name":"a.txt","ParentId":"`+f.account+`","Body":"not base64!!"}`, false)
	if code != 400 || errorCode(out) != "INVALID_FIELD" {
		t.Fatalf("%d %v", code, out)
	}
	code, out = f.do("POST", "sobjects/Attachment", `{"Name":"a.txt","ParentId":"`+f.account+`","Body":42}`, false)
	if code != 400 || errorCode(out) != "INVALID_FIELD" {
		t.Fatalf("number: %d %v", code, out)
	}
}

func TestQueryDoesNotReturnBlob(t *testing.T) {
	f := newWriteFixture(t)
	setTestBlobStore(t, f.s)
	id := f.attachment("hello", "text/plain")
	code, out := f.query("SELECT Id, Name, Body FROM Attachment WHERE Id = '" + id + "'")
	if code != 200 {
		t.Fatal(code, out)
	}
	rec := out.(map[string]any)["records"].([]any)[0].(map[string]any)
	if want := "/services/data/v65.0/sobjects/Attachment/" + id + "/Body"; rec["Body"] != want {
		t.Fatalf("Body = %v, want %s", rec["Body"], want)
	}
	// Reading the record by Id gives the same URL.
	code, out = f.do("GET", "sobjects/Attachment/"+id+"?fields=Body", "", false)
	if code != 200 || out.(map[string]any)["Body"] == nil {
		t.Fatalf("record read: %d %v", code, out)
	}
}

func TestCreateMultipartUnsupported(t *testing.T) {
	f := newWriteFixture(t)
	r := httptest.NewRequest("POST", apiBase+"sobjects/Attachment", strings.NewReader("--x--"))
	r.Header.Set("Authorization", "Bearer "+f.token)
	r.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != 415 || !strings.Contains(w.Body.String(), "UNSUPPORTED_MEDIA_TYPE") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

// Housekeeping sweeps a stored body no record uses and keeps a used one.
func TestBlobHousekeepingSweeps(t *testing.T) {
	f := newWriteFixture(t)
	setTestBlobStore(t, f.s)
	ctx := context.Background()
	used := f.attachment("kept body", "text/plain")
	tx, err := f.s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", f.tenant); err != nil {
		t.Fatal(err)
	}
	if _, _, err = files.NewPostgres(f.s.pool).Put(ctx, tx, f.tenant, strings.NewReader("orphan body"), ""); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	orphan := sha256.Sum256([]byte("orphan body"))
	count := func() (n int) {
		if err := f.s.pool.QueryRow(ctx, "SELECT count(*) FROM sc_files.blobs WHERE tenant_id=$1 AND sha256=$2", f.tenant, hex.EncodeToString(orphan[:])).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count() != 1 {
		t.Fatal("orphan blob not stored")
	}
	c, err := f.s.Bulk().Housekeep(ctx, time.Now())
	if err != nil || c.Blobs < 1 {
		t.Fatalf("%+v %v", c, err)
	}
	if count() != 0 {
		t.Fatal("orphan blob row still there")
	}
	if w := f.rawGet("sobjects/Attachment/"+used+"/Body", f.token); w.Code != 200 || w.Body.String() != "kept body" {
		t.Fatalf("used body: %d %q", w.Code, w.Body.String())
	}
}

// A same-tenant user who cannot read the parent (or the document) gets the
// same 404 as for a missing ID.
func TestDownloadUnreadableBySharing404(t *testing.T) {
	f := newWriteFixture(t)
	setTestBlobStore(t, f.s)
	setOWD(t, f, "Account", "None")
	att := f.attachment("private", "text/plain")
	code, out := f.do("POST", "sobjects/ContentVersion", `{"Title":"t","PathOnClient":"t.txt","VersionData":"`+base64.StdEncoding.EncodeToString([]byte("doc"))+`"}`, false)
	if code != 201 {
		t.Fatal(code, out)
	}
	ver := out.(map[string]any)["id"].(string)
	rep := f.newUser("rep", "Standard User")
	missing := f.rawGet("sobjects/Attachment/00P000000000000AAA/Body", rep.token)
	for path, want := range map[string]string{
		"sobjects/Attachment/" + att + "/Body":            "",
		"sobjects/ContentVersion/" + ver + "/VersionData": "",
	} {
		w := rep.rawGet(path, rep.token)
		if w.Code != 404 || !strings.Contains(w.Body.String(), "NOT_FOUND") || strings.Contains(w.Body.String(), "private") {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		_ = want
		if w.Body.String() != missing.Body.String() {
			t.Fatalf("%s differs from a missing id: %s vs %s", path, w.Body.String(), missing.Body.String())
		}
		if f.rawGet(path, f.token).Code != 200 {
			t.Fatalf("owner cannot read %s", path)
		}
	}
}

func TestQueryRefusesBlobFilterAndSort(t *testing.T) {
	f := newWriteFixture(t)
	setTestBlobStore(t, f.s)
	f.attachment("x", "text/plain")
	for _, q := range []string{
		"SELECT Id FROM Attachment WHERE Body = 'x'",
		"SELECT Id FROM Attachment ORDER BY Body",
		"SELECT COUNT(Id) FROM Attachment GROUP BY Body",
		"SELECT Id FROM Attachment WHERE Id IN (SELECT Id FROM Attachment) AND Body != null",
	} {
		code, out := f.query(q)
		if code != 400 || errorCode(out) != "INVALID_FIELD" {
			t.Fatalf("%s: %d %v", q, code, out)
		}
	}
}

// The real record service refuses a blob column for the whole job.
func TestBulkBlobColumnRealRecords(t *testing.T) {
	f := newWriteFixture(t)
	setTestBlobStore(t, f.s)
	p := bulkAs(t, f, f.user)
	j := bulkRun(t, f, p, bulk.JobSpec{Object: "Attachment", Operation: "insert", LineEnding: "LF"}, "Name,ParentId,Body\nx,"+f.account+",aGVsbG8=\n")
	if j.State != bulk.StateFailed || j.ErrorMessage != "InvalidBatch : Blob field Body is not supported in Bulk API 2.0" {
		t.Fatalf("%s %q", j.State, j.ErrorMessage)
	}
}

// serve opens the runtime, then the bulk worker pool. Downloads keep using
// the runtime's pool: closing the worker pool must not break them.
func TestDownloadAfterBulkWorkerPoolCloses(t *testing.T) {
	f := newWriteFixture(t)
	t.Cleanup(func() { records.SetBlobStore(nil) })
	urls := limitedURLs(t)
	ctx := context.Background()
	runtime, e := OpenRuntime(ctx, StoreConfig{RecordsURL: urls[0], IdentityURL: urls[1]})
	if e != nil {
		t.Fatal(e)
	}
	defer runtime.Close()
	ws, e := OpenBulkWorker(ctx, urls[0], 1)
	if e != nil {
		t.Fatal(e)
	}
	ws.Close()
	f.h = NewHandler(runtime, "")
	id := f.attachment("after workers", "text/plain")
	if w := f.rawGet("sobjects/Attachment/"+id+"/Body", f.token); w.Code != 200 || w.Body.String() != "after workers" {
		t.Fatalf("%d %q", w.Code, w.Body.String())
	}
}

// serve's WriteTimeout must not cut off a large download: serveBlob clears
// the write deadline. A timeout that has already passed proves it without
// depending on how fast the machine is.
func TestDownloadClearsWriteDeadline(t *testing.T) {
	f := newWriteFixture(t)
	setTestBlobStore(t, f.s)
	id := f.attachment("past the deadline", "text/plain")
	srv := httptest.NewUnstartedServer(f.h)
	srv.Config.WriteTimeout = time.Nanosecond
	srv.Start()
	defer srv.Close()
	r, e := http.NewRequest("GET", srv.URL+apiBase+"sobjects/Attachment/"+id+"/Body", nil)
	if e != nil {
		t.Fatal(e)
	}
	r.Header.Set("Authorization", "Bearer "+f.token)
	res, e := srv.Client().Do(r)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	body, e := io.ReadAll(res.Body)
	if e != nil || res.StatusCode != 200 || string(body) != "past the deadline" {
		t.Fatalf("%d %q %v", res.StatusCode, body, e)
	}
}
