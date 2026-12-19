package extract

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"salescompel/internal/bundle"
)

type orgFake struct {
	*fake
	soap      *soapFake
	describes atomic.Int32
	// failDescribeAt makes the nth describe call (1-based) answer 401.
	failDescribeAt int32
	// denyDescribe makes this object's describe answer 403.
	denyDescribe string
	// emptyObject makes this object's query return no rows.
	emptyObject string
	// denyOrgID makes the Organization Id query answer 403.
	denyOrgID bool
}

var fromRE = regexp.MustCompile(`FROM (\w+)`)

const runToken = "run-secret-token"

func newOrg(t *testing.T) *orgFake {
	t.Helper()
	old := retryDelay
	retryDelay = 0
	t.Cleanup(func() { retryDelay = old })
	o := &orgFake{fake: newFake(t)}
	o.soap = newSOAPFake(t, o.fake)
	o.soap.statuses = []string{statusXML(true, "Succeeded", buildZip(t, map[string]string{"unpackaged/classes/A.cls": "class A {}"}),
		`<fileProperties><fileName>unpackaged/classes/A.cls</fileName><fullName>A</fullName><type>ApexClass</type></fileProperties>`)}
	o.soap.namespace = "acme"
	o.expectToken(runToken)
	o.handle("GET /services/data/v65.0/sobjects", func(w http.ResponseWriter, r *http.Request) {
		var parts []string
		for _, n := range []string{"Account", "Contact", "Attachment", "ContentVersion", "ContentDocumentLink", "AccountShare"} {
			parts = append(parts, `{"name":"`+n+`","queryable":true}`)
		}
		fmt.Fprint(w, `{"sobjects":[`+strings.Join(parts, ",")+`]}`)
	})
	fields := map[string]string{
		"Account":             `{"name":"Id","type":"id"},{"name":"Name","type":"string"}`,
		"Contact":             `{"name":"Id","type":"id"},{"name":"Name","type":"string"}`,
		"Attachment":          `{"name":"Id","type":"id"},{"name":"Name","type":"string"},{"name":"Body","type":"base64"}`,
		"ContentVersion":      `{"name":"Id","type":"id"},{"name":"ContentUrl","type":"url"},{"name":"ContentDocumentId","type":"reference"},{"name":"VersionData","type":"base64"}`,
		"ContentDocumentLink": `{"name":"Id","type":"id"},{"name":"ContentDocumentId","type":"reference"}`,
	}
	o.handle("GET /services/data/v65.0/sobjects/{name}/describe", func(w http.ResponseWriter, r *http.Request) {
		if o.failDescribeAt > 0 && o.describes.Add(1) == o.failDescribeAt {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `[{"message":"m","errorCode":"INVALID_SESSION_ID"}]`)
			return
		}
		if r.PathValue("name") == o.denyDescribe {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `[{"message":"m","errorCode":"INSUFFICIENT_ACCESS"}]`)
			return
		}
		fmt.Fprint(w, `{"fields":[`+fields[r.PathValue("name")]+`]}`)
	})
	rows := map[string][]string{
		"Account":             {`{"Id":"001AAAAAAAAAAAA","Name":"Secret Acme"}`, `{"Id":"001BBBBBBBBBBBB","Name":"Secret Beta"}`},
		"Contact":             {`{"Id":"003AAAAAAAAAAAA","Name":"Secret Carol"}`},
		"Attachment":          {`{"Id":"00P1AAAAAAAAAAA","Name":"a"}`},
		"ContentVersion":      {`{"Id":"068AAAAAAAAAAAA","ContentUrl":null,"ContentDocumentId":"069AAAAAAAAAAAA"}`},
		"ContentDocumentLink": {`{"Id":"06AAAAAAAAAAAAA","ContentDocumentId":"069AAAAAAAAAAAA"}`},
	}
	o.handle("GET /services/data/v65.0/query", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		m := fromRE.FindStringSubmatch(q)
		if m == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if m[1] == "Organization" {
			if q == "SELECT Id FROM Organization" && o.denyOrgID {
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `[{"message":"m","errorCode":"INSUFFICIENT_ACCESS"}]`)
				return
			}
			if q == "SELECT Id FROM Organization" {
				fmt.Fprint(w, recordsJSON(`{"Id":"00D000000000001AAA"}`))
				return
			}
			fmt.Fprint(w, recordsJSON(`{"OrganizationType":"Developer Edition"}`))
			return
		}
		if m[1] == o.emptyObject {
			fmt.Fprint(w, recordsJSON())
			return
		}
		fmt.Fprint(w, recordsJSON(rows[m[1]]...))
	})
	body := func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "file-body-secret") }
	o.handle("GET /services/data/v65.0/sobjects/Attachment/{id}/Body", body)
	o.handle("GET /services/data/v65.0/sobjects/ContentVersion/{id}/VersionData", body)
	return o
}

