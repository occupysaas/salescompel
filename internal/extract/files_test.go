package extract

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"salescompel/internal/bundle"
	"salescompel/internal/dryrun"
)

const fileQuery = "GET /services/data/v65.0/query"

func recordsJSON(recs ...string) string {
	return `{"done":true,"totalSize":` + fmt.Sprint(len(recs)) + `,"records":[` + strings.Join(recs, ",") + `]}`
}

func shaOf(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

var attObj = Object{Name: "Attachment", Fields: []string{"Id", "Name"}, Base64: []string{"Body"}}

func attFake(t *testing.T, bodies map[string]int) *fake {
	f := newFake(t)
	f.handle(fileQuery, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Query().Get("q"), "FROM Attachment") {
			t.Errorf("query %q", r.URL.Query().Get("q"))
		}
		fmt.Fprint(w, recordsJSON(`{"Id":"00P1AAAAAAAAAAA","Name":"a"}`, `{"Id":"00P2AAAAAAAAAAA","Name":"b"}`))
	})
	f.handle("GET /services/data/v65.0/sobjects/Attachment/{id}/Body", func(w http.ResponseWriter, r *http.Request) {
		if code := bodies[r.PathValue("id")]; code != 0 {
			w.WriteHeader(code)
			fmt.Fprint(w, `[{"message":"m","errorCode":"NOT_FOUND"}]`)
			return
		}
		fmt.Fprint(w, "x")
	})
	return f
}

