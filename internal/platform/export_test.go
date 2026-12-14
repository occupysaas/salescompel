package platform

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"salescompel/internal/bundle"
	"salescompel/internal/extract"
	"strings"
	"testing"
	"time"
)

func TestInProcessTransportStreams(t *testing.T) {
	chunk := bytes.Repeat([]byte("abcd"), 8192)
	resume := make(chan struct{})
	defer close(resume)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Test", "stream")
		w.WriteHeader(http.StatusPartialContent)
		select {
		case <-resume:
		case <-r.Context().Done():
			return
		}
		for range 256 {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	})
	req, err := http.NewRequestWithContext(ctx, "GET", "http://undialable.invalid/", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := InProcessTransport(h).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 206 || res.Header.Get("X-Test") != "stream" {
		t.Fatal("incorrect response headers")
	}
	resume <- struct{}{}
	hash, want := sha256.New(), sha256.New()
	n, err := io.Copy(hash, res.Body)
	for range 256 {
		want.Write(chunk)
	}
	if err != nil || n != 8<<20 || !bytes.Equal(hash.Sum(nil), want.Sum(nil)) {
		t.Fatalf("stream length %d, err %v", n, err)
	}
}

func TestInProcessHandlerPanicProgress(t *testing.T) {
	var progress bytes.Buffer
	transport := handlerTransport{
		handler:  http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("private panic detail") }),
		progress: &progress,
	}
	req, err := http.NewRequestWithContext(t.Context(), "GET", "http://undialable.invalid/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := transport.RoundTrip(req); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("unexpected handler error: %v", err)
	}
	if progress.String() != "in-process HTTP handler panicked\n" {
		t.Fatal("expected value-free panic diagnostic")
	}
}

func TestExportMetadataPanicRevokesToken(t *testing.T) {
	f := newLoadFixture(t, nil)
	o := exportOpts(f)
	o.Extract.NoMetadata = false
	// A missing pool panics on the metadata loop's first query.
	o.MetadataOperator = &Store{}
	_, err := f.s.Export(f.ctx, o)
	if err == nil || err.Error() != "export metadata worker panicked" || exportTokenCount(f) != 0 {
		t.Fatal("worker panic should fail export and revoke its token")
	}
}

func exportOpts(f *loadFixture) ExportOptions {
	return ExportOptions{Tenant: f.p.Tenant, Extract: extract.Options{Out: filepath.Join(f.t.TempDir(), "bundle"), NoMetadata: true, Objects: []string{"Account"}}}
}

func exportTokenCount(f *loadFixture) int {
	return f.count("SELECT count(*) FROM oauth_access_tokens t JOIN users u ON t.user_id=u.id WHERE u.tenant_id=$1 AND t.client_id=$2", PlatformCLIClientID)
}

func TestExportRefusesUser(t *testing.T) {
	f := newLoadFixture(t, nil)
	o := exportOpts(f)
	o.As = f.addUser("limited", "Standard User", true)
	_, err := f.s.Export(t.Context(), o)
	if !errors.Is(err, ErrExportUser) || exportTokenCount(f) != 0 {
		t.Fatalf("refusal: %v", err)
	}
	if _, err = os.Stat(o.Extract.Out); !os.IsNotExist(err) {
		t.Fatalf("output: %v", err)
	}
}

type cancelExport func()

func (c cancelExport) Write(b []byte) (int, error) { c(); return len(b), nil }

func TestExportRevokesToken(t *testing.T) {
	f := newLoadFixture(t, nil)
	for _, interrupt := range []bool{false, true} {
		o := exportOpts(f)
		ctx, cancel := context.WithCancel(t.Context())
		if interrupt {
			o.Extract.Progress = cancelExport(func() {
				if exportTokenCount(f) != 1 {
					t.Error("expected live token during extraction")
				}
				cancel()
			})
		}
		_, err := f.s.Export(ctx, o)
		cancel()
		if (err != nil) != interrupt || exportTokenCount(f) != 0 {
			t.Fatalf("interrupt %v: %v", interrupt, err)
		}
		if _, err = os.Stat(o.Extract.Out + ".partial"); !os.IsNotExist(err) {
			t.Fatalf("partial: %v", err)
		}
	}
}

func zipExportFixture(t *testing.T, root, name string) string {
	t.Helper()
	archive, err := os.Create(filepath.Join(t.TempDir(), name+".zip"))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(archive)
	if err = z.AddFS(os.DirFS(filepath.Join(root, name))); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = archive.Close(); err != nil {
		t.Fatal(err)
	}
	return archive.Name()
}

