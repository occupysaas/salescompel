package load

import (
	"context"
	"errors"
	"strings"
	"testing"

	"salescompel/internal/bundle"
	"salescompel/internal/dryrun"
)

func chainData(name string) map[string]string {
	return map[string]string{"Account.csv": "Id,Name\n" + sfID("001000000000Dc1") + "," + name + "\n"}
}

func TestDeltaChainInOrder(t *testing.T) {
	tt := newTestTenant(t)
	base := baseInput(t, chainData("First"))
	full := tt.mustRun(tt.runLoader(base, Options{}))
	delta := deltaInput(t, base, chainData("Second"), nil, nil)
	res := tt.mustRun(tt.runLoader(delta, Options{}))
	if full.Exit != 0 || res.Exit != 0 || res.Run.State != "complete" {
		t.Fatalf("full exit %d, delta exit %d state %s", full.Exit, res.Exit, res.Run.State)
	}
	for _, c := range []struct {
		id, hash, base string
		delta          bool
	}{{full.Run.ID, base.ManifestSHA256, "", false}, {res.Run.ID, delta.ManifestSHA256, full.Run.ID, true}} {
		n := tt.count(`SELECT count(*) FROM sc_load.runs WHERE tenant_id=$1 AND id=$2 AND
			options @> jsonb_build_object('manifestSha256',$3::text,'baseRun',$4::text,'delta',$5::bool,'onConflict','keep')`,
			c.id, c.hash, c.base, c.delta)
		if n != 1 {
			t.Errorf("unexpected options: %s", tt.text("SELECT options::text FROM sc_load.runs WHERE tenant_id=$1 AND id=$2", c.id))
		}
	}
}

// A refused delta must leave the last run and the dry-run report alone.
func (tt *testTenant) refuseDelta(in *bundle.Input, opts Options, want error, exit int) error {
	tt.t.Helper()
	const runs = "SELECT count(*) FROM sc_load.runs WHERE tenant_id=$1"
	before := tt.count(runs)
	res, err := tt.runLoader(in, opts).Run(tt.ctx, func(context.Context) (dryrun.Report, error) {
		tt.t.Fatal("ran the dry run before checking the chain")
		return dryrun.Report{}, nil
	}, noDeploy)
	if !errors.Is(err, want) || res.Exit != exit || tt.count(runs) != before {
		tt.t.Fatalf("exit %d error %v, want %d %v without opening a run", res.Exit, err, exit, want)
	}
	return err
}

func TestDeltaChainOutOfOrder(t *testing.T) {
	tt := newTestTenant(t)
	base := baseInput(t, chainData("First"))
	full := tt.mustRun(tt.runLoader(base, Options{}))
	one := deltaInput(t, base, chainData("Second"), nil, nil)
	two := deltaInput(t, one, chainData("Third"), nil, nil)
	err := tt.refuseDelta(two, Options{}, ErrDeltaOutOfOrder, 3)
	for _, in := range []*bundle.Input{base, one, two} {
		if !strings.Contains(err.Error(), in.Manifest.CreatedAt) {
			t.Errorf("missing bundle time %s in %v", in.Manifest.CreatedAt, err)
		}
	}
	// An explicit run cannot override a known hash mismatch.
	tt.refuseDelta(two, Options{BaseRun: full.Run.ID}, ErrDeltaOutOfOrder, 3)
	tt.mustRun(tt.runLoader(one, Options{}))
	tt.mustRun(tt.runLoader(two, Options{}))
	tt.refuseDelta(one, Options{}, ErrDeltaAlreadyLoaded, 0)
}

func TestDeltaChainTimeBased(t *testing.T) {
	tt := newTestTenant(t)
	base := baseInput(t, chainData("First"))
	full := tt.mustRun(tt.runLoader(base, Options{}))
	delta := deltaInput(t, base, chainData("Second"), nil, func(d *bundle.ManifestDelta) { d.Base = nil })
	tt.refuseDelta(delta, Options{}, ErrDeltaNeedsBaseRun, 3)
	tt.refuseDelta(delta, Options{BaseRun: "run-wrong"}, ErrDeltaOutOfOrder, 3)
	res := tt.mustRun(tt.runLoader(delta, Options{BaseRun: full.Run.ID, OnConflict: "overwrite"}))
	if res.Exit != 0 || tt.count(`SELECT count(*) FROM sc_load.runs WHERE tenant_id=$1 AND id=$2
		AND options->>'baseRun'=$3 AND options->>'onConflict'='overwrite'`, res.Run.ID, full.Run.ID) != 1 {
		t.Fatalf("time-based delta exit %d or missing options", res.Exit)
	}
}

