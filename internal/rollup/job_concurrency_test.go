package rollup_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/rollup"
)

// wait returns the result on ch, failing the test after 30 seconds, a
// deadline only a hang reaches.
func wait(t *testing.T, what string, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(30 * time.Second):
		t.Fatalf("%s did not end within 30 seconds", what)
		return nil
	}
}

func TestRollupJobRunToEndBesideWorker(t *testing.T) {
	pool := jobDB(t)
	f := newJobTenant(t, pool, "beside", 5, defaultAmounts)
	count := f.rollup("Count__c", "count", "")
	holder, err := pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(context.Background())
	if _, err = holder.Exec(f.ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", f.tenant); err != nil {
		t.Fatal(err)
	}
	if _, err = holder.Exec(f.ctx, "SELECT id FROM sc_setup.rollup_jobs WHERE tenant_id=$1 AND field_id=$2 FOR UPDATE", f.tenant, count.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- rollup.RunToEnd(f.ctx, pool, f.tenant, count.ID) }()
	waitLock(t, pool)
	select {
	case err = <-done:
		t.Fatalf("RunToEnd returned while the job row was held: %v", err)
	default:
	}
	if err = holder.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	if err = wait(t, "RunToEnd", done); err != nil {
		t.Fatal(err)
	}
	if j := f.onlyJob(count); j.status != "Done" {
		t.Errorf("job %q, want Done", j.status)
	}
	f.check(count, 1, 5, f.count)
}

func TestRollupJobNoExclusiveCatalogLock(t *testing.T) {
	pool := jobDB(t)
	f := newJobTenant(t, pool, "sharedlock", 5, defaultAmounts)
	count := f.rollup("Count__c", "count", "")
	conn, err := pool.Acquire(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err = conn.Exec(f.ctx, "SELECT pg_advisory_lock_shared($1)", records.CatalogLock); err != nil {
		t.Fatal(err)
	}
	defer conn.Exec(context.Background(), "SELECT pg_advisory_unlock_shared($1)", records.CatalogLock)
	ctx, cancel := context.WithTimeout(f.ctx, 30*time.Second)
	defer cancel()
	if err = rollup.RunToEnd(ctx, pool, f.tenant, count.ID); err != nil {
		t.Fatal(err)
	}
	if j := f.onlyJob(count); j.status != "Done" {
		t.Errorf("job %q, want Done", j.status)
	}
	f.check(count, 1, 5, f.count)
}

func TestRollupJobWriterBesideBatch(t *testing.T) {
	pool := jobDB(t)
	f := newJobTenant(t, pool, "writer", 5, defaultAmounts)
	count := f.rollup("Count__c", "count", "")
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	free := func() { once.Do(func() { close(release) }) }
	defer free()
	defer rollup.SetAfterBatch(func() { close(entered); <-release })()
	batch := make(chan error, 1)
	go func() {
		ran, err := rollup.RunBatch(f.ctx, pool, f.tenant)
		if err == nil && !ran {
			err = errors.New("no batch ran")
		}
		batch <- err
	}()
	select {
	case <-entered:
	case err := <-batch:
		t.Fatalf("the batch ended before it saved its position: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("the batch did not reach its end within 30 seconds")
	}
	writer := make(chan error, 1)
	go func() { writer <- f.createDetail(f.ctx, 1) }()
	waitLock(t, pool)
	select {
	case err := <-writer:
		t.Fatalf("the detail write ended beside an open batch: %v", err)
	default:
	}
	free()
	if err := wait(t, "the batch", batch); err != nil {
		t.Fatal(err)
	}
	if err := wait(t, "the detail write", writer); err != nil {
		t.Fatal(err)
	}
	if want := "3"; f.value(count, 1) != want {
		t.Errorf("master 1 reads %q, want %q (its two details and the new one)", f.value(count, 1), want)
	}
}

// While RunToEnd waits for a job row, its holder closes that job and queues
// a newer one for the field. The waiting statement then finds no row, so
// RunToEnd looks again and runs the newer job instead of returning early.
func TestRollupJobRunToEndLooksAgain(t *testing.T) {
	pool := jobDB(t)
	f := newJobTenant(t, pool, "again", 5, defaultAmounts)
	count := f.rollup("Count__c", "count", "")
	holder, err := pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(context.Background())
	if _, err = holder.Exec(f.ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", f.tenant); err != nil {
		t.Fatal(err)
	}
	if _, err = holder.Exec(f.ctx, "SELECT id FROM sc_setup.rollup_jobs WHERE tenant_id=$1 AND field_id=$2 FOR UPDATE", f.tenant, count.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- rollup.RunToEnd(f.ctx, pool, f.tenant, count.ID) }()
	waitLock(t, pool)
	if _, err = holder.Exec(f.ctx, "UPDATE sc_setup.rollup_jobs SET status='Done' WHERE tenant_id=$1 AND field_id=$2", f.tenant, count.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = metadata.QueueRollupJobTx(f.ctx, holder, f.tenant, count); err != nil {
		t.Fatal(err)
	}
	if err = holder.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	if err = wait(t, "RunToEnd", done); err != nil {
		t.Fatal(err)
	}
	jobs := f.jobs(count)
	if len(jobs) != 2 || jobs[0].status != "Done" || jobs[0].lastID != nil || jobs[1].status != "Done" || jobs[1].lastID == nil {
		t.Fatalf("jobs %+v, want the closed one untouched and the newer one run", jobs)
	}
	f.check(count, 1, 5, f.count)
}
