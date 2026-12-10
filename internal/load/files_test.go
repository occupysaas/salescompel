package load

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"salescompel/internal/bundle"
	"salescompel/internal/files"
	"salescompel/internal/records"
)

// zipInput writes name -> content into a zip and opens it, so entries under
// Attachments/ and ContentVersion/ count as an export's binaries.
func zipInput(t *testing.T, entries map[string]string) *bundle.Input {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for name, body := range entries {
		e, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	in, err := bundle.Open([]string{path}, bundle.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close() })
	return in
}

var (
	fAcct    = sfID("001000000000Fa1")
	fContact = sfID("003000000000Fc1")
)

func shaHex(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

// filesRun loads users and records for entries (plus an account and a
// contact) and returns the loader ready for the files phase.
func filesRun(t *testing.T, entries map[string]string, opts Options) (*testTenant, *Loader) {
	t.Helper()
	tt := newTestTenant(t)
	records.SetBlobStore(files.NewPostgres(tt.pool))
	t.Cleanup(func() { records.SetBlobStore(nil) })
	entries["Account.csv"] = "Id,Name\n" + fAcct + ",Acme\n"
	entries["Contact.csv"] = "Id,LastName,AccountId\n" + fContact + ",Smith," + fAcct + "\n"
	l := tt.loader(zipInput(t, entries), "h", opts)
	tt.loadThrough(l)
	return tt, l
}

func (tt *testTenant) filesStep(l *Loader, object string) StepCounts {
	tt.t.Helper()
	_, c, _, found, err := l.readStepAt(tt.ctx, "files", 1, object)
	if err != nil || !found {
		tt.t.Fatal("no files step", object, err)
	}
	return c
}

func TestAttachmentsLoad(t *testing.T) {
	a1 := sfID("00P000000000At1")
	tt, l := filesRun(t, map[string]string{
		"Attachment.csv":    "Id,ParentId,Name,ContentType\n" + a1 + "," + fAcct + ",a.txt,text/plain\n",
		"Attachments/" + a1: "attachment bytes",
	}, Options{})
	var progress strings.Builder
	l.opts.Progress = &progress
	if err := l.loadFiles(tt.ctx); err != nil {
		t.Fatal(err)
	}
	rows := tt.query("SELECT Id,ParentId,Name,BodyLength FROM Attachment")
	if len(rows) != 1 || rows[0]["Id"] != a1 || rows[0]["ParentId"] != fAcct || fmt.Sprint(rows[0]["BodyLength"]) != "16" {
		t.Fatalf("attachments %v", rows)
	}
	if got := tt.text("SELECT blob_sha256 FROM public.attachments WHERE tenant_id=$1"); got != shaHex("attachment bytes") {
		t.Fatalf("stored hash %s", got)
	}
	if progress.String() != "files Attachment pass 1: 1 rows committed\n" {
		t.Fatalf("progress %q", progress.String())
	}
	if !l.run.Done("files") {
		t.Fatal("phase not complete")
	}
}

func TestVersionsKeepDocumentID(t *testing.T) {
	doc := sfID("069000000000Dc1")
	v1, v2 := sfID("068000000000V01"), sfID("068000000000V02")
	// Version 2 is listed first: the phase orders versions itself.
	tt, l := filesRun(t, map[string]string{
		"ContentVersion.csv": "Id,ContentDocumentId,VersionNumber,Title,PathOnClient\n" +
			v2 + "," + doc + ",2,Doc,doc.txt\n" + v1 + "," + doc + ",1,Doc,doc.txt\n",
		"ContentVersion/" + v1: "one", "ContentVersion/" + v2: "two",
	}, Options{})
	if err := l.loadFiles(tt.ctx); err != nil {
		t.Fatal(err)
	}
	rows := tt.query("SELECT Id,ContentDocumentId,VersionNumber,IsLatest FROM ContentVersion ORDER BY VersionNumber")
	if len(rows) != 2 || rows[0]["Id"] != v1 || rows[1]["Id"] != v2 || rows[0]["ContentDocumentId"] != doc || rows[1]["ContentDocumentId"] != doc ||
		rows[0]["IsLatest"] != false || rows[1]["IsLatest"] != true {
		t.Fatalf("versions %v", rows)
	}
	if docs := tt.query("SELECT Id,LatestPublishedVersionId FROM ContentDocument"); len(docs) != 1 || docs[0]["Id"] != doc || docs[0]["LatestPublishedVersionId"] != v2 {
		t.Fatalf("documents %v", docs)
	}
	if target, object := tt.mapped(l, doc); target != doc || object != "ContentDocument" {
		t.Fatal("document not mapped", target, object)
	}
}

func TestLinksLoad(t *testing.T) {
	doc, v1 := sfID("069000000000Dc2"), sfID("068000000000V03")
	l1, l2, l3 := sfID("06A000000000Lk1"), sfID("06A000000000Lk2"), sfID("06A000000000Lk3")
	missing := sfID("003000000000Mi1")
	tt, l := filesRun(t, map[string]string{
		"ContentVersion.csv":   "Id,ContentDocumentId,VersionNumber,Title,PathOnClient\n" + v1 + "," + doc + ",1,Doc,doc.txt\n",
		"ContentVersion/" + v1: "one",
		"ContentDocumentLink.csv": "Id,ContentDocumentId,LinkedEntityId,ShareType,Visibility\n" +
			l1 + "," + doc + "," + fContact + ",V,AllUsers\n" +
			l2 + "," + doc + "," + missing + ",V,AllUsers\n" +
			l3 + "," + doc + "," + fContact + ",V,AllUsers\n",
	}, Options{})
	if err := l.loadFiles(tt.ctx); err != nil {
		t.Fatal(err)
	}
	rows := tt.query("SELECT Id,LinkedEntityId FROM ContentDocumentLink")
	if len(rows) != 1 || rows[0]["Id"] != l1 || rows[0]["LinkedEntityId"] != fContact {
		t.Fatalf("links %v", rows)
	}
	if outcome, code, fields := tt.outcome(l, "ContentDocumentLink", 2); outcome != "skipped" || code != "reference-unresolved" || fields != "LinkedEntityId" {
		t.Fatalf("row 2: %s %s %s", outcome, code, fields)
	}
	// The same document and entity again is an existing link.
	if c := tt.filesStep(l, "ContentDocumentLink"); c.Loaded != 1 || c.Already != 1 || c.Skipped["reference-unresolved"] != 1 {
		t.Fatalf("counts %+v", c)
	}
}

func TestEnhancedNoteLoads(t *testing.T) {
	doc, v1 := sfID("069000000000Dc3"), sfID("068000000000V04")
	tt, l := filesRun(t, map[string]string{
		"ContentVersion.csv":   "Id,ContentDocumentId,VersionNumber,Title,PathOnClient\n" + v1 + "," + doc + ",1,Call notes,Call notes.snote\n",
		"ContentVersion/" + v1: "<p>notes</p>",
	}, Options{})
	if err := l.loadFiles(tt.ctx); err != nil {
		t.Fatal(err)
	}
	if rows := tt.query("SELECT FileType,Title FROM ContentVersion"); len(rows) != 1 || rows[0]["FileType"] != "SNOTE" || rows[0]["Title"] != "Call notes" {
		t.Fatalf("note %v", rows)
	}
}

func TestFileMissingFails(t *testing.T) {
	a1, a2 := sfID("00P000000000Ms1"), sfID("00P000000000Ms2")
	tt, l := filesRun(t, map[string]string{
		"Attachment.csv":    "Id,ParentId,Name\n" + a1 + "," + fAcct + ",a.txt\n" + a2 + "," + fAcct + ",b.txt\n",
		"Attachments/" + a2: "present",
	}, Options{})
	if err := l.loadFiles(tt.ctx); err != nil {
		t.Fatal(err)
	}
	if outcome, code, _ := tt.outcome(l, "Attachment", 1); outcome != "failed" || code != "file-missing" {
		t.Fatalf("row 1: %s %s", outcome, code)
	}
	if rows := tt.query("SELECT Id FROM Attachment"); len(rows) != 1 || rows[0]["Id"] != a2 {
		t.Fatalf("attachments %v", rows)
	}
}

func TestLinkVersionNeedsNoBinary(t *testing.T) {
	doc, v1 := sfID("069000000000Dc4"), sfID("068000000000V05")
	tt, l := filesRun(t, map[string]string{
		"ContentVersion.csv": "Id,ContentDocumentId,VersionNumber,Title,ContentUrl\n" + v1 + "," + doc + ",1,Site,https://example.invalid/x\n",
	}, Options{})
	if err := l.loadFiles(tt.ctx); err != nil {
		t.Fatal(err)
	}
	if rows := tt.query("SELECT FileType,ContentUrl FROM ContentVersion"); len(rows) != 1 || rows[0]["FileType"] != "LINK" {
		t.Fatalf("link %v", rows)
	}
}

func TestFileCorruptFails(t *testing.T) {
	a1 := sfID("00P000000000Cr1")
	bad := strings.Repeat("0", 64)
	tt := newTestTenant(t)
	records.SetBlobStore(files.NewPostgres(tt.pool))
	t.Cleanup(func() { records.SetBlobStore(nil) })
	in := zipInput(t, map[string]string{
		"manifest.json":       `{"format":"salescompel-bundle","version":1}`,
		"data/Account.csv":    "Id,Name\n" + fAcct + ",Acme\n",
		"data/Attachment.csv": "Id,ParentId,Name,SalesCompelFileSha256\n" + a1 + "," + fAcct + ",a.txt," + bad + "\n",
		"files/" + bad:        "not what the name says",
	})
	if in.Kind != bundle.KindBundle {
		t.Fatal("not a bundle", in.Kind)
	}
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	if err := l.loadFiles(tt.ctx); err != nil {
		t.Fatal(err)
	}
	if outcome, code, _ := tt.outcome(l, "Attachment", 1); outcome != "failed" || code != "file-corrupt" {
		t.Fatalf("row 1: %s %s", outcome, code)
	}
	if n := tt.count("SELECT count(*) FROM sc_files.blobs WHERE tenant_id=$1"); n != 0 {
		t.Fatalf("%d blobs left", n)
	}
}

func TestBundleBinaryVerified(t *testing.T) {
	a1 := sfID("00P000000000Bv1")
	sha := shaHex("bundle bytes")
	tt := newTestTenant(t)
	records.SetBlobStore(files.NewPostgres(tt.pool))
	t.Cleanup(func() { records.SetBlobStore(nil) })
	in := zipInput(t, map[string]string{
		"manifest.json":       `{"format":"salescompel-bundle","version":1}`,
		"data/Account.csv":    "Id,Name\n" + fAcct + ",Acme\n",
		"data/Attachment.csv": "Id,ParentId,Name,SalesCompelFileSha256\n" + a1 + "," + fAcct + ",a.txt," + sha + "\n",
		"files/" + sha:        "bundle bytes",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	if err := l.loadFiles(tt.ctx); err != nil {
		t.Fatal(err)
	}
	if got := tt.text("SELECT blob_sha256 FROM public.attachments WHERE tenant_id=$1"); got != sha {
		t.Fatalf("stored hash %s", got)
	}
}

func TestFilesResume(t *testing.T) {
	var csv strings.Builder
	csv.WriteString("Id,ParentId,Name\n")
	entries := map[string]string{}
	for i := 1; i <= 45; i++ {
		id := sfID(fmt.Sprintf("00PAA%010d", i))
		fmt.Fprintf(&csv, "%s,%s,f%d.txt\n", id, fAcct, i)
		entries["Attachments/"+id] = fmt.Sprintf("body %d", i)
	}
	entries["Attachment.csv"] = csv.String()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := &cancelAfter{n: 1, cancel: cancel}
	tt, l := filesRun(t, entries, Options{})
	l.opts.Progress = stop
	if err := l.loadFiles(ctx); err == nil {
		t.Fatal("canceled load returned nil")
	}
	if n := len(tt.query("SELECT Id FROM Attachment")); n != 20 {
		t.Fatalf("%d attachments after stop, want 20 (the files chunk)", n)
	}
	var progress strings.Builder
	l.opts.Progress = &progress
	if err := l.loadFiles(tt.ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(progress.String(), "files Attachment pass 1: 40 rows committed\n") {
		t.Fatalf("resume progress %q", progress.String())
	}
	if n := len(tt.query("SELECT Id FROM Attachment")); n != 45 {
		t.Fatalf("%d attachments, want 45", n)
	}
	if n := tt.count("SELECT count(*) FROM sc_files.blobs WHERE tenant_id=$1"); n != 45 {
		t.Fatalf("%d blobs, want 45", n)
	}
	// A finished phase isn't run again.
	if err := l.loadFiles(tt.ctx); err != nil {
		t.Fatal(err)
	}
}

func TestFilesDedupe(t *testing.T) {
	a1, a2 := sfID("00P000000000Dd1"), sfID("00P000000000Dd2")
	tt, l := filesRun(t, map[string]string{
		"Attachment.csv":    "Id,ParentId,Name\n" + a1 + "," + fAcct + ",a.txt\n" + a2 + "," + fContact + ",b.txt\n",
		"Attachments/" + a1: "same bytes", "Attachments/" + a2: "same bytes",
	}, Options{})
	if err := l.loadFiles(tt.ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(tt.query("SELECT Id FROM Attachment")); n != 2 {
		t.Fatalf("%d attachments", n)
	}
	if n := tt.count("SELECT count(*) FROM sc_files.blobs WHERE tenant_id=$1"); n != 1 {
		t.Fatalf("%d blobs, want 1", n)
	}
}

func TestAttachmentParentUnresolved(t *testing.T) {
	a1 := sfID("00P000000000Pu1")
	tt, l := filesRun(t, map[string]string{
		"Attachment.csv":    "Id,ParentId,Name\n" + a1 + "," + sfID("001000000000Gone") + ",a.txt\n",
		"Attachments/" + a1: "x",
	}, Options{})
	if err := l.loadFiles(tt.ctx); err != nil {
		t.Fatal(err)
	}
	if outcome, code, fields := tt.outcome(l, "Attachment", 1); outcome != "skipped" || code != "reference-unresolved" || fields != "ParentId" {
		t.Fatalf("row 1: %s %s %s", outcome, code, fields)
	}
}

// Versions out of order and interleaved across documents, a window of 3
// and chunks of 1: the window boundary falls inside a document, the run
// stops after the first chunk and resumes in sorted order.
func TestVersionsUnsortedResume(t *testing.T) {
	old := versionWindow
	versionWindow = 3
	t.Cleanup(func() { versionWindow = old })
	d1, d2 := sfID("069000000000Dd1"), sfID("069000000000Dd2")
	ids := []string{sfID("068000000000U01"), sfID("068000000000U02"), sfID("068000000000U03"), sfID("068000000000U04")}
	// rows: D2 v2, D1 v1, D2 v1, D1 v2
	csv := "Id,ContentDocumentId,VersionNumber,Title,PathOnClient\n" +
		ids[0] + "," + d2 + ",2,Two,two.txt\n" + ids[1] + "," + d1 + ",1,One,one.txt\n" +
		ids[2] + "," + d2 + ",1,Two,two.txt\n" + ids[3] + "," + d1 + ",2,One,one.txt\n"
	entries := map[string]string{"ContentVersion.csv": csv}
	for i, id := range ids {
		entries["ContentVersion/"+id] = fmt.Sprint("body", i)
	}
	tt, l := filesRun(t, entries, Options{Chunk: 1})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l.opts.Progress = &cancelAfter{n: 1, cancel: cancel}
	if err := l.loadFiles(ctx); err == nil {
		t.Fatal("canceled load returned nil")
	}
	if n := len(tt.query("SELECT Id FROM ContentVersion")); n != 1 {
		t.Fatalf("%d versions after stop, want 1", n)
	}
	var progress strings.Builder
	l.opts.Progress = &progress
	if err := l.loadFiles(tt.ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(progress.String(), "files ContentVersion pass 1: 2 rows committed\n") {
		t.Fatalf("resume progress %q", progress.String())
	}
	rows := tt.query("SELECT Id,ContentDocumentId,VersionNumber,IsLatest FROM ContentVersion ORDER BY ContentDocumentId,VersionNumber")
	want := []struct {
		id, doc string
		latest  bool
	}{{ids[1], d1, false}, {ids[3], d1, true}, {ids[2], d2, false}, {ids[0], d2, true}}
	if len(rows) != 4 {
		t.Fatalf("versions %v", rows)
	}
	for i, w := range want {
		if rows[i]["Id"] != w.id || rows[i]["ContentDocumentId"] != w.doc || rows[i]["IsLatest"] != w.latest {
			t.Fatalf("row %d: %v, want %+v", i, rows[i], w)
		}
	}
	if n := len(tt.query("SELECT Id FROM ContentDocument")); n != 2 {
		t.Fatalf("%d documents", n)
	}
}