func TestAttachmentBodies(t *testing.T) {
	f := attFake(t, nil)
	c, w, dir := dataEnv(t, f)
	res, entries, err := ExtractFileObject(context.Background(), c, w, attObj)
	if err != nil || res.Rows != 2 || res.Files != 2 || res.DocIDs != nil || len(entries) != 0 {
		t.Fatalf("%v %+v %v", err, res, entries)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	recs := readCSVFile(t, dir+"/data/Attachment.csv")
	want := shaOf("x")
	if strings.Join(recs[0], ",") != "Id,Name,SalesCompelFileSha256" || recs[1][2] != want || recs[2][2] != want {
		t.Fatalf("%q", recs)
	}
	for _, h := range recs[0] {
		if h == "Body" {
			t.Fatal("Body column")
		}
	}
	ents, err := readDir(dir + "/files")
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 1 || ents[0] != want {
		t.Fatalf("files %v", ents)
	}
}

func TestDownloadFailureCounted(t *testing.T) {
	f := attFake(t, map[string]int{"00P1AAAAAAAAAAA": 404})
	c, w, dir := dataEnv(t, f)
	res, entries, err := ExtractFileObject(context.Background(), c, w, attObj)
	if err != nil || res.Rows != 2 || res.Files != 1 {
		t.Fatalf("%v %+v", err, res)
	}
	if len(entries) != 1 || entries[0].Area != "files" || entries[0].Count != 1 || entries[0].Object != "Attachment" ||
		entries[0].Reason != "download failed: 404" {
		t.Fatalf("%+v", entries)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	recs := readCSVFile(t, dir+"/data/Attachment.csv")
	if recs[1][2] != "" || recs[2][2] != shaOf("x") {
		t.Fatalf("%q", recs)
	}
}

func TestContentUrlRowNoDownload(t *testing.T) {
	f := newFake(t)
	cv := Object{Name: "ContentVersion", Fields: []string{"Id", "ContentUrl", "ContentDocumentId"}, Base64: []string{"VersionData"}}
	f.handle(fileQuery, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Query().Get("q"), "WHERE IsLatest = true") {
			t.Errorf("query %q", r.URL.Query().Get("q"))
		}
		fmt.Fprint(w, recordsJSON(`{"Id":"068AAAAAAAAAAAA","ContentUrl":"https://example.com/x","ContentDocumentId":"069A"}`,
			`{"Id":"068BBBBBBBBBBBB","ContentUrl":null,"ContentDocumentId":"069B"}`))
	})
	f.handle("GET /services/data/v65.0/sobjects/ContentVersion/{id}/VersionData", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "x")
	})
	c, w, dir := dataEnv(t, f)
	res, _, err := ExtractFileObject(context.Background(), c, w, cv)
	if err != nil || res.Files != 1 || len(res.DocIDs) != 2 || res.DocIDs[0] != "069A" || res.DocIDs[1] != "069B" {
		t.Fatalf("%v %+v", err, res)
	}
	for _, call := range f.calls() {
		if strings.Contains(call, "068AAAAAAAAAAAA") {
			t.Fatalf("download for link row: %s", call)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	recs := readCSVFile(t, dir+"/data/ContentVersion.csv")
	if recs[1][3] != "" || recs[2][3] != shaOf("x") {
		t.Fatalf("%q", recs)
	}
}

func TestLinksBatched(t *testing.T) {
	f := newFake(t)
	f.handle("GET /services/data/v65.0/sobjects/ContentDocumentLink/describe", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"fields":[{"name":"Id","type":"id"},{"name":"ContentDocumentId","type":"reference"}]}`)
	})
	var queries []string
	re := regexp.MustCompile(`'([^']*)'`)
	f.handle(fileQuery, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		queries = append(queries, q)
		var recs []string
		for _, m := range re.FindAllStringSubmatch(q, -1) {
			recs = append(recs, `{"Id":"06A`+m[1]+`","ContentDocumentId":"`+m[1]+`"}`)
		}
		fmt.Fprint(w, recordsJSON(recs...))
	})
	c, w, dir := dataEnv(t, f)
	ids := make([]string, 450)
	for i := range ids {
		ids[i] = fmt.Sprintf("069%012d", i)
	}
	res, err := ExtractLinks(context.Background(), c, w, ids)
	if err != nil || res.Rows != 450 {
		t.Fatalf("%v %+v", err, res)
	}
	if len(queries) != 3 {
		t.Fatalf("%d queries", len(queries))
	}
	for _, q := range queries {
		if n := len(re.FindAllString(q, -1)); n > 200 || len(q) > maxSOQL {
			t.Fatalf("batch of %d, %d bytes", n, len(q))
		}
		if !strings.Contains(q, "IN ('069") {
			t.Fatalf("not quoted: %q", q)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	recs := readCSVFile(t, dir+"/data/ContentDocumentLink.csv")
	if len(recs) != 451 || recs[0][0] != "Id" {
		t.Fatalf("%d rows", len(recs))
	}
}

func TestFilesBundleValid(t *testing.T) {
	f := attFake(t, nil)
	cvObj := Object{Name: "ContentVersion", Fields: []string{"Id", "ContentUrl", "ContentDocumentId"}}
	c, w, dir := dataEnv(t, f)
	if _, _, err := ExtractFileObject(context.Background(), c, w, attObj); err != nil {
		t.Fatal(err)
	}
	f.mux = http.NewServeMux()
	f.handle(fileQuery, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, recordsJSON(`{"Id":"068AAAAAAAAAAAA","ContentUrl":"https://example.com/x","ContentDocumentId":"069A"}`,
			`{"Id":"068BBBBBBBBBBBB","ContentUrl":null,"ContentDocumentId":"069B"}`))
	})
	f.handle("GET /services/data/v65.0/sobjects/ContentVersion/{id}/VersionData", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "y")
	})
	if _, _, err := ExtractFileObject(context.Background(), c, w, cvObj); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	in, err := bundle.Open([]string{dir}, bundle.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if len(in.Problems) != 0 {
		t.Fatalf("problems %v", in.Problems)
	}
	items := dryrun.ClassifyFiles(in)
	if len(items) == 0 {
		t.Fatal("no items")
	}
	for _, it := range items {
		if it.Code == "file-orphan" || it.Code == "file-missing" {
			t.Fatalf("%+v", it)
		}
	}
}

func readDir(p string) ([]string, error) {
	ents, err := os.ReadDir(p)
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out, err
}

func tempCSVs(t *testing.T, dir string) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(dir, "salescompel-extract-*.csv"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestUnauthorizedDownloadRemovesTemp(t *testing.T) {
	f := attFake(t, map[string]int{"00P1AAAAAAAAAAA": 401})
	c, w, dir := dataEnv(t, f)
	_, _, err := ExtractFileObject(context.Background(), c, w, attObj)
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err %v", err)
	}
	if left := tempCSVs(t, dir); len(left) != 0 {
		t.Fatalf("temp left: %v", left)
	}
}

