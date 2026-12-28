package records

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/callout"
	"salescompel/internal/soql"
)

func TestNoTransactionDuringCallout(t *testing.T) {
	f := newSegmentFixture(t)
	var during struct{ locks, idle, acquired int }
	var deploy error
	rt := f.runtime(func(context.Context) {
		during.locks, during.idle = f.held()
		during.acquired = int(f.pool.Stat().AcquiredConns())
		// A metadata change takes the catalog lock exclusively; it completes
		// while the callout waits. The timeout is reached only by a hang.
		deploy = pgx.BeginFunc(f.ctx, f.admin, func(tx pgx.Tx) error {
			if _, err := tx.Exec(f.ctx, "SET LOCAL lock_timeout = '20s'"); err != nil {
				return err
			}
			_, err := tx.Exec(f.ctx, "SELECT pg_advisory_xact_lock($1)", CatalogLock)
			return err
		})
	})
	var handleErr error
	segs := f.segments(SegmentOptions{})
	err := segs.Run(WithCallouts(f.ctx, rt), func(ctx context.Context, db pgx.Tx) error {
		tx := Bind(db, f.execution, *f.p.Catalog)
		ctx, a := tx.Automation(ctx)
		if locks, idle := f.held(); locks != 1 || idle != 1 {
			t.Fatalf("in the segment: locks=%d idle=%d, want 1 and 1 (the probe is blind)", locks, idle)
		}
		if _, err := db.Exec(ctx, "SELECT set_config('segtest.mark','first',true)"); err != nil {
			return err
		}
		if _, err := tx.Query(ctx, "SELECT Id FROM Account", soql.Options{}); err != nil {
			return err
		}
		resp, err := a.Callout(ctx, f.call())
		if resp != nil || !errors.As(err, new(*callout.Error)) {
			t.Fatalf("callout: %v %v", resp, err)
		}
		handleErr = segs.Callout(ctx, 0, func(ctx context.Context) error {
			_, err := db.Exec(ctx, "SELECT 1")
			return err
		})
		// The records.Tx bound before the callouts reads in the new segment.
		var mark *string
		if err = db.QueryRow(ctx, "SELECT nullif(current_setting('segtest.mark',true),'')").Scan(&mark); err != nil || mark != nil {
			t.Fatalf("still in the first segment: %v %v", mark, err)
		}
		_, err = tx.Query(ctx, "SELECT Id FROM Account", soql.Options{})
		return err
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if f.calls != 1 || during.locks != 0 || during.idle != 0 || during.acquired != 0 || deploy != nil {
		t.Fatalf("during the callout: calls=%d %+v deploy=%v", f.calls, during, deploy)
	}
	if !errors.Is(handleErr, errNoSegment) {
		t.Fatalf("the handle reached a connection during the callout: %v", handleErr)
	}
	if locks, idle := f.held(); locks != 0 || idle != 0 || f.pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("after the run: locks=%d idle=%d", locks, idle)
	}
}

func TestSegments(t *testing.T) {
	f := newSegmentFixture(t)
	rt := f.runtime(nil)
	ctx := WithCallouts(f.ctx, rt)

	t.Run("counters carried across segments", func(t *testing.T) {
		err := f.segments(SegmentOptions{}).Run(ctx, func(ctx context.Context, db pgx.Tx) error {
			ctx, a := Bind(db, f.execution, *f.p.Catalog).Automation(ctx)
			if _, err := a.Query(ctx, ModeUser, "SELECT Id FROM Account"); err != nil {
				return err
			}
			if _, err := a.Callout(ctx, f.call()); !errors.Is(err, errProbe) && !errors.As(err, new(*callout.Error)) {
				return err
			}
			if a.unit.queries != 1 {
				t.Fatalf("queries after the callout: %d", a.unit.queries)
			}
			_, err := a.Query(ctx, ModeUser, "SELECT Id FROM Account")
			if a.unit.queries != 2 {
				t.Fatalf("queries in the second segment: %d", a.unit.queries)
			}
			return err
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a fault rolls the segment back and the bookkeeping commits", func(t *testing.T) {
		fault := errors.New("fault")
		var before time.Duration
		opts := SegmentOptions{BeforeCallout: func(_ context.Context, sp pgx.Tx, timeout time.Duration) error {
			before = timeout
			f.create(BeginUnit(context.Background()), Bind(sp, f.execution, *f.p.Catalog), "seg-before")
			return nil
		}}
		var finished error
		err := f.segments(opts).Run(ctx, func(ctx context.Context, db pgx.Tx) error {
			tx := Bind(db, f.execution, *f.p.Catalog)
			ctx, a := tx.Automation(ctx)
			call := f.call()
			call.Timeout = 7 * time.Second
			if _, err := a.Callout(ctx, call); !errors.As(err, new(*callout.Error)) {
				return err
			}
			f.create(ctx, tx, "seg-fault")
			return fault
		}, func(ctx context.Context, db pgx.Tx, err error) error {
			finished = err
			f.create(ctx, Bind(db, f.execution, *f.p.Catalog), "seg-bookkeeping")
			return nil
		})
		if !errors.Is(err, fault) || !errors.Is(finished, fault) {
			t.Fatalf("run=%v finish saw %v", err, finished)
		}
		if before != 7*time.Second {
			t.Fatalf("BeforeCallout timeout %v", before)
		}
		if f.accounts("seg-fault") != 0 || f.accounts("seg-bookkeeping") != 1 || f.accounts("seg-before") != 1 {
			t.Fatalf("fault=%d bookkeeping=%d before=%d", f.accounts("seg-fault"), f.accounts("seg-bookkeeping"), f.accounts("seg-before"))
		}
	})

	t.Run("a failed finish commits nothing", func(t *testing.T) {
		bad := errors.New("bookkeeping failed")
		err := f.segments(SegmentOptions{}).Run(ctx, func(ctx context.Context, db pgx.Tx) error {
			f.create(ctx, Bind(db, f.execution, *f.p.Catalog), "seg-unfinished")
			return nil
		}, func(context.Context, pgx.Tx, error) error { return bad })
		if !errors.Is(err, bad) || f.accounts("seg-unfinished") != 0 {
			t.Fatalf("run=%v rows=%d", err, f.accounts("seg-unfinished"))
		}
	})

	t.Run("a callout after a write", func(t *testing.T) {
		calls := f.calls
		err := f.segments(SegmentOptions{}).Run(ctx, func(ctx context.Context, db pgx.Tx) error {
			tx := Bind(db, f.execution, *f.p.Catalog)
			ctx, a := tx.Automation(ctx)
			f.create(ctx, tx, "seg-written")
			if _, err := a.Callout(ctx, f.call()); !errors.Is(err, ErrCalloutUncommittedWork) {
				t.Fatalf("after a records write: %v", err)
			}
			return nil
		}, nil)
		if err != nil || f.calls != calls || f.accounts("seg-written") != 1 {
			t.Fatalf("run=%v calls=%d rows=%d", err, f.calls-calls, f.accounts("seg-written"))
		}
	})

	t.Run("a write under another unit or on the raw handle", func(t *testing.T) {
		if err := f.segments(SegmentOptions{}).Run(ctx, func(ctx context.Context, db pgx.Tx) error {
			f.create(ctx, Bind(db, f.execution, *f.p.Catalog), "seg-raw")
			return nil
		}, nil); err != nil {
			t.Fatal(err)
		}
		calls := f.calls
		for _, how := range []string{"other unit", "raw"} {
			err := f.segments(SegmentOptions{}).Run(ctx, func(ctx context.Context, db pgx.Tx) error {
				tx := Bind(db, f.execution, *f.p.Catalog)
				ctx, a := tx.Automation(ctx)
				if how == "raw" {
					if _, err := db.Exec(ctx, "UPDATE "+table(f.p, "Account")+" SET name=name WHERE name='seg-raw'"); err != nil {
						return err
					}
				} else {
					f.create(BeginUnit(ctx), tx, "seg-other-unit")
				}
				if a.Written() {
					t.Fatalf("%s: the flag saw the write", how)
				}
				if _, err := a.Callout(ctx, f.call()); !errors.Is(err, ErrCalloutUncommittedWork) {
					t.Fatalf("%s: %v", how, err)
				}
				return nil
			}, nil)
			if err != nil {
				t.Fatal(how, err)
			}
		}
		if f.calls != calls {
			t.Fatalf("calls %d", f.calls-calls)
		}
	})

	t.Run("refusals outside a segment driver", func(t *testing.T) {
		err := Service{Pool: f.pool}.Within(ctx, f.execution, func(tx *Tx) error {
			ctx, a := tx.Automation(ctx)
			if _, err := a.Callout(ctx, f.call()); !errors.Is(err, ErrCalloutNotAvailableHere) {
				t.Fatalf("Within: %v", err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		segs := f.segments(SegmentOptions{})
		err = segs.Run(ctx, func(ctx context.Context, db pgx.Tx) error {
			sp, err := db.Begin(ctx)
			if err != nil {
				return err
			}
			defer sp.Rollback(ctx)
			ctx, a := Bind(sp, f.execution, *f.p.Catalog).Automation(ctx)
			if _, err := a.Callout(ctx, f.call()); !errors.Is(err, ErrCalloutNotAvailableHere) {
				t.Fatalf("savepoint below the handle: %v", err)
			}
			ctx, a = Bind(db, f.execution, *f.p.Catalog).Automation(context.WithoutCancel(f.ctx))
			if _, err := a.Callout(ctx, f.call()); !errors.Is(err, ErrCalloutNotAvailableHere) {
				t.Fatalf("context of another run: %v", err)
			}
			return nil
		}, func(ctx context.Context, db pgx.Tx, _ error) error {
			ctx, a := Bind(db, f.execution, *f.p.Catalog).Automation(ctx)
			if _, err := a.Callout(ctx, f.call()); !errors.Is(err, ErrCalloutNotAvailableHere) {
				t.Fatalf("automation in finish: %v", err)
			}
			if err := segs.Callout(ctx, 0, func(context.Context) error { return nil }); !errors.Is(err, errNoSegment) {
				t.Fatalf("callout from finish: %v", err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		calls := f.calls
		err = f.segments(SegmentOptions{}).Run(ctx, func(ctx context.Context, db pgx.Tx) error {
			ctx, a := Bind(db, f.execution, *f.p.Catalog).Automation(ctx)
			leave, err := a.unit.enter() // as inside a save
			if err != nil {
				return err
			}
			if _, err := a.Callout(ctx, f.call()); !errors.Is(err, ErrCalloutNotAvailableHere) {
				t.Fatalf("inside a save: %v", err)
			}
			leave()
			for _, c := range []callout.Call{{Tenant: "other", User: f.p.User}, {Tenant: f.p.Tenant, User: "005000000000002AAA"}} {
				c.Credential, c.Method, c.Path = "Svc", http.MethodGet, "/x"
				if _, err := a.Callout(ctx, c); !errors.Is(err, errCalloutPrincipal) {
					t.Fatalf("call as %s/%s: %v", c.Tenant, c.User, err)
				}
			}
			return nil
		}, nil)
		if err == nil && f.calls != calls {
			t.Fatalf("calls %d", f.calls-calls)
		}
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("without a runtime", func(t *testing.T) {
		calls := f.calls
		err := f.segments(SegmentOptions{}).Run(f.ctx, func(ctx context.Context, db pgx.Tx) error {
			ctx, a := Bind(db, f.execution, *f.p.Catalog).Automation(ctx)
			if _, err := a.Callout(ctx, f.call()); !errors.Is(err, ErrCalloutsOff) {
				t.Fatalf("%v", err)
			}
			return nil
		}, nil)
		if err != nil || f.calls != calls {
			t.Fatal(err, f.calls-calls)
		}
	})

	t.Run("reload reports a changed catalog", func(t *testing.T) {
		reloads := 0
		reload := func(ctx context.Context, db pgx.Tx) error {
			reloads++
			var one int
			if err := db.QueryRow(ctx, "SELECT 1").Scan(&one); err != nil {
				return err
			}
			if reloads == 2 {
				return fmt.Errorf("flow X: %w", ErrCatalogChanged)
			}
			return nil
		}
		err := NewSegments(f.pool, f.execution, reload, SegmentOptions{}).Run(ctx, func(ctx context.Context, db pgx.Tx) error {
			ctx, a := Bind(db, f.execution, *f.p.Catalog).Automation(ctx)
			if _, err := a.Callout(ctx, f.call()); !errors.As(err, new(*callout.Error)) {
				t.Fatalf("first: %v", err)
			}
			_, err := a.Callout(ctx, f.call())
			return err
		}, nil)
		if !errors.Is(err, ErrCatalogChanged) || reloads != 2 {
			t.Fatalf("run=%v reloads=%d", err, reloads)
		}
	})

	t.Run("a refused BeforeCallout keeps the segment open", func(t *testing.T) {
		calls := f.calls
		busy := errors.New("step in progress")
		opts := SegmentOptions{BeforeCallout: func(ctx context.Context, sp pgx.Tx, _ time.Duration) error {
			f.create(BeginUnit(context.Background()), Bind(sp, f.execution, *f.p.Catalog), "seg-refused-mark")
			return busy
		}}
		err := f.segments(opts).Run(ctx, func(ctx context.Context, db pgx.Tx) error {
			tx := Bind(db, f.execution, *f.p.Catalog)
			ctx, a := tx.Automation(ctx)
			if _, err := a.Callout(ctx, f.call()); !errors.Is(err, busy) {
				t.Fatalf("%v", err)
			}
			f.create(ctx, tx, "seg-after-refusal")
			return nil
		}, nil)
		if err != nil || f.calls != calls || f.accounts("seg-after-refusal") != 1 || f.accounts("seg-refused-mark") != 0 {
			t.Fatalf("run=%v calls=%d after=%d mark=%d", err, f.calls-calls, f.accounts("seg-after-refusal"), f.accounts("seg-refused-mark"))
		}
	})
	t.Run("bookkeeping that leaves master saves queued is refused", func(t *testing.T) {
		calls := f.calls
		opts := SegmentOptions{BeforeCallout: func(ctx context.Context, sp pgx.Tx, _ time.Duration) error {
			_, err := sp.Exec(ctx, "SELECT 1")
			unit(ctx).masters = map[masterKey]queuedMaster{{}: {}}
			return err
		}}
		err := f.segments(opts).Run(ctx, func(ctx context.Context, db pgx.Tx) error {
			ctx, a := Bind(db, f.execution, *f.p.Catalog).Automation(ctx)
			if _, err := a.Callout(ctx, f.call()); !errors.Is(err, errUndrainedUnit) {
				t.Fatalf("%v", err)
			}
			return nil
		}, nil)
		if err != nil || f.calls != calls {
			t.Fatal(err, f.calls-calls)
		}
	})

	t.Run("a driver without reload can't call out", func(t *testing.T) {
		calls := f.calls
		err := NewSegments(f.pool, f.execution, nil, SegmentOptions{}).Run(ctx, func(ctx context.Context, db pgx.Tx) error {
			ctx, a := Bind(db, f.execution, *f.p.Catalog).Automation(ctx)
			if _, err := a.Callout(ctx, f.call()); !errors.Is(err, errNoReload) {
				t.Fatalf("%v", err)
			}
			_, err := db.Exec(ctx, "SELECT 1") // the segment is still open
			return err
		}, nil)
		if err != nil || f.calls != calls {
			t.Fatal(err, f.calls-calls)
		}
	})

	t.Run("a segment lost after a callout fails the run", func(t *testing.T) {
		var finished error
		err := f.segments(SegmentOptions{}).Run(ctx, func(ctx context.Context, db pgx.Tx) error {
			cctx, cancel := context.WithCancel(ctx)
			defer cancel()
			err := f.segments(SegmentOptions{}).Callout(cctx, 0, nil) // not running
			if !errors.Is(err, errNoSegment) {
				t.Fatalf("callout of an idle driver: %v", err)
			}
			_, a := Bind(db, f.execution, *f.p.Catalog).Automation(ctx)
			err = a.segments.Callout(cctx, 0, func(context.Context) error { cancel(); return nil })
			if err == nil {
				t.Fatal("next segment opened with a cancelled context")
			}
			if _, e := db.Exec(ctx, "SELECT 1"); !errors.Is(e, errNoSegment) {
				t.Fatalf("handle after a lost segment: %v", e)
			}
			return nil // as a flow that handled the fault
		}, func(_ context.Context, _ pgx.Tx, err error) error {
			finished = err
			return nil
		})
		if !errors.Is(err, errSegmentLost) || !errors.Is(finished, errSegmentLost) {
			t.Fatalf("run=%v finish saw %v", err, finished)
		}
	})
}