func TestDeltaChainLegacyBase(t *testing.T) {
	tt := newTestTenant(t)
	base := baseInput(t, chainData("First"))
	full := tt.mustRun(tt.runLoader(base, Options{}))
	tt.exec("UPDATE sc_load.runs SET options=options-'manifestSha256' WHERE tenant_id=$1 AND id=$2", tt.tenant, full.Run.ID)
	delta := deltaInput(t, base, chainData("Second"), nil, nil)
	tt.refuseDelta(delta, Options{}, ErrDeltaNeedsBaseRun, 3)
	if res := tt.mustRun(tt.runLoader(delta, Options{BaseRun: full.Run.ID})); res.Exit != 0 {
		t.Fatalf("legacy base exit %d", res.Exit)
	}
}

func TestDeltaChainAlreadyLoaded(t *testing.T) {
	tt := newTestTenant(t)
	base := baseInput(t, chainData("First"))
	full := tt.mustRun(tt.runLoader(base, Options{}))
	delta := deltaInput(t, base, chainData("Second"), nil, nil)
	busy := errors.New("report exists")
	guarded := Options{CheckReport: func() error { return busy }}
	tt.refuseDelta(delta, guarded, busy, 1)
	first := tt.mustRun(tt.runLoader(delta, Options{}))
	overwrite := Options{OnConflict: "overwrite"}
	tt.refuseDelta(delta, guarded, ErrDeltaAlreadyLoaded, 0)
	tt.refuseDelta(delta, overwrite, ErrDeltaAlreadyLoaded, 0)
	tt.exec(`INSERT INTO sc_load.row_outcomes(tenant_id,run_id,object,row_no,source_id,outcome,code)
		VALUES($1,$2,'Account',2,$3,'skipped',$4)`, tt.tenant, first.Run.ID, sfID("001000000000Dc1"), codeConflictKept)
	tt.refuseDelta(delta, Options{}, ErrDeltaAlreadyLoaded, 0)
	l := tt.runLoader(delta, overwrite)
	chain, err := l.checkChain(tt.ctx)
	if err != nil || !chain.Rerun || chain.RetryOf != first.Run.ID || chain.BaseRun != full.Run.ID {
		t.Fatalf("overwrite: chain %+v, error %v", chain, err)
	}
	if res := tt.mustRun(l); res.Run.ID == first.Run.ID || res.Exit != 0 {
		t.Fatalf("overwrite: run %s exit %d", res.Run.ID, res.Exit)
	}
	tt.refuseDelta(delta, overwrite, ErrDeltaAlreadyLoaded, 0)
}

func TestDeltaChainOtherOrg(t *testing.T) {
	tt := newTestTenant(t)
	base := baseInput(t, chainData("First"))
	tt.mustRun(tt.runLoader(base, Options{}))
	base.Manifest.Source.OrgID = sfID("00D000000000002")
	delta := deltaInput(t, base, chainData("Second"), nil, nil)
	tt.refuseDelta(delta, Options{}, ErrDeltaOutOfOrder, 3)
}

func TestDeltaChainUnfinished(t *testing.T) {
	tt := newTestTenant(t)
	base := baseInput(t, chainData("First"))
	tt.mustRun(tt.runLoader(base, Options{}))
	delta := deltaInput(t, base, chainData("Second"), nil, nil)
	l := tt.runLoader(delta, Options{})
	l.in.Metadata = []byte("metadata")
	stop := errors.New("stop at metadata")
	res, err := l.Run(tt.ctx, readyDry, func(context.Context, []byte) ([]LeftOut, error) { return nil, stop })
	if !errors.Is(err, stop) || tt.text("SELECT options->>'manifestSha256' FROM sc_load.runs WHERE tenant_id=$1 AND id=$2 AND state='running'", res.Run.ID) != delta.ManifestSHA256 {
		t.Fatalf("stopped run %s: %v", res.Run.ID, err)
	}
	next := deltaInput(t, delta, chainData("Third"), nil, nil)
	tt.refuseDelta(next, Options{}, ErrOtherRun, 5)
	if err := Abandon(tt.ctx, tt.pool, tt.tenant); err != nil {
		t.Fatal(err)
	}
	tt.refuseDelta(next, Options{}, ErrDeltaOutOfOrder, 3)
	tt.mustRun(tt.runLoader(delta, Options{}))
}

func TestDeltaChainOpenRunDefaults(t *testing.T) {
	tt := newTestTenant(t)
	run, unlock, err := OpenRun(tt.ctx, tt.pool, tt.tenant, "hash", "org", tt.login, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if got := tt.text("SELECT options->>'onConflict' FROM sc_load.runs WHERE tenant_id=$1 AND id=$2", run.ID); got != "keep" {
		t.Fatalf("default conflict policy %q", got)
	}
}