func (o *orgFake) client(t *testing.T) *Client {
	t.Helper()
	c, err := NewClient(o.URL, runToken, "65.0", nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func runOpts(dir string) Options {
	return Options{Out: filepath.Join(dir, "bundle"), RetrievePoll: 0, RetrieveDeadline: generous, Now: time.Unix(0, 0)}
}

func TestRunWritesBundle(t *testing.T) {
	o := newOrg(t)
	opts := runOpts(t.TempDir())
	var progress bytes.Buffer
	opts.Progress = &progress
	sum, err := Run(context.Background(), o.client(t), opts)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Path != opts.Out || sum.Objects != 5 || sum.Rows != 6 || sum.Files != 2 || sum.Components != 1 || sum.Inaccessible != 0 {
		t.Fatalf("%+v", sum)
	}
	if _, err := os.Stat(opts.Out + ".partial"); !os.IsNotExist(err) {
		t.Fatalf("partial left: %v", err)
	}
	in, err := bundle.Open([]string{opts.Out}, bundle.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if len(in.Problems) != 0 {
		t.Fatalf("problems %v", in.Problems)
	}
	mb, _ := os.ReadFile(filepath.Join(opts.Out, "manifest.json"))
	for _, want := range []string{`"edition": "Developer Edition"`, `"orgId": "00D000000000001AAA"`, `"namespace": "acme"`, `"kind": "salesforce"`} {
		if !strings.Contains(string(mb), want) {
			t.Errorf("manifest lacks %s\n%s", want, mb)
		}
	}
	for _, want := range []string{"object Account: 2 rows\n", "files Attachment: 1 files\n", "object ContentDocumentLink: 1 rows\n", "metadata: 1 components\n"} {
		if !strings.Contains(progress.String(), want) {
			t.Errorf("progress lacks %q:\n%s", want, progress.String())
		}
	}
}

func TestRunTokenExpiresMidway(t *testing.T) {
	o := newOrg(t)
	o.failDescribeAt = 3
	opts := runOpts(t.TempDir())
	_, err := Run(context.Background(), o.client(t), opts)
	var kept *InterruptedError
	if !errors.Is(err, ErrUnauthorized) || !errors.As(err, &kept) || kept.Partial != opts.Out+".partial" {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(opts.Out); !os.IsNotExist(err) {
		t.Errorf("%s exists: %v", opts.Out, err)
	}
	// The two objects that finished are kept for --resume.
	if _, err := os.Stat(filepath.Join(kept.Partial, stateFile)); err != nil {
		t.Error(err)
	}
}

func TestRunFailsBeforeAnyObject(t *testing.T) {
	o := newOrg(t)
	o.failDescribeAt = 1
	opts := runOpts(t.TempDir())
	_, err := Run(context.Background(), o.client(t), opts)
	var kept *InterruptedError
	if !errors.Is(err, ErrUnauthorized) || errors.As(err, &kept) {
		t.Fatalf("err = %v", err)
	}
	for _, p := range []string{opts.Out, opts.Out + ".partial"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s exists: %v", p, err)
		}
	}
}

func marked(t *testing.T, opts Options) string {
	t.Helper()
	if err := os.MkdirAll(opts.Out, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(opts.Out, "marker")
	if err := os.WriteFile(marker, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	return marker
}

func TestRunKeepsOldOutOnFailure(t *testing.T) {
	o := newOrg(t)
	o.failDescribeAt = 2
	opts := runOpts(t.TempDir())
	opts.Force = true
	marker := marked(t, opts)
	if _, err := Run(context.Background(), o.client(t), opts); err == nil {
		t.Fatal("want error")
	}
	if b, err := os.ReadFile(marker); err != nil || string(b) != "old" {
		t.Fatalf("marker: %q %v", b, err)
	}
}

func TestRunForceReplaces(t *testing.T) {
	o := newOrg(t)
	opts := runOpts(t.TempDir())
	marker := marked(t, opts)
	if _, err := Run(context.Background(), o.client(t), opts); err == nil {
		t.Fatal("non-empty out without Force must fail")
	}
	opts.Force = true
	if _, err := Run(context.Background(), o.client(t), opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("marker survived: %v", err)
	}
	if _, err := os.Stat(filepath.Join(opts.Out, "manifest.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(opts.Out + ".old"); !os.IsNotExist(err) {
		t.Fatalf("old left: %v", err)
	}
}

func TestRunNoFlags(t *testing.T) {
	t.Run("NoData", func(t *testing.T) {
		o := newOrg(t)
		opts := runOpts(t.TempDir())
		opts.NoData = true
		if _, err := Run(context.Background(), o.client(t), opts); err != nil {
			t.Fatal(err)
		}
		ents, _ := os.ReadDir(filepath.Join(opts.Out, "data"))
		if len(ents) != 0 {
			t.Fatalf("data files: %v", ents)
		}
	})
	t.Run("NoMetadata", func(t *testing.T) {
		o := newOrg(t)
		opts := runOpts(t.TempDir())
		opts.NoMetadata = true
		sum, err := Run(context.Background(), o.client(t), opts)
		if err != nil || sum.Components != 0 {
			t.Fatalf("%v %+v", err, sum)
		}
		for _, c := range o.calls() {
			if strings.Contains(c, "/Soap/") {
				t.Fatalf("SOAP call %s", c)
			}
		}
	})
	t.Run("NoFiles", func(t *testing.T) {
		o := newOrg(t)
		opts := runOpts(t.TempDir())
		opts.NoFiles = true
		sum, err := Run(context.Background(), o.client(t), opts)
		if err != nil || sum.Objects != 2 || sum.Files != 0 || sum.Inaccessible != 0 {
			t.Fatalf("%v %+v", err, sum)
		}
		for _, n := range []string{"Attachment", "ContentVersion", "ContentDocumentLink"} {
			if _, err := os.Stat(filepath.Join(opts.Out, "data", n+".csv")); !os.IsNotExist(err) {
				t.Errorf("%s extracted: %v", n, err)
			}
		}
	})
}

func TestProgressHasNoValues(t *testing.T) {
	o := newOrg(t)
	opts := runOpts(t.TempDir())
	var progress bytes.Buffer
	opts.Progress = &progress
	if _, err := Run(context.Background(), o.client(t), opts); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Secret", "file-body-secret", runToken, "001AAAAAAAAAAAA"} {
		if strings.Contains(progress.String(), s) {
			t.Errorf("progress contains %q", s)
		}
	}
}

func TestRunRejectsBadOut(t *testing.T) {
	o := newOrg(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "afile")
	os.WriteFile(file, []byte("keep"), 0o600)
	for _, force := range []bool{false, true} {
		opts := runOpts(dir)
		opts.Out, opts.Force = file, force
		if _, err := Run(context.Background(), o.client(t), opts); err == nil {
			t.Fatalf("force=%v: want error", force)
		}
		if b, err := os.ReadFile(file); err != nil || string(b) != "keep" {
			t.Fatalf("file touched: %q %v", b, err)
		}
	}
	for _, bad := range []string{".", "", "/", ".."} {
		opts := runOpts(dir)
		opts.Out = bad
		if _, err := Run(context.Background(), o.client(t), opts); err == nil {
			t.Errorf("out %q accepted", bad)
		}
	}
	if len(o.calls()) != 0 {
		t.Fatalf("network calls: %v", o.calls())
	}
}

func TestRunCleansOutPath(t *testing.T) {
	o := newOrg(t)
	dir := t.TempDir()
	opts := runOpts(dir)
	opts.Out = filepath.Join(dir, "b") + string(filepath.Separator)
	sum, err := Run(context.Background(), o.client(t), opts)
	if err != nil || sum.Path != filepath.Join(dir, "b") {
		t.Fatalf("%v %+v", err, sum)
	}
	if _, err := os.Stat(filepath.Join(dir, "b", "manifest.json")); err != nil {
		t.Fatal(err)
	}
}

func TestRunRefusesStaleOld(t *testing.T) {
	o := newOrg(t)
	opts := runOpts(t.TempDir())
	opts.Force = true
	marked(t, opts)
	os.MkdirAll(opts.Out+".old", 0o700)
	_, err := Run(context.Background(), o.client(t), opts)
	if err == nil || !strings.Contains(err.Error(), opts.Out+".old") {
		t.Fatalf("err = %v", err)
	}
	if len(o.calls()) != 0 {
		t.Fatalf("network calls: %v", o.calls())
	}
}

func TestRunWithoutOrgID(t *testing.T) {
	o := newOrg(t)
	o.denyOrgID = true
	opts := runOpts(t.TempDir())
	if _, err := Run(context.Background(), o.client(t), opts); err != nil {
		t.Fatal(err)
	}
	mb, _ := os.ReadFile(filepath.Join(opts.Out, "manifest.json"))
	if strings.Contains(string(mb), "orgId") || !strings.Contains(string(mb), `"edition": "Developer Edition"`) {
		t.Fatalf("manifest:\n%s", mb)
	}
}

func TestExtractSourceKind(t *testing.T) {
	for _, tc := range []struct{ kind, want string }{{"", "salesforce"}, {"salescompel", "salescompel"}} {
		opts := runOpts(t.TempDir())
		opts.NoData, opts.NoMetadata, opts.SourceKind = true, true, tc.kind
		if _, err := Run(context.Background(), newOrg(t).client(t), opts); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(opts.Out, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), `"kind": "`+tc.want+`"`) {
			t.Errorf("missing source kind %s", tc.want)
		}
	}
}
