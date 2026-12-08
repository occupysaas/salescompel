package extract

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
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
		fmt.Fprint(w, recordsJSON(`{"Id":"00P1","Name":"a"}`, `{"Id":"00P2","Name":"b"}`))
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
	if err != nil || res.Rows != 2 || len(entries) != 0 {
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
	ents, _ := readDir(dir + "/files")
	if len(ents) != 1 || ents[0] != want {
		t.Fatalf("files %v", ents)
	}
}

func TestDownloadFailureCounted(t *testing.T) {
	f := attFake(t, map[string]int{"00P1": 404})
	c, w, dir := dataEnv(t, f)
	res, entries, err := ExtractFileObject(context.Background(), c, w, attObj)
	if err != nil || res.Rows != 2 {
		t.Fatalf("%v %+v", err, res)
	}
	if len(entries) != 1 || entries[0].Area != "files" || entries[0].Count != 1 || entries[0].Object != "Attachment" ||
		entries[0].Reason != "download failed: 404" {
		t.Fatalf("%+v", entries)
	}
	w.Close()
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
		fmt.Fprint(w, recordsJSON(`{"Id":"068A","ContentUrl":"https://example.com/x","ContentDocumentId":"069A"}`,
			`{"Id":"068B","ContentUrl":null,"ContentDocumentId":"069B"}`))
	})
	f.handle("GET /services/data/v65.0/sobjects/ContentVersion/{id}/VersionData", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "x")
	})
	c, w, dir := dataEnv(t, f)
	if _, _, err := ExtractFileObject(context.Background(), c, w, cv); err != nil {
		t.Fatal(err)
	}
	for _, call := range f.calls() {
		if strings.Contains(call, "068A") {
			t.Fatalf("download for link row: %s", call)
		}
	}
	w.Close()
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
	w.Close()
	recs := readCSVFile(t, dir+"/data/ContentDocumentLink.csv")
	if len(recs) != 451 || recs[0][0] != "Id" {
		t.Fatalf("%d rows", len(recs))
	}
}

func TestFilesBundleValid(t *testing.T) {
	f := attFake(t, nil)
	c, w, dir := dataEnv(t, f)
	if _, _, err := ExtractFileObject(context.Background(), c, w, attObj); err != nil {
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
