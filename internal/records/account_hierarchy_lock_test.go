package records

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// The account hierarchy's lock order (review of #81). A child insert locks no
// ancestor row; a delete and an undelete take the hierarchy lock before any
// Account row, as a reparent does. The race tests hold the other side's locks
// on their own transaction, wait until the call under test is blocked, then
// ask for the row that would close a wait cycle. With the old order Postgres
// reports a deadlock (40P01); with the new one both finish.

// hierarchyLockTx opens a transaction in b's tenant for the test's side of
// the race.
func hierarchyLockTx(b *binDB) pgx.Tx {
	b.t.Helper()
	tx, err := b.pool.Begin(b.ctx)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	if _, err = tx.Exec(b.ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", b.p.Tenant); err != nil {
		b.t.Fatal(err)
	}
	return tx
}

// waitForLockWait returns once a session of this database waits on a lock,
// or fails after a deadline that only a hang reaches.
func waitForLockWait(b *binDB, done <-chan error) {
	b.t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			b.t.Fatalf("call finished before it waited: %v", err)
		default:
		}
		var n int
		if err := b.pool.QueryRow(b.ctx, "SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'").Scan(&n); err != nil {
			b.t.Fatal(err)
		}
		if n > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	b.t.Fatal("the call never waited on a lock")
}

func finished(b *binDB, done <-chan error) {
	b.t.Helper()
	select {
	case err := <-done:
		if err != nil {
			b.t.Fatal(err)
		}
	case <-time.After(60 * time.Second):
		b.t.Fatal("the call did not finish")
	}
}

// A child insert under C (C's parent is P) locks no ancestor row: a delete
// of P must be able to lock P and update C (ON DELETE SET NULL) while the
// insert is still open. NOWAIT fails at once if the insert holds either.
func TestAccountChildCreateLocksNoAncestor(t *testing.T) {
	b := newBinDB(t)
	parent := b.create("Account", map[string]any{"Name": "Lock P"})
	child := b.create("Account", map[string]any{"Name": "Lock C", "ParentId": parent})

	insert := hierarchyLockTx(b)
	if _, err := create(b.ctx, insert, b.p, "Account", map[string]any{"Name": "Lock G", "ParentId": child}); err != nil {
		t.Fatal(err)
	}
	other := hierarchyLockTx(b)
	if _, err := other.Exec(b.ctx, "SELECT id FROM public.accounts WHERE tenant_id=$1 AND id=$2 FOR UPDATE NOWAIT", b.p.Tenant, parent); err != nil {
		t.Fatal("the insert locked the grandparent:", err)
	}
	if _, err := other.Exec(b.ctx, "SELECT id FROM public.accounts WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE NOWAIT", b.p.Tenant, child); err != nil {
		t.Fatal("the insert locked the parent beyond its key:", err)
	}
}

// A reparent of C holds the exclusive hierarchy lock and C's row, then asks
// for P's row as an ancestor. Deleting P (C's parent) meanwhile must not hold
// P while its ON DELETE SET NULL waits for C.
func TestAccountDeleteWhileReparent(t *testing.T) {
	b := newBinDB(t)
	parent := b.create("Account", map[string]any{"Name": "Lock P"})
	child := b.create("Account", map[string]any{"Name": "Lock C", "ParentId": parent})

	reparent := hierarchyLockTx(b)
	if _, err := reparent.Exec(b.ctx, accountTree.lockSQL("pg_advisory_xact_lock"), b.p.Tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := reparent.Exec(b.ctx, "SELECT id FROM public.accounts WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", b.p.Tenant, child); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- b.remove("Account", parent) }()
	waitForLockWait(b, done)
	if _, err := reparent.Exec(b.ctx, "SELECT id FROM public.accounts WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", b.p.Tenant, parent); err != nil {
		t.Fatal("reparent:", err)
	}
	if err := reparent.Commit(b.ctx); err != nil {
		t.Fatal(err)
	}
	finished(b, done)
	var n int
	if err := b.pool.QueryRow(b.ctx, "SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND id=$2", b.p.Tenant, parent).Scan(&n); err != nil || n != 0 {
		t.Fatalf("parent still live: %d %v", n, err)
	}
}

// A reparent holds the exclusive hierarchy lock, then asks for C's row as an
// ancestor. Undeleting C's old parent meanwhile must not set C's ParentId
// back before it has the hierarchy lock.
func TestAccountUndeleteWhileReparent(t *testing.T) {
	b := newBinDB(t)
	parent := b.create("Account", map[string]any{"Name": "Lock A"})
	child := b.create("Account", map[string]any{"Name": "Lock C", "ParentId": parent})
	b.mustRemove("Account", parent)

	reparent := hierarchyLockTx(b)
	if _, err := reparent.Exec(b.ctx, accountTree.lockSQL("pg_advisory_xact_lock"), b.p.Tenant); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- b.binTx(b.p, func(t *Tx) error {
			out, err := t.Undelete(b.ctx, []string{parent})
			if err == nil && !out[0].Success {
				err = out[0].Err
			}
			return err
		})
	}()
	waitForLockWait(b, done)
	if _, err := reparent.Exec(b.ctx, "SELECT id FROM public.accounts WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", b.p.Tenant, child); err != nil {
		t.Fatal("reparent:", err)
	}
	if err := reparent.Commit(b.ctx); err != nil {
		t.Fatal(err)
	}
	finished(b, done)
	var got *string
	if err := b.pool.QueryRow(b.ctx, "SELECT parent_id FROM public.accounts WHERE tenant_id=$1 AND id=$2", b.p.Tenant, child).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got == nil || *got != parent {
		t.Fatalf("child's parent %v, want %s", got, parent)
	}
}
