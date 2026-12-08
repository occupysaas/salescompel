package platform

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"salescompel/internal/bundle"
)

type dryFixture struct {
	Inputs   []string
	Metadata string
	Args     struct {
		Namespace string `json:"namespace"`
		ZipInputs bool   `json:"zipInputs"`
	}
	Expected struct {
		Verdict string   `json:"verdict"`
		Codes   []string `json:"codes"`
		Exit    int      `json:"exit"`
	}
}

func zipFolder(t *testing.T, root, dest string) {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		f, err := w.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(dest, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func loadDryFixture(t *testing.T, name string) dryFixture {
	t.Helper()
	dir := filepath.Join("..", "..", "compat", "fixtures", "plan-44", name)
	var f dryFixture
	for file, into := range map[string]any{"args.json": &f.Args, "expected.json": &f.Expected} {
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err == nil {
			err = json.Unmarshal(data, into)
		}
		if err != nil && !(file == "expected.json" && os.IsNotExist(err)) {
			t.Fatal(err)
		}
	}
	tmp := t.TempDir()
	if f.Args.ZipInputs {
		zipFolder(t, filepath.Join(dir, "inputs"), filepath.Join(tmp, "inputs.zip"))
		f.Inputs = []string{filepath.Join(tmp, "inputs.zip")}
	} else {
		f.Inputs = []string{filepath.Join(dir, "inputs")}
	}
	if _, err := os.Stat(filepath.Join(dir, "metadata")); err == nil {
		f.Metadata = filepath.Join(tmp, "metadata.zip")
		zipFolder(t, filepath.Join(dir, "metadata"), f.Metadata)
	}
	return f
}

func dryTenant(t *testing.T, s *Store) Principal {
	t.Helper()
	ctx := context.Background()
	p := Principal{Tenant: fmt.Sprintf("dry%d", time.Now().UnixNano()), User: "admin", Role: "admin"}
	if err := s.Provision(ctx, "token-"+p.Tenant, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.pool.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", p.Tenant) })
	return p
}

func dryCodes(items []string) []string { slices.Sort(items); return slices.Compact(items) }

func TestDryRunReadOnly(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	p := dryTenant(t, s)
	for _, n := range []string{"One", "Two", "Three"} {
		if _, err := s.Create(ctx, p, "Account", map[string]any{"Name": n}); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", p.Tenant); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "INSERT INTO sc_setup.metadata_remainders(tenant_id,type,full_name,xml) VALUES($1,'Queue','Q','<Queue/>')", p.Tenant); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "INSERT INTO sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by) VALUES($1,'Queue','Q','queues/Q.queue','<Queue/>','00','admin')", p.Tenant); err != nil {
		t.Fatal(err)
	}
	var accountTable string
	if err = tx.QueryRow(ctx, "SELECT physical_schema||'.'||physical_table FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Account'", p.Tenant).Scan(&accountTable); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	sums := func() map[string]string {
		out := map[string]string{}
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", p.Tenant); err != nil {
			t.Fatal(err)
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT c.table_schema||'.'||c.table_name FROM information_schema.columns c
 JOIN information_schema.tables t ON t.table_schema=c.table_schema AND t.table_name=c.table_name
 WHERE c.column_name='tenant_id' AND t.table_type='BASE TABLE' AND c.table_schema NOT IN ('pg_catalog','information_schema') ORDER BY 1`)
		if err != nil {
			t.Fatal(err)
		}
		var tables []string
		for rows.Next() {
			var n string
			if err = rows.Scan(&n); err != nil {
				t.Fatal(err)
			}
			tables = append(tables, n)
		}
		rows.Close()
		for _, n := range tables {
			var sum *string
			if err = tx.QueryRow(ctx, fmt.Sprintf("SELECT md5(string_agg(t::text, '' ORDER BY t::text)) FROM %s t WHERE t.tenant_id=$1", n), p.Tenant).Scan(&sum); err != nil {
				t.Fatal(n, err)
			}
			out[n] = "<empty>"
			if sum != nil {
				out[n] = *sum
			}
		}
		return out
	}
	before := sums()
	for _, want := range []string{"sc_catalog.objects", "sc_setup.metadata_remainders", "sc_setup.metadata_components", accountTable} {
		if _, ok := before[want]; !ok {
			t.Fatalf("%s not checksummed; covered %d tables", want, len(before))
		}
	}
	for _, name := range []string{"clean-export", "apex"} {
		f := loadDryFixture(t, name)
		r, err := s.DryRun(ctx, DryRunOptions{Tenant: p.Tenant, Inputs: f.Inputs, Metadata: f.Metadata, Namespace: f.Args.Namespace, Now: time.Unix(0, 0)})
		if err != nil {
			t.Fatal(name, err)
		}
		var codes []string
		for _, it := range r.Items {
			if it.Code != "" {
				codes = append(codes, it.Code)
			}
		}
		t.Logf("%s: verdict=%s exit=%d codes=%v", name, r.Verdict, r.ExitCode(), dryCodes(codes))
		if f.Expected.Verdict == "" || (r.Verdict != f.Expected.Verdict || r.ExitCode() != f.Expected.Exit || !slices.Equal(dryCodes(codes), f.Expected.Codes)) {
			t.Fatalf("%s: got %s/%d/%v, want %+v", name, r.Verdict, r.ExitCode(), dryCodes(codes), f.Expected)
		}
	}
	after := sums()
	for n, v := range before {
		if after[n] != v {
			t.Errorf("table %s changed", n)
		}
	}
}

func TestDryRunUnknownTenant(t *testing.T) {
	s := testStore(t)
	f := loadDryFixture(t, "clean-export")
	_, err := s.DryRun(context.Background(), DryRunOptions{Tenant: "no-such-tenant", Inputs: f.Inputs})
	if err == nil || err.Error() != "unknown tenant" {
		t.Fatalf("got %v", err)
	}
}

func TestDryRunMetadataWithBundle(t *testing.T) {
	s := testStore(t)
	p := dryTenant(t, s)
	dir := t.TempDir()
	zp := filepath.Join(dir, "bundle.zip")
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	manifest := `{"format":"salescompel-bundle","version":1,"createdAt":"2026-01-01T00:00:00Z","source":{"kind":"x"},"files":[],"inaccessible":[]}`
	for name, body := range map[string]string{"manifest.json": manifest, "data/Account.csv": "Id,Name\n001000000000001AAA,A\n"} {
		f, err := w.Create(name)
		if err == nil {
			_, err = f.Write([]byte(body))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(zp, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	meta := filepath.Join(dir, "m.zip")
	zipFolder(t, filepath.Join("..", "..", "compat", "fixtures", "plan-44", "apex", "metadata"), meta)
	_, err := s.DryRun(context.Background(), DryRunOptions{Tenant: p.Tenant, Inputs: []string{zp}, Metadata: meta, Limits: bundle.DefaultLimits})
	if err == nil || err.Error() != "a bundle carries its own metadata; drop --metadata" {
		t.Fatalf("got %v", err)
	}
}

func TestDryRunCustomFieldFromMetadata(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	p := dryTenant(t, s)
	dir := t.TempDir()
	csv := filepath.Join(dir, "in")
	must(t, os.MkdirAll(csv, 0o755))
	must(t, os.WriteFile(filepath.Join(csv, "Account.csv"), []byte("Id,Name,Founded__c\n001000000000001AAA,Acme,1999-01-01\n"), 0o600))
	md := filepath.Join(dir, "md")
	must(t, os.MkdirAll(filepath.Join(md, "objects"), 0o755))
	must(t, os.WriteFile(filepath.Join(md, "package.xml"), []byte(`<?xml version="1.0" encoding="UTF-8"?><Package xmlns="http://soap.sforce.com/2006/04/metadata"><types><members>Account</members><name>CustomObject</name></types><version>65.0</version></Package>`), 0o600))
	os.WriteFile(filepath.Join(md, "objects", "Account.object"), []byte(`<?xml version="1.0" encoding="UTF-8"?><CustomObject xmlns="http://soap.sforce.com/2006/04/metadata"><fields><fullName>Founded__c</fullName><label>Founded</label><type>Date</type></fields></CustomObject>`), 0o600)
	mz := filepath.Join(dir, "md.zip")
	zipFolder(t, md, mz)
	run := func(metadata string) []string {
		r, err := s.DryRun(ctx, DryRunOptions{Tenant: p.Tenant, Inputs: []string{csv}, Metadata: metadata})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, it := range r.Items {
			if strings.Contains(it.Name, "Founded__c") || strings.Contains(it.Message, "Founded__c") {
				got = append(got, string(it.Classification)+"/"+string(it.Severity)+"/"+it.Code)
			}
		}
		return got
	}
	without := run("")
	with := run(mz)
	t.Logf("without=%v with=%v", without, with)
	if len(without) == 0 {
		t.Fatal("expected the column to be reported absent without metadata")
	}
	if len(with) == 0 {
		t.Fatal("no Founded__c item in the run with metadata")
	}
	for _, g := range with {
		if !strings.HasPrefix(g, "supported/") {
			t.Fatalf("with metadata: %v", with)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
