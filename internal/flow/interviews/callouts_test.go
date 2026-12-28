package interviews

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// txDriver is a Driver that runs work and then finish in one transaction of
// the fixture's user, with a savepoint around work and no segments: enough
// for steps that never call out. before runs ahead of the n-th run. With
// mark set, the second run marks the step through its hooks before work, as
// the BeforeCallout of a callout does.
func (f *fixture) txDriver(before func(n int), mark bool) Driver {
	runs := 0
	return func(ctx context.Context, h Hooks, work func(context.Context, Caller, *records.Tx, pgx.Tx) error,
		finish func(context.Context, *records.Tx, pgx.Tx, error) error) error {
		runs++
		if before != nil {
			before(runs)
		}
		ex, err := policy.ForAPI(policy.Principal{Tenant: f.c.Tenant, User: f.c.User, Perms: f.perms}, "65.0")
		if err != nil {
			return err
		}
		ctx = records.WithOutcomes(ctx, &records.Outcomes{})
		var failed error // work's error, returned after finish committed
		err = records.WithTenantTx(ctx, f.pool, ex, func(tx pgx.Tx) error {
			if mark && runs == 2 {
				if err := h.Mark(ctx, tx, time.Second); err != nil {
					return err
				}
			}
			sp, err := tx.Begin(ctx)
			if err != nil {
				return err
			}
			c := Caller{Tenant: f.c.Tenant, User: f.c.User, Catalog: f.c.Catalog}
			if failed = work(ctx, c, records.Bind(sp, ex, *f.c.Catalog), sp); failed != nil {
				err = sp.Rollback(ctx)
			} else {
				err = sp.Commit(ctx)
			}
			if err != nil || finish == nil {
				return err
			}
			return finish(ctx, records.Bind(tx, ex, *f.c.Catalog), tx, failed)
		})
		if err != nil {
			return err
		}
		return failed
	}
}

// calloutsSetup is setup with the marks on the request's clock.
func calloutsSetup(t *testing.T) *fixture {
	f := setup(t)
	f.c.Clock = func() time.Time { return f.c.Now }
	return f
}

// deactivate makes the flow inactive before the second run of a driver: the
// step run then ends with ErrUnavailable before any callout.
func (f *fixture) deactivate(n int) {
	if n != 2 {
		return
	}
	f.owner(func(tx pgx.Tx) error {
		_, err := tx.Exec(f.ctx, "UPDATE sc_catalog.flow_definitions SET active_version=NULL WHERE tenant_id=$1", f.c.Tenant)
		return err
	})
}

// TestScreenCalloutsUnmark: a step run of a callout path that ends with an
// error before any callout clears the claim's mark, so the step may run
// again at once; once a callout has begun, the mark stays until it expires.
func TestScreenCalloutsUnmark(t *testing.T) {
	t.Run("next before a callout", func(t *testing.T) {
		f := calloutsSetup(t)
		r := f.do(start("one"))
		_, err := NextCallouts(f.ctx, f.txDriver(f.deactivate, false), f.c, r.ID, r.Revision, next1)
		if !errors.Is(err, ErrUnavailable) {
			t.Fatal(err)
		}
		if got, ok := f.saved(r.ID); !ok || got.token != "" || !got.until.IsZero() || got.revision != r.Revision {
			t.Fatalf("%+v %t", got, ok)
		}
		f.accounts(0)
	})
	t.Run("next after a callout began", func(t *testing.T) {
		f := calloutsSetup(t)
		r := f.do(start("one"))
		_, err := NextCallouts(f.ctx, f.txDriver(f.deactivate, true), f.c, r.ID, r.Revision, next1)
		if !errors.Is(err, ErrUnavailable) {
			t.Fatal(err)
		}
		want := f.c.Now.Add(time.Second + busyMargin)
		if got, ok := f.saved(r.ID); !ok || got.token == "" || !got.until.Equal(want) || got.revision != r.Revision {
			t.Fatalf("%+v %t, want the mark until %v", got, ok, want)
		}
	})
	t.Run("start before a callout", func(t *testing.T) {
		f := calloutsSetup(t)
		_, err := StartCallouts(f.ctx, f.txDriver(f.deactivate, false), f.c, "Probe", "one", nil)
		if !errors.Is(err, ErrUnavailable) {
			t.Fatal(err)
		}
		var id string
		check(t, f.root.QueryRow(f.ctx, "SELECT id FROM sc_flow.interviews WHERE tenant_id=$1 AND request_id='one'", f.c.Tenant).Scan(&id))
		if got, ok := f.saved(id); !ok || got.token != "" || !got.until.IsZero() || got.state != "" {
			t.Fatalf("%+v %t", got, ok)
		}
		// The unsaved claim without a mark is started afresh.
		f.deploy(f.xml)
		again := f.do(start("one"))
		if again.Status != "running" || again.Revision != 1 || again.Screen == nil || again.Screen.Name != "S1" {
			t.Fatal(again)
		}
		f.count("sc_flow.interviews", 1)
	})
}
