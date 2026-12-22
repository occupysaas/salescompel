package reconcile

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

const (
	accountA = "001000000000Dc1"
	accountB = "001000000000Dc2"
	accountC = "001000000000Dc3"
	baseRows = "Id,Name\n" + accountA + ",First\n" + accountB + ",Second\n" + accountC + ",Third\n"
	updateA  = "Name,Id\nUpdated," + accountA + "\n"
	deleteB  = "Id,DeletedDate\n" + accountB + ",2026-12-01T00:30:00Z\n"
)

func reconcileBundle(t *testing.T, base, data, deleted string, gaps ...bundle.DeletionGap) string {
	t.Helper()
	src := bundle.ManifestSource{Kind: "salesforce", OrgID: sourceKey("00D000000000001")}
	created := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var delta *bundle.ManifestDelta
	if base != "" {
		m, hash, err := bundle.ReadManifest(base)
		if err != nil {
			t.Fatal(err)
		}
		at, err := time.Parse(time.RFC3339, m.CreatedAt)
		if err != nil {
			t.Fatal(err)
		}
		created = at.Add(time.Hour)
		delta = &bundle.ManifestDelta{Since: m.Until(), Base: &bundle.ManifestBase{
			CreatedAt: m.CreatedAt, OrgID: m.Source.OrgID, ManifestSHA256: hash,
		}, DeletionGaps: gaps}
	}
	w, err := bundle.NewWriter(t.TempDir(), src, created)
	if err != nil {
		t.Fatal(err)
	}
	w.Update(func(m *bundle.Manifest) { m.Delta = delta })
	for folder, body := range map[string]string{"data": data, "deleted": deleted} {
		if body == "" {
			continue
		}
		f, err := w.Create(folder + "/Account.csv")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(f, body); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	return w.Dir()
}

func (tt *testTenant) deltaLoad(path string, exit int) {
	tt.t.Helper()
	if got := tt.loadFixture(path); got.Exit != exit {
		tt.t.Fatalf("load exit %d want %d: %+v", got.Exit, exit, got.Report.Objects)
	}
}

func (tt *testTenant) changeAccount(fn func(*records.Tx) error) {
	tt.t.Helper()
	err := (testBinder{tt.pool}).Within(tt.ctx, policy.Principal{Tenant: tt.tenant, User: tt.admin}, func(_ pgx.Tx, ops *records.Tx) error { return fn(ops) })
	if err != nil {
		tt.t.Fatal(err)
	}
}

func TestReconcileDeltaAlone(t *testing.T) {
	tt := newTestTenant(t)
	base := reconcileBundle(t, "", baseRows, "")
	delta := reconcileBundle(t, base, updateA, deleteB)
	tt.deltaLoad(base, 0)
	tt.deltaLoad(delta, 0)
	o := Options{Tenant: tt.tenant, Inputs: []string{delta}, Out: t.TempDir()}
	r := tt.check(o, 0)
	if a := r.result("Account"); r.Mode != "load" || a.Matched != 1 || a.Extras != 0 || r.Explained != 0 {
		t.Fatal(r)
	}
	tt.changeAccount(func(ops *records.Tx) error {
		results, err := ops.Undelete(tt.ctx, []string{sourceKey(accountB)})
		if err == nil && (len(results) != 1 || !results[0].Success) {
			t.Fatalf("undelete: %+v", results)
		}
		return err
	})
	o.Out = t.TempDir()
	if r := tt.check(o, 4); r.Unexplained != 1 {
		t.Fatal(r)
	}
}

func TestReconcileDeltaKeptConflictExplained(t *testing.T) {
	tt := newTestTenant(t)
	base := reconcileBundle(t, "", baseRows, "")
	delta := reconcileBundle(t, base, updateA, deleteB)
	tt.deltaLoad(base, 0)
	for _, id := range []string{accountA, accountB} {
		tt.changeAccount(func(ops *records.Tx) error {
			return ops.Update(tt.ctx, "Account", sourceKey(id), map[string]any{"Name": "Local"})
		})
	}
	tt.deltaLoad(delta, 4)
	for _, bases := range [][]string{nil, {base}} {
		r := tt.check(Options{Tenant: tt.tenant, Inputs: []string{delta}, Bases: bases, Out: t.TempDir()}, 0)
		if r.result("Account").ExplainedCodes["delta-conflict-kept"] != 2 || r.Explained != 2 {
			t.Fatal(r)
		}
	}
}

func TestReconcileDeltaDeletionOnly(t *testing.T) {
	tt := newTestTenant(t)
	base := reconcileBundle(t, "", "Id,Name\n"+accountA+",First\n", "")
	delta := reconcileBundle(t, base, "", deleteB, bundle.DeletionGap{Object: "Account", Reason: "retention", AvailableFrom: "2026-12-01T00:15:00Z"})
	tt.deltaLoad(base, 0)
	tt.deltaLoad(delta, 4)
	r := tt.check(Options{Tenant: tt.tenant, Inputs: []string{delta}, Out: t.TempDir()}, 0)
	codes := r.result("Account").ExplainedCodes
	if codes["delete-not-loaded"] != 1 || codes["delta-deletions-incomplete"] != 1 || r.Explained != 2 {
		t.Fatal(r)
	}
}

func TestReconcileChain(t *testing.T) {
	tt := newTestTenant(t)
	base := reconcileBundle(t, "", baseRows, "")
	delta := reconcileBundle(t, base, updateA, deleteB)
	tt.deltaLoad(base, 0)
	tt.deltaLoad(delta, 0)
	o := Options{Tenant: tt.tenant, Inputs: []string{delta}, Bases: []string{base}, Out: t.TempDir(), Chunk: 1}
	r := tt.check(o, 0)
	if a := r.result("Account"); a.Matched != 2 || a.InputRows != 2 || a.Extras != 0 {
		t.Fatal(r)
	}
	tt.changeAccount(func(ops *records.Tx) error {
		_, err := ops.Create(tt.ctx, "Account", map[string]any{"Name": "Local"})
		return err
	})
	o.Out = t.TempDir()
	if r := tt.check(o, 4); r.Unexplained != 1 || r.result("Account").Extras != 1 {
		t.Fatal(r)
	}
}

func TestReconcileChainRestore(t *testing.T) {
	tt := newTestTenant(t)
	base := reconcileBundle(t, "", baseRows, "")
	first := reconcileBundle(t, base, updateA, deleteB)
	last := reconcileBundle(t, first, "Id,Name\n"+sourceKey(accountB)+",Restored\n", strings.ReplaceAll(deleteB, accountB, accountC))
	for _, path := range []string{base, first, last} {
		tt.deltaLoad(path, 0)
	}
	r := tt.check(Options{Tenant: tt.tenant, Inputs: []string{last}, Bases: []string{base, first}, Out: t.TempDir()}, 0)
	if a := r.result("Account"); a.Matched != 2 || a.Extras != 0 {
		t.Fatal(r)
	}
}

func TestReconcileChainOutOfOrder(t *testing.T) {
	tt := newTestTenant(t)
	base := reconcileBundle(t, "", baseRows, "")
	first := reconcileBundle(t, base, updateA, "")
	last := reconcileBundle(t, first, "", deleteB)
	for _, bases := range [][]string{{base}, {first, base}, {base, first, first}} {
		o := Options{Tenant: tt.tenant, Inputs: []string{last}, Bases: bases, Out: t.TempDir()}
		res, err := New(tt.pool, testBinder{tt.pool}, o).Run(tt.ctx)
		if res.Exit != 3 || err == nil || !strings.Contains(err.Error(), "order") {
			t.Fatalf("exit %d error %v", res.Exit, err)
		}
	}
}

func TestReconcileChainEarlierConflict(t *testing.T) {
	tt := newTestTenant(t)
	base := reconcileBundle(t, "", baseRows, "")
	first := reconcileBundle(t, base, "Id,Name,Phone\n"+accountA+",Updated,\n", deleteB)
	last := reconcileBundle(t, first, "Id,Name\n001000000000Dc4,New\n", "")
	tt.deltaLoad(base, 0)
	tt.changeAccount(func(ops *records.Tx) error {
		return ops.Update(tt.ctx, "Account", sourceKey(accountA), map[string]any{"Name": "Local"})
	})
	tt.deltaLoad(first, 4)
	tt.deltaLoad(last, 0)
	o := Options{Tenant: tt.tenant, Inputs: []string{last}, Bases: []string{base, first}, Out: t.TempDir()}
	r := tt.check(o, 0)
	if a := r.result("Account"); a.ExplainedCodes["delta-conflict-kept"] != 1 || a.Matched != 2 || a.Differs != 1 || a.Extras != 0 {
		t.Fatal(r)
	}

	// The kept Name cannot explain an unrelated discrepancy on that row.
	tt.exec("UPDATE accounts SET phone='other' WHERE tenant_id=$1 AND id=$2", tt.tenant, sourceKey(accountA))
	o.Out = t.TempDir()
	r = tt.check(o, 4)
	if a := r.result("Account"); a.Codes[CodeValueDiffers] != 1 || r.Unexplained != 1 || r.Explained != 1 {
		t.Fatal(r)
	}
}