func TestPassOneCSVInsideBundleDir(t *testing.T) {
	f := newFake(t)
	var during []string
	f.handle(fileQuery, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, recordsJSON(`{"Id":"00P1AAAAAAAAAAA","Name":"a"}`))
	})
	c, w, dir := dataEnv(t, f)
	f.handle("GET /services/data/v65.0/sobjects/Attachment/{id}/Body", func(rw http.ResponseWriter, r *http.Request) {
		during = tempCSVs(t, dir)
		fmt.Fprint(rw, "x")
	})
	if _, _, err := ExtractFileObject(context.Background(), c, w, attObj); err != nil {
		t.Fatal(err)
	}
	if len(during) != 1 {
		t.Fatalf("pass-1 CSV not in the bundle dir: %v", during)
	}
	if left := tempCSVs(t, dir); len(left) != 0 {
		t.Fatalf("temp left: %v", left)
	}
}

func TestBodyReadErrorCounted(t *testing.T) {
	f := newFake(t)
	f.handle(fileQuery, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, recordsJSON(`{"Id":"00P1AAAAAAAAAAA","Name":"a"}`, `{"Id":"00P2AAAAAAAAAAA","Name":"b"}`))
	})
	f.handle("GET /services/data/v65.0/sobjects/Attachment/{id}/Body", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") == "00P1AAAAAAAAAAA" {
			w.Header().Set("Content-Length", "100")
			w.Write([]byte("par"))
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		fmt.Fprint(w, "x")
	})
	c, w, dir := dataEnv(t, f)
	res, entries, err := ExtractFileObject(context.Background(), c, w, attObj)
	if err != nil || res.Files != 1 {
		t.Fatalf("%v %+v", err, res)
	}
	if len(entries) != 1 || entries[0].Reason != "download failed: read error" || entries[0].Count != 1 {
		t.Fatalf("%+v", entries)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	ents, err := readDir(dir + "/files")
	if err != nil || len(ents) != 1 || ents[0] != shaOf("x") {
		t.Fatalf("files %v %v", ents, err)
	}
}

func TestBadIDNoRequest(t *testing.T) {
	f := newFake(t)
	f.handle(fileQuery, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, recordsJSON(`{"Id":"../x","Name":"a"}`))
	})
	c, w, _ := dataEnv(t, f)
	res, entries, err := ExtractFileObject(context.Background(), c, w, attObj)
	if err != nil || res.Files != 0 || len(entries) != 1 || entries[0].Reason != "download failed: BAD_ID" {
		t.Fatalf("%v %+v %+v", err, res, entries)
	}
	for _, call := range f.calls() {
		if strings.Contains(call, "Body") {
			t.Fatalf("request %s", call)
		}
	}
}

func linksFake(t *testing.T) (*fake, *[]string) {
	f := newFake(t)
	f.handle("GET /services/data/v65.0/sobjects/ContentDocumentLink/describe", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"fields":[{"name":"Id","type":"id"}]}`)
	})
	var queries []string
	f.handle(fileQuery, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query().Get("q"))
		fmt.Fprint(w, recordsJSON())
	})
	return f, &queries
}

func TestLinksEmptyAndEscaped(t *testing.T) {
	f, queries := linksFake(t)
	c, w, _ := dataEnv(t, f)
	if _, err := ExtractLinks(context.Background(), c, w, nil); err != nil || len(*queries) != 0 {
		t.Fatalf("%v %v", err, *queries)
	}
	f2, q2 := linksFake(t)
	c2, w2, _ := dataEnv(t, f2)
	if _, err := ExtractLinks(context.Background(), c2, w2, []string{`a'b\c`}); err != nil {
		t.Fatal(err)
	}
	if len(*q2) != 1 || !strings.Contains((*q2)[0], `IN ('a\'b\\c')`) {
		t.Fatalf("%q", *q2)
	}
}

func TestLinksIDTooLong(t *testing.T) {
	f, queries := linksFake(t)
	c, w, _ := dataEnv(t, f)
	res, err := ExtractLinks(context.Background(), c, w, []string{strings.Repeat("a", maxSOQL)})
	if err != nil || res.Inaccessible == nil || res.Inaccessible.Reason != "query too long" || len(*queries) != 0 {
		t.Fatalf("%v %+v %v", err, res, *queries)
	}
}
