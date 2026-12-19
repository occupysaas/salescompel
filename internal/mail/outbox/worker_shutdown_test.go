package outbox

import (
	"context"
	"testing"
	"time"

	"salescompel/internal/mail"
)

// setFor changes a package variable until the test ends.
func setFor[T any](t *testing.T, p *T, v T) {
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

// runUntilDone runs one RunOnce and fails the test only if it hangs.
func runUntilDone(t *testing.T, ctx context.Context, w *Worker, during func()) error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := w.RunOnce(ctx)
		done <- err
	}()
	during()
	select {
	case err := <-done:
		return err
	case <-time.After(30 * time.Second):
		t.Fatal("the worker hangs after shutdown")
		return nil
	}
}

// A mark that is already hanging when shutdown begins ends at the shutdown
// limit, not at its own.
func TestOutboxShutdownCancelsHangingMark(t *testing.T) {
	setFor(t, &markLimit, time.Hour)
	setFor(t, &shutdownMark, time.Millisecond)
	setFor(t, &markPause, time.Hour)
	f := newFixture(t)
	tenant := f.tenant("a")
	id := f.insert(tenant, row{messageID: "<hang@x>"})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	tx, err := f.admin.Begin(t.Context())
	must(t, err)
	defer tx.Rollback(context.Background())
	var pid int
	must(t, tx.QueryRow(t.Context(), "SELECT pg_backend_pid()").Scan(&pid))
	locked := make(chan error, 1)
	f.sender.hook = func(context.Context, mail.Message) {
		_, err := tx.Exec(context.Background(), "SELECT 1 FROM sc_flow.email_outbox WHERE tenant_id=$1 AND id=$2 FOR UPDATE", tenant, id)
		locked <- err
	}
	err = runUntilDone(t, ctx, f.worker("w"), func() {
		must(t, <-locked)
		for waiting := false; !waiting; { // the mark hangs on the row's lock
			must(t, f.admin.QueryRow(t.Context(), "SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))", pid).Scan(&waiting))
		}
		cancel()
	})
	if err == nil {
		t.Fatal("an outcome that was not recorded reported no error")
	}
	must(t, tx.Rollback(context.Background()))
	if s := f.get(tenant, id); s.State != "sending" {
		t.Fatalf("row %+v", s)
	}
}

// Shutdown wakes the pause between tries, so the outcome is tried again at once.
func TestOutboxShutdownWakesMarkPause(t *testing.T) {
	setFor(t, &markLimit, time.Hour)
	setFor(t, &shutdownMark, time.Hour)
	setFor(t, &markPause, time.Hour)
	f := newFixture(t)
	tenant := f.tenant("a")
	id := f.insert(tenant, row{messageID: "<wake@x>"})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f.sender.hook = func(context.Context, mail.Message) { f.failUpdates(tenant, 1); cancel() }
	if err := runUntilDone(t, ctx, f.worker("w"), func() {}); err != nil {
		t.Fatal(err)
	}
	if s := f.get(tenant, id); s.State != "sent" {
		t.Fatalf("row %+v", s)
	}
}
