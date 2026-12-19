package schedule

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/records"
)

// panicking stands in for a flow bug: the step panics inside its records unit.
func (f *fixture) panicking() {
	f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, run func(*records.Tx) error) error {
		return f.Within(ctx, tenant, user, func(*records.Tx) error { panic("injected step panic") })
	})
}

func (f *fixture) runOnceNoPanic() (did bool, err error) {
	f.t.Helper()
	defer func() {
		if r := recover(); r != nil {
			f.t.Fatalf("panic escaped RunOnce: %v", r)
		}
	}()
	return f.w.RunOnce(f.t.Context())
}

func (f *fixture) lastError(where string, args ...any) string {
	f.t.Helper()
	var msg string
	must(f.t, f.pool.QueryRow(f.t.Context(), "SELECT coalesce(last_error,'') FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND "+where, append([]any{f.tenant}, args...)...).Scan(&msg))
	return msg
}

func TestSchedulerPanickingStepFailsItem(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.seed("one")
	f.panicking()
	did, err := f.runOnceNoPanic()
	if !did || err != nil {
		t.Fatal(did, err)
	}
	f.checkGroupFault("injected step panic")
	// The worker keeps running: the retry runs normally.
	f.w.Records = f
	f.now = f.now.Add(15 * time.Minute)
	f.turn(true)
	f.tasks(1, "one")
	f.count("", 0)
}

func TestScheduleRunPanicAdvances(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.schedule("Daily", f.now, "", fixedStep)
	f.panicking()
	did, err := f.runOnceNoPanic()
	if !did || err != nil {
		t.Fatal(did, err)
	}
	id := f.pendingSchedule(f.now.AddDate(0, 0, 1))
	if msg := f.lastError("id=$2", id); !strings.Contains(msg, "injected step panic") {
		t.Fatal(msg)
	}
	f.w.Records = f
	f.turn(false)
	f.tasks(0, "")
}

func TestSchedulerRunRecoversPanic(t *testing.T) {
	// A nil pool panics inside RunOnce; Run logs it and keeps its loop.
	w := &Worker{Name: "guard", Poll: time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Errorf("panic escaped Run: %v", r)
			}
		}()
		done <- w.Run(ctx)
	}()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestSchedulerClaimErrorSkipsTenant(t *testing.T) {
	base := fmt.Sprintf("schedule-claim-%d-", time.Now().UnixNano())
	broken := probeTenant(t, base+"a", "005000000000061AAA", timed, taskStep)
	healthy := probeTenant(t, base+"b", "005000000000062AAA", timed, taskStep)
	// The broken tenant's schedule row can't be written: every claim fails.
	broken.schedule("Daily", broken.now, "", fixedStep)
	broken.sql("UPDATE sc_catalog.flow_versions SET deployed_by=repeat('x',30) WHERE tenant_id=$1 AND trigger_type='Scheduled'")
	healthy.seed("next")
	w := healthy.w
	w.TenantScope = base
	did, err := w.RunOnce(t.Context())
	if !did || err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatal(did, err)
	}
	healthy.tasks(1, "next")
	healthy.count("", 0)
}

func TestSchedulerReleaseFailsAfterMaxReclaims(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.seed("one")
	f.sql("UPDATE sc_flow.scheduled_items SET reclaims=$2 WHERE tenant_id=$1", MaxReclaims)
	f.w.Records = withinFunc(func(context.Context, string, string, func(*records.Tx) error) error {
		return errors.New("storage failed")
	})
	if did, err := f.w.RunOnce(t.Context()); !did || err == nil {
		t.Fatal(did, err)
	}
	f.count("failed", 1)
	if msg := f.lastError("state='failed' AND lease_owner IS NULL"); !strings.Contains(msg, "storage failed") {
		t.Fatal(msg)
	}
}

func TestScheduleInactiveDeployerAdvances(t *testing.T) {
	for _, freq := range []string{"Daily", "Once"} {
		t.Run(freq, func(t *testing.T) {
			f := probe(t, timed, taskStep)
			at := f.now.Add(time.Hour)
			f.schedule(freq, at, "", fixedStep)
			f.turn(false)
			id := f.pendingSchedule(at)
			f.sql("UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1 AND id=$2", f.user)
			f.now = at
			f.turn(true)
			if freq == "Once" {
				f.count("", 0)
			} else {
				f.pendingSchedule(at.AddDate(0, 0, 1))
				if msg := f.lastError("id=$2", id); !strings.Contains(msg, "deployer") {
					t.Fatal(msg)
				}
			}
			f.sql("UPDATE sc_setup.users SET is_active=true WHERE tenant_id=$1 AND id=$2", f.user)
			f.tasks(0, "")
		})
	}
}

func TestScheduleFailedRowAdvances(t *testing.T) {
	f := probe(t, timed, taskStep)
	at := f.now.Add(time.Hour)
	f.schedule("Daily", at, "", fixedStep)
	f.turn(false)
	id := f.pendingSchedule(at)
	f.sql("UPDATE sc_flow.scheduled_items SET state='failed',reclaims=11,last_error='Maximum lease reclaims exceeded' WHERE tenant_id=$1")
	f.now = at.Add(time.Minute)
	f.turn(false)
	if f.pendingSchedule(at.AddDate(0, 0, 1)) != id {
		t.Fatal("failed row replaced instead of advanced")
	}
	if msg := f.lastError("id=$2", id); msg != "Maximum lease reclaims exceeded" {
		t.Fatal(msg)
	}
	f.count("", 1)
}

func TestSchedulerPruneErrorNamesTenant(t *testing.T) {
	f := probe(t, timed, taskStep)
	cfg := f.w.Pool.Config()
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	must(t, err)
	defer pool.Close()
	f.w.Pool = pool
	_, err = f.w.RunOnce(t.Context())
	if err == nil || !strings.Contains(err.Error(), "prune flow failures for tenant "+f.tenant) {
		t.Fatal(err)
	}
}
