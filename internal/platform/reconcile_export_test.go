package platform

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/load"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/reconcile"
	"salescompel/internal/records"
	sq "salescompel/internal/soql"
)

func exportLoadedFixture(t *testing.T, clockOffset time.Duration) (*loadFixture, string) {
	t.Helper()
	f := newLoadFixture(t, nil)
	root := "../../compat/fixtures/plan-45"
	o := f.opts()
	o.Inputs = []string{zipExportFixture(t, root, "clean")}
	o.Metadata = zipExportFixture(t, root, "metadata")
	o.UsersFile = filepath.Join(root, "users.csv")
	o.AcceptBlockers = true
	if r, err := f.s.Load(f.ctx, o); err != nil || r.Run.State != "complete" {
		t.Fatalf("fixture load: exit %d, %v", r.Exit, err)
	}
	e := exportOpts(f)
	e.Extract.Now = time.Now().Add(clockOffset)
	e.Extract.Objects = nil
	e.Extract.NoMetadata = false
	e.MetadataOperator = f.s
	e.Extract.RetrievePoll = 100 * time.Millisecond
	sum, err := f.s.Export(f.ctx, e)
	if err != nil {
		t.Fatal(err)
	}
	return f, sum.Path
}

func checkExportReport(t *testing.T, f *loadFixture, path, mode string, exit int) reconcile.Report {
	t.Helper()
	r, err := f.s.Reconcile(f.ctx, reconcile.Options{Tenant: f.p.Tenant, Inputs: []string{path}, Out: filepath.Join(t.TempDir(), "report")})
	if err != nil {
		t.Fatal(err)
	}
	if r.Report.Mode != mode || r.Exit != exit {
		for _, o := range r.Report.Objects {
			if len(o.Codes) > 0 {
				t.Log(o.Object, o.Codes)
			}
		}
		t.Errorf("got mode %q exit %d, want %q exit %d", r.Report.Mode, r.Exit, mode, exit)
	}
	return r.Report
}

func TestExportCheckClean(t *testing.T) {
	f, path := exportLoadedFixture(t, 0)
	checkExportReport(t, f, path, "export", 0)
}

func TestExportCheckMissing(t *testing.T) {
	// The manifest records whole seconds. Put its snapshot strictly after the fixture writes.
	f, path := exportLoadedFixture(t, time.Second)
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(path)); err != nil {
		t.Fatal(err)
	}
	const account = "data/Account.csv"
	body, err := os.ReadFile(filepath.Join(dir, account))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(body)).ReadAll()
	if err != nil || len(rows) < 2 {
		t.Fatalf("account CSV rows %d: %v", len(rows), err)
	}
	var b bytes.Buffer
	if err := csv.NewWriter(&b).WriteAll(rows[:len(rows)-1]); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, account), b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	mp := filepath.Join(dir, "manifest.json")
	data, err := os.ReadFile(mp)
	if err != nil {
		t.Fatal(err)
	}
	var m bundle.Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	for i, v := range m.Files {
		if v.Path == account {
			m.Files[i].SHA256 = fmt.Sprintf("%x", sha256.Sum256(b.Bytes()))
			m.Files[i].Size = int64(b.Len())
		}
	}
	data, err = json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mp, data, 0600); err != nil {
		t.Fatal(err)
	}
	r := checkExportReport(t, f, dir, "export", 4)
	for _, o := range r.Objects {
		if o.Object == "Account" && o.Codes["record-not-exported"] == 1 {
			if r.Unexplained != 1 {
				t.Errorf("got %d unexplained differences, want only the removed Account", r.Unexplained)
			}
			return
		}
	}
	t.Fatal("expected one record-not-exported on Account")
}

func TestExportCheckNewRecord(t *testing.T) {
	f, path := exportLoadedFixture(t, 0)
	id, err := f.s.Create(f.ctx, f.p, "Account", map[string]any{"Name": "New account"})
	if err != nil {
		t.Fatal(err)
	}
	r := checkExportReport(t, f, path, "export", 0)
	for _, d := range r.Changed {
		if d.TargetID == id && d.Code == "changed-after-export" {
			return
		}
	}
	t.Fatal("missing changed-after-export for the new account")
}

func loadExport(t *testing.T, f *loadFixture, path, users string) {
	t.Helper()
	o := LoadOptions{Tenant: f.p.Tenant, Inputs: []string{path}, Out: t.TempDir(), AcceptBlockers: true, UsersFile: users}
	r, err := f.s.Load(f.ctx, o)
	if err != nil || r.Run.State != "complete" {
		t.Fatalf("load export: exit %d error %v", r.Exit, err)
	}
}

func TestLoadCheckWinsOverExport(t *testing.T) {
	f, path := exportLoadedFixture(t, 0)
	loadExport(t, f, path, "")
	checkExportReport(t, f, path, "load", 0)
}

// migratedSuffix is what a load appends to a username it had to rename.
var migratedSuffix = regexp.MustCompile(`(\.migrated\d*)+$`)

// tenantRecords reads every field of the objects as the tenant's admin, by
// record ID, as canonical text. Compound and base64 fields are left out.
type tenantRecords struct {
	fields map[string][]metadata.Field             // object -> readable fields
	rows   map[string]map[string]map[string]string // object -> id -> field -> canonical
	lookup map[string]string                       // user ID -> username without its ".migrated" suffix; pricebook ID -> name
	blobs  map[string]string                       // ContentVersion ID -> blob SHA-256, one per record
}

