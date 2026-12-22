package reconcile

import (
	"context"
	"path/filepath"
	"testing"

	"salescompel/internal/dryrun"
	"salescompel/internal/load"
	"salescompel/internal/records"
)

// An --on-conflict overwrite retry continues the run before the delta, not
// the delta's first run. Reconcile keeps the base's outcomes on a legacy
// base and the first run's failures, which the retry never revisits.
func TestReconcileChainRetryLegacyBase(t *testing.T) {
	tt := newTestTenant(t)
	base := reconcileBundle(t, "", baseRows+"001000000000Dc5,\n", "")
	delta := reconcileBundle(t, base, "Id,Name\n"+accountA+",Updated\n001000000000Dc6,\n", "")
	first := tt.loadFixture(base)
	tt.exec("UPDATE sc_load.runs SET options=options-'manifestSha256' WHERE tenant_id=$1 AND id=$2", tt.tenant, first.Run.ID)
	tt.changeAccount(func(ops *records.Tx) error {
		return ops.Update(tt.ctx, "Account", sourceKey(accountA), map[string]any{"Name": "Local"})
	})
	kept := tt.loadAfter(delta, first.Run.ID)
	if kept.Exit != 4 {
		t.Fatalf("delta exit %d", kept.Exit)
	}
	opts := load.Options{Tenant: tt.tenant, Inputs: []string{delta}, UsersFile: filepath.Join(fixtures, "users.csv"),
		AcceptBlockers: true, Out: t.TempDir(), OnConflict: "overwrite"}
	retry, err := load.New(tt.pool, testBinder{tt.pool}, opts).Run(tt.ctx, func(context.Context) (dryrun.Report, error) { return dryrun.Report{Verdict: "ready"}, nil }, nil)
	if err != nil || retry.Exit != 0 {
		t.Fatalf("retry exit %d: %v", retry.Exit, err)
	}
	if n := tt.count("SELECT count(*) FROM sc_load.runs WHERE tenant_id=$1 AND id=$2 AND options->>'baseRun'=$3 AND options->>'retryOf'=$4", retry.Run.ID, first.Run.ID, kept.Run.ID); n != 1 {
		t.Fatal("retry options name the wrong runs")
	}
	for _, bases := range [][]string{{base}, nil} {
		r := tt.check(Options{Tenant: tt.tenant, Inputs: []string{delta}, Bases: bases, Out: t.TempDir()}, 0)
		if r.Unexplained != 0 || r.Explained == 0 {
			t.Fatal(bases, r)
		}
	}
}
