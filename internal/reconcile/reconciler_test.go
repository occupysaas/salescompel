package reconcile

import (
	"archive/zip"
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/dryrun"
	"salescompel/internal/files"
	"salescompel/internal/load"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

const fixtures = "../../compat/fixtures/plan-45"

func fixtureZip(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	if err = w.AddFS(os.DirFS(filepath.Join(fixtures, name))); err != nil {
		t.Fatal(err)
	}
	if err = errors.Join(w.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	return path
}

func (tt *testTenant) loadFixture(input string) load.Result {
	opts := load.Options{Tenant: tt.tenant, Inputs: []string{input}, UsersFile: filepath.Join(fixtures, "users.csv"), AcceptBlockers: true, Out: tt.t.TempDir()}
	res, err := load.New(tt.pool, testBinder{tt.pool}, opts).Run(tt.ctx, func(context.Context) (dryrun.Report, error) { return dryrun.Report{Verdict: "ready"}, nil }, nil)
	if err != nil {
		tt.t.Fatal(err)
	}
	return res
}

func fixture(t *testing.T, name string) (*testTenant, Options, load.Result) {
	return fixtureInput(t, fixtureZip(t, name))
}

func fixtureInput(t *testing.T, input string) (*testTenant, Options, load.Result) {
	tt := newTestTenant(t)
	records.SetBlobStore(files.NewPostgres(tt.pool))
	t.Cleanup(func() { records.SetBlobStore(nil) })
	_, err := metadata.CreateObject(tt.ctx, tt.pool, tt.tenant, metadata.ObjectInput{Name: "Widget__c", Label: "Widget", PluralLabel: "Widgets"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := metadata.DeleteObject(tt.ctx, tt.pool, tt.tenant, "Widget__c"); err != nil {
			t.Error(err)
		}
	})
	_, err = metadata.CreateField(tt.ctx, tt.pool, tt.tenant, metadata.FieldInput{Object: "Widget__c", Name: "Notes__c", Label: "Notes", Type: "Text", Length: 80})
	if err != nil {
		t.Fatal(err)
	}
	return tt, Options{Tenant: tt.tenant, Inputs: []string{input}, Out: t.TempDir()}, tt.loadFixture(input)
}

func (tt *testTenant) check(o Options, exit int) Report {
	tt.t.Helper()
	res, err := New(tt.pool, testBinder{tt.pool}, o).Run(tt.ctx)
	if err != nil || res.Exit != exit {
		tt.t.Fatalf("exit %d want %d: %v objects %+v", res.Exit, exit, err, res.Report.Objects)
	}
	for _, obj := range res.Report.Objects {
		if obj.InputRows != obj.Matched+obj.Absent+obj.Differs+obj.NotCompared {
			tt.t.Fatal(obj)
		}
	}
	return res.Report
}

func TestReconcileCleanLoad(t *testing.T) {
	tt, o, l := fixture(t, "clean")
	var progress strings.Builder
	o.Progress = &progress
	r := tt.check(o, 0)
	if !strings.Contains(progress.String(), "reconcile Contact: 1000 rows compared\n") {
		t.Error("missing contact progress")
	}
	if l.Exit != 0 || r.Unexplained != 0 {
		t.Fatalf("load exit %d, unexplained %d", l.Exit, r.Unexplained)
	}
	for _, code := range []string{CodeIDRemapped, CodeReferenceUnresolved} {
		var got, want int64
		for _, obj := range r.Objects {
			got += obj.Codes[code]
		}
		for _, obj := range l.Report.Objects {
			counts := obj.Remapped
			if code == CodeReferenceUnresolved {
				counts = obj.Unresolved
			}
			for _, n := range counts {
				want += n
			}
		}
		if got != want {
			t.Errorf("%s = %d want %d", code, got, want)
		}
	}
}

func TestReconcileNothingToCompare(t *testing.T) {
	tt := newTestTenant(t)
	r, e := New(tt.pool, testBinder{tt.pool}, Options{Tenant: tt.tenant, Inputs: []string{fixtureZip(t, "clean")}}).Run(tt.ctx)
	if !errors.Is(e, ErrNothingToCompare) || r.Exit != 5 {
		t.Fatalf("%v %d", e, r.Exit)
	}
}

func TestReconcileByRunID(t *testing.T) {
	tt, o, l := fixture(t, "clean")
	o.Inputs = []string{fixtureZip(t, "clean")}
	res, err := New(tt.pool, testBinder{tt.pool}, o).Run(tt.ctx)
	if res.Exit != 5 || !errors.Is(err, ErrNothingToCompare) {
		t.Fatal(res.Exit, err)
	}
	o.RunID = l.Run.ID
	r := tt.check(o, 0)
	if !slices.Contains(r.Notes, CodeInputHashDiffers) {
		t.Fatal(r.Notes)
	}
}

func TestReconcileCountsAddUp(t *testing.T) {
	tt, o, _ := fixture(t, "clean")
	tt.check(o, 0)
}

func TestReconcileFailedRowsExplained(t *testing.T) {
	tt := newTestTenant(t)
	dir := t.TempDir()
	data, err := os.ReadFile(filepath.Join(fixtures, "refusals/blocked/Account.csv"))
	if err != nil {
		t.Fatal(err)
	}
	// The stock row is loadable with --accept-blockers. Add a row that fails
	// the required Name check to exercise reconciliation of a recorded refusal.
	data = append(data, []byte("001000000000999,,\n")...)
	if err = os.WriteFile(filepath.Join(dir, "Account.csv"), data, 0600); err != nil {
		t.Fatal(err)
	}
	l := tt.loadFixture(dir)
	r := tt.check(Options{Tenant: tt.tenant, Inputs: []string{dir}, Out: t.TempDir()}, 0)
	if l.Exit != 4 || r.result("Account").Absent != 1 || r.result("Account").ExplainedCodes["REQUIRED_FIELD_MISSING"] != 1 {
		t.Fatal(l.Exit, r)
	}

}

func TestReconcileTamperedValue(t *testing.T) {
	tt, o, _ := fixture(t, "clean")
	tt.exec("UPDATE accounts SET name='edited' WHERE tenant_id=$1", tt.tenant)
	r := tt.check(o, 4)
	body, e := os.ReadFile(filepath.Join(o.Out, "differences", "Account.csv"))
	if e != nil || !strings.Contains(string(body), "value-differs,false,Name") || r.result("Account").Codes[CodeValueDiffers] == 0 {
		t.Fatal(e, r)
	}
}

func TestReconcileFileDiffers(t *testing.T) {
	tt, o, _ := fixture(t, "clean")
	tt.exec("UPDATE sc_files.blob_chunks SET data='edited' WHERE tenant_id=$1", tt.tenant)
	r := tt.check(o, 4)
	if r.result("ContentVersion").Codes[CodeFileDiffers] == 0 {
		t.Fatal(r)
	}
}

func (tt *testTenant) editRecord(del bool) {
	id := tt.text("SELECT id FROM accounts WHERE tenant_id=$1 ORDER BY id DESC LIMIT 1")
	e := (testBinder{tt.pool}).Within(tt.ctx, policy.Principal{Tenant: tt.tenant, User: tt.admin}, func(_ pgx.Tx, ops *records.Tx) error {
		if del {
			return ops.Delete(tt.ctx, "Account", id)
		}
		return ops.Update(tt.ctx, "Account", id, map[string]any{"Name": "edited", "Industry": "Banking"})
	})
	if e != nil {
		tt.t.Fatal(e)
	}
}

func TestReconcileEditedField(t *testing.T) {
	tt, o, _ := fixture(t, "clean")
	tt.editRecord(false)
	r := tt.check(o, 0)
	if r.result("Account").Codes[CodeChangedAfterLoad] < 2 || r.ChangedTotal != 1 || len(r.Changed) != 1 || !slices.Contains(r.Changed[0].Fields, "Name") || !slices.Contains(r.Changed[0].Fields, "Industry") {
		t.Fatal(r)
	}
}

func TestReconcileBinnedRecord(t *testing.T) {
	tt, o, _ := fixture(t, "clean")
	tt.editRecord(true)
	r := tt.check(o, 0)
	if r.result("Account").Codes[CodeDeletedAfterLoad] != 1 {
		t.Fatal(r)
	}
}

func TestReconcilePurgedRecord(t *testing.T) {
	tt, o, _ := fixture(t, "clean")
	tt.exec("DELETE FROM accounts WHERE tenant_id=$1 AND id=(SELECT max(id) FROM accounts WHERE tenant_id=$1)", tt.tenant)
	r := tt.check(o, 4)
	if r.result("Account").Codes[CodeRecordMissing] != 1 {
		t.Fatal(r)
	}
}

func TestReconcileDerivedDiffers(t *testing.T) {
	tt, o, l := fixture(t, "clean")
	body, err := os.ReadFile(filepath.Join(fixtures, "clean/Opportunity.csv"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	edited := strings.Replace(string(body), ",180,", ",181,", 1)
	if err = os.WriteFile(filepath.Join(dir, "Opportunity.csv"), []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	o.Inputs, o.RunID = []string{dir}, l.Run.ID
	r := tt.check(o, 4)
	if r.result("Opportunity").Codes[CodeDerivedDiffers] != 1 {
		t.Fatal(r)
	}
}

func TestReconcileDerivedChildEvidence(t *testing.T) {
	tt, o, l := fixture(t, "clean")
	for _, tc := range []struct {
		object, childID, code string
		exit                  int
	}{
		{"OpportunityHistory", "008000000000999", CodeDerivedDiffers, 4},
		{"OpportunityLineItem", "00k000000000999", CodeDerivedChildMissing, 0},
	} {
		t.Run(tc.object, func(t *testing.T) {
			dir := t.TempDir()
			for object, body := range map[string]string{
				"Opportunity": "Id,Amount\n006OP0000000001YAA,181\n",
				tc.object:     "Id,OpportunityId,IsDeleted\n" + tc.childID + ",006OP0000000001YAA,true\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, object+".csv"), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			opts := o
			opts.Inputs, opts.RunID, opts.Out = []string{dir}, l.Run.ID, t.TempDir()
			res, err := New(tt.pool, testBinder{tt.pool}, opts).Run(tt.ctx)
			if err != nil || res.Exit != tc.exit || res.Report.result(tc.object).Codes[CodeSourceDeleted] != 1 || res.Report.result("Opportunity").Codes[tc.code] != 1 {
				t.Fatalf("exit %d, error %v, objects %+v", res.Exit, err, res.Report.Objects)
			}
		})
	}
}

func TestReconcileAbandonedThenComplete(t *testing.T) {
	tt, o, old := fixture(t, "clean")
	tt.exec("UPDATE sc_load.runs SET state='abandoned' WHERE tenant_id=$1 AND id=$2", tt.tenant, old.Run.ID)
	current := tt.loadFixture(o.Inputs[0])
	if current.Run.ID == old.Run.ID {
		t.Fatal("expected new run")
	}
	r := tt.check(o, 0)
	if r.result("Account").Matched != 40 || r.result("Account").Extras != 0 {
		t.Fatal(r)
	}
}

func TestReconcileWritesNothing(t *testing.T) {
	tt, o, _ := fixture(t, "clean")
	type snapshot struct {
		count  int
		digest string
	}
	snapshotTables := func() map[string]snapshot {
		rows, err := tt.pool.Query(tt.ctx, `SELECT DISTINCT table_schema,table_name FROM information_schema.columns WHERE column_name='tenant_id' AND table_schema IN ('public','sc_setup','sc_load','sc_files','sc_records','sc_bin')`)
		if err != nil {
			t.Fatal(err)
		}
		tables, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ Schema, Table string }])
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]snapshot{}
		for _, table := range tables {
			name := pgx.Identifier{table.Schema, table.Table}.Sanitize()
			var v snapshot
			query := `SELECT count(*), md5(coalesce(string_agg(t::text, ',' ORDER BY t::text COLLATE "C"), '')) FROM ` + name + ` t WHERE tenant_id=$1`
			if err := tt.pool.QueryRow(tt.ctx, query, tt.tenant).Scan(&v.count, &v.digest); err != nil {
				t.Fatal(name, err)
			}
			out[name] = v
		}
		return out
	}
	before := snapshotTables()
	tt.check(o, 0)
	if !maps.Equal(before, snapshotTables()) {
		t.Fatal("tenant table contents changed")
	}
}

func TestReconcileInvalidInput(t *testing.T) {
	r, err := New(nil, nil, Options{Inputs: []string{fixtureZip(t, "refusals/invalid")}}).Run(t.Context())
	if err == nil || r.Exit != 3 {
		t.Fatalf("invalid CSV: exit %d, err %v", r.Exit, err)
	}
}

func TestReconcileQueueMappedDirectly(t *testing.T) {
	tt := newTestTenant(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Group.csv"), []byte("Id,Type\n00G000000000001,Queue\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tt.loadFixture(dir)
	r := tt.check(Options{Tenant: tt.tenant, Inputs: []string{dir}, Out: t.TempDir()}, 0)
	if r.result("Group").NotCompared != 1 {
		t.Fatal(r)
	}
}

func TestReconcileByRunIDDoesNotExplainDifferentRow(t *testing.T) {
	tt := newTestTenant(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "Account.csv")
	if err := os.WriteFile(path, []byte("Id,Name\ninvalid,Fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	l := tt.loadFixture(dir)
	if err := os.WriteFile(path, []byte("Id,Name\n001000000000001,Fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r := tt.check(Options{Tenant: tt.tenant, Inputs: []string{dir}, RunID: l.Run.ID, Out: t.TempDir()}, 4)
	if r.result("Account").Codes[CodeRecordMissing] != 1 {
		t.Fatal(r)
	}
}