func readTenant(t *testing.T, f *loadFixture, objects []string) tenantRecords {
	t.Helper()
	id, name, err := load.DefaultActor(f.ctx, f.s.pool, f.p.Tenant, f.admin)
	if err != nil {
		t.Fatal(err)
	}
	tr := tenantRecords{fields: map[string][]metadata.Field{}, rows: map[string]map[string]map[string]string{},
		lookup: map[string]string{}, blobs: map[string]string{}}
	actor := policy.Principal{Tenant: f.p.Tenant, User: id, Username: name}
	err = loadBinder{f.s}.Within(f.ctx, actor, func(tx pgx.Tx, ops *records.Tx) error {
		cat, err := metadata.Load(f.ctx, tx, f.p.Tenant)
		if err != nil {
			return err
		}
		read := func(object string, fields []string, fn func(cols []sq.BoundColumn, row map[string]any) error) error {
			q := "SELECT " + strings.Join(fields, ",") + " FROM " + object
			return ops.QueryEach(f.ctx, q, false, 200, func(cols []sq.BoundColumn, rows []map[string]any) error {
				for _, r := range rows {
					if err := fn(cols, r); err != nil {
						return err
					}
				}
				return nil
			})
		}
		err = read("User", []string{"Id", "Username"}, func(_ []sq.BoundColumn, r map[string]any) error {
			tr.lookup[r["Id"].(string)] = migratedSuffix.ReplaceAllString(r["Username"].(string), "")
			return nil
		})
		if err != nil {
			return err
		}
		// The standard price book is seeded per tenant, so compare it by name.
		err = read("Pricebook2", []string{"Id", "Name"}, func(_ []sq.BoundColumn, r map[string]any) error {
			tr.lookup[r["Id"].(string)] = r["Name"].(string)
			return nil
		})
		if err != nil {
			return err
		}
		for _, object := range objects {
			o, err := cat.Object(object)
			if err != nil {
				return err
			}
			var names []string
			for _, fl := range o.Fields {
				if fl.Compound() || fl.Type == "base64" || fl.Type == "address" || fl.Type == "location" {
					continue
				}
				tr.fields[object] = append(tr.fields[object], fl)
				names = append(names, fl.Name)
			}
			tr.rows[object] = map[string]map[string]string{}
			err = read(object, names, func(cols []sq.BoundColumn, r map[string]any) error {
				vals := map[string]string{}
				for _, c := range cols {
					v, err := reconcile.Canonical(c.Field, r[c.Key])
					if err != nil {
						return fmt.Errorf("%s.%s: %w", object, c.Field.Name, err)
					}
					vals[c.Field.Name] = v
				}
				tr.rows[object][vals["Id"]] = vals
				return nil
			})
			if err != nil {
				return err
			}
		}
		return read("ContentVersion", []string{"Id"}, func(_ []sq.BoundColumn, r map[string]any) error {
			ref, err := ops.BlobRef(f.ctx, "ContentVersion", r["Id"].(string))
			if err != nil {
				return fmt.Errorf("ContentVersion %s body: %w", r["Id"], err)
			}
			tr.blobs[r["Id"].(string)] = ref.SHA
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func TestRoundTripClean(t *testing.T) {
	f, path := exportLoadedFixture(t, 0)
	checkExportReport(t, f, path, "export", 0)
	target := newLoadFixture(t, nil)
	loadExport(t, target, path, filepath.Join("../../compat/fixtures/plan-45", "users.csv"))
	checkExportReport(t, target, path, "load", 0)

	objects := []string{"Account", "Contact", "Opportunity", "OpportunityLineItem", "Campaign", "OpportunityHistory"}
	src, dst := readTenant(t, f, objects), readTenant(t, target, objects)
	skip := map[string]bool{"SystemModstamp": true, "LastViewedDate": true, "LastReferencedDate": true}
	for _, object := range objects {
		if len(src.rows[object]) == 0 {
			t.Errorf("%s: no source records, the comparison would prove nothing", object)
		}
		inDst := map[string]bool{}
		for _, fl := range dst.fields[object] {
			inDst[fl.Name] = true
		}
		for id, want := range src.rows[object] {
			got, ok := dst.rows[object][id]
			if !ok {
				t.Errorf("%s %s: missing in the fresh tenant", object, id)
				continue
			}
			for _, fl := range src.fields[object] {
				if skip[fl.Name] || !inDst[fl.Name] {
					continue
				}
				a, b := want[fl.Name], got[fl.Name]
				if slices.Contains(fl.ReferenceTo, "User") || slices.Contains(fl.ReferenceTo, "Pricebook2") {
					a, b = src.lookup[a], dst.lookup[b]
				}
				if a != b {
					t.Errorf("%s %s.%s differs between the tenants: %q vs %q", object, id, fl.Name, a, b)
				}
			}
		}
		if len(dst.rows[object]) != len(src.rows[object]) {
			t.Errorf("%s: %d records in the source, %d in the fresh tenant", object, len(src.rows[object]), len(dst.rows[object]))
		}
	}
	if len(src.blobs) == 0 {
		t.Fatal("no file bodies in the source tenant")
	}
	if len(dst.blobs) != len(src.blobs) {
		t.Errorf("ContentVersion: %d records in the source, %d in the fresh tenant", len(src.blobs), len(dst.blobs))
	}
	for id, sha := range src.blobs {
		if dst.blobs[id] != sha {
			t.Errorf("ContentVersion %s body hash differs between the tenants", id)
		}
	}
}
