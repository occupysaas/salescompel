package platform

import (
	"context"
	"encoding/base64"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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
	c, err := f.s.Bulk().Housekeep(ctx, time.Now())
	if err != nil || c.Blobs < 1 {
		t.Fatalf("%+v %v", c, err)
	}
	if w := f.rawGet("sobjects/Attachment/"+used+"/Body", f.token); w.Code != 200 || w.Body.String() != "kept body" {
		t.Fatalf("used body: %d %q", w.Code, w.Body.String())
	}
}