func TestExportBundle(t *testing.T) {
	f := newLoadFixture(t, nil)
	root := "../../compat/fixtures/plan-45"
	opts := f.opts()
	opts.Inputs = []string{zipExportFixture(t, root, "clean")}
	opts.Metadata = zipExportFixture(t, root, "metadata")
	opts.UsersFile = filepath.Join(root, "users.csv")
	opts.AcceptBlockers = true
	if r, err := f.s.Load(f.ctx, opts); err != nil || r.Run.State != "complete" {
		t.Fatalf("load: %v exit %d", err, r.Exit)
	}
	o := exportOpts(f)
	o.Extract.NoMetadata = false
	o.Extract.Objects = nil
	o.Extract.RetrievePoll = 100 * time.Millisecond
	other := dryTenant(t, f.s)
	f.exec("INSERT INTO sc_setup.metadata_jobs(id,tenant_id,kind,created_by,status) VALUES('existing',$1,'retrieve','fixture','InProgress')", other.Tenant)
	waiting := dryTenant(t, f.s)
	f.exec("INSERT INTO sc_setup.metadata_jobs(id,tenant_id,kind,created_by,status) VALUES('waiting',$1,'retrieve','fixture','Pending')", waiting.Tenant)
	t.Cleanup(func() {
		f.s.pool.Exec(context.Background(), "DELETE FROM sc_setup.metadata_jobs WHERE tenant_id IN ($1,$2)", other.Tenant, waiting.Tenant)
	})
	lock, err := f.s.pool.Acquire(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if _, err := lock.Exec(f.ctx, "SELECT pg_advisory_lock(35005,0)"); err != nil {
		t.Fatal(err)
	}
	defer lock.Exec(f.ctx, "SELECT pg_advisory_unlock(35005,0)")
	operator, err := OpenOperator(f.ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer operator.Close()
	s, err := OpenRuntime(f.ctx, StoreConfig{RecordsURL: os.Getenv("TEST_RECORDS_URL"), IdentityURL: os.Getenv("TEST_IDENTITY_URL")})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	o.MetadataOperator = operator
	var progress bytes.Buffer
	var token string
	o.Extract.Progress = &progress
	o.tokenIssued = func(access string) { token = access }
	sum, err := s.Export(f.ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	if token == "" || progress.Len() == 0 {
		t.Fatal("missing token or export progress")
	}
	if strings.Contains(progress.String(), token) || strings.Contains(fmt.Sprintf("%+v", sum), token) {
		t.Fatal("issued token in export diagnostics")
	}
	if err := filepath.WalkDir(sum.Path, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if strings.Contains(path, token) || bytes.Contains(data, []byte(token)) {
			t.Fatal("issued token in bundle")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := f.s.pool.QueryRow(f.ctx, "SELECT status FROM sc_setup.metadata_jobs WHERE tenant_id=$1 AND id='existing'", other.Tenant).Scan(&status); err != nil || status != "InProgress" {
		t.Fatalf("other tenant job: %s, %v", status, err)
	}
	if err := f.s.pool.QueryRow(f.ctx, "SELECT status FROM sc_setup.metadata_jobs WHERE tenant_id=$1 AND id='waiting'", waiting.Tenant).Scan(&status); err != nil || status != "Pending" {
		t.Fatalf("other tenant pending job: %s, %v", status, err)
	}
	if n := f.count("SELECT count(*) FROM sc_setup.metadata_jobs WHERE tenant_id=$1 AND status IN ('Pending','InProgress')"); n != 0 {
		t.Fatalf("export left %d of its own jobs unfinished", n)
	}
	if sum.Components == 0 {
		t.Fatal("missing metadata")
	}
	b, err := os.ReadFile(filepath.Join(sum.Path, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m bundle.Manifest
	if err = json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m.Source.Kind != "salescompel" || m.Source.OrgID != orgID(o.Tenant) {
		t.Fatal("missing source identity")
	}
	for _, miss := range m.Inaccessible {
		t.Logf("inaccessible %s %s %s %s", miss.Area, miss.Object, miss.Type, miss.Reason)
	}
	for _, e := range m.Files {
		if strings.HasPrefix(e.Path, "metadata/") {
			t.Log(e.Path)
		}
		if strings.HasPrefix(e.Path, "data/") {
			n := csvRowCount(t, filepath.Join(sum.Path, e.Path))
			object := strings.TrimSuffix(filepath.Base(e.Path), ".csv")
			rows, err := f.s.Query(f.ctx, f.p, "SELECT Id FROM "+object, 2000)
			if err != nil {
				t.Logf("%s tenant unknown exported %d", object, n)
			} else {
				t.Logf("%s tenant %d exported %d", object, len(rows.Records), n)
			}
		}
	}
	if csvRowCount(t, filepath.Join(root, "clean/Account.csv")) != csvRowCount(t, filepath.Join(sum.Path, "data/Account.csv")) {
		t.Fatal("account count differs")
	}
	rows, err := f.s.pool.Query(f.ctx, "SELECT sha256 FROM sc_files.blobs WHERE tenant_id=$1", o.Tenant)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var hash string
		if err = rows.Scan(&hash); err != nil {
			t.Fatal(err)
		}
		body, err := os.ReadFile(filepath.Join(sum.Path, "files", hash))
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(body)) != hash {
			t.Fatal("blob digest differs")
		}
		n++
	}
	if rows.Err() != nil || n == 0 {
		t.Fatalf("blobs: %d %v", n, rows.Err())
	}
}

func csvRowCount(t *testing.T, path string) int {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return len(rows) - 1
}

// D48-24: the operator's export neither needs nor uses the daily allowance.
func TestExportIgnoresDailyAllowance(t *testing.T) {
	f := newLoadFixture(t, nil)
	for _, sql := range []string{
		"UPDATE sc_catalog.settings SET daily_api_requests=1 WHERE tenant_id=$1",
		"DELETE FROM sc_setup.api_usage WHERE tenant_id=$1",
		"INSERT INTO sc_setup.api_usage(tenant_id,day,requests) SELECT $1,(now() AT TIME ZONE 'utc')::date+n,5 FROM generate_series(0,1) n",
	} {
		if _, e := f.s.pool.Exec(f.ctx, sql, f.p.Tenant); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := f.s.Export(f.ctx, exportOpts(f)); e != nil {
		t.Fatal(e)
	}
	if n := f.count("SELECT coalesce(sum(requests),0)::int FROM sc_setup.api_usage WHERE tenant_id=$1"); n != 10 {
		t.Fatalf("export changed the count: %d", n)
	}
}
