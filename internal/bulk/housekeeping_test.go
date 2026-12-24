package bulk

import (
	"testing"
	"time"
)

func (f fixture) count(query string, args ...any) (n int) {
	f.t.Helper()
	if e := f.owner.QueryRow(f.ctx, query, args...).Scan(&n); e != nil {
		f.t.Fatal(e)
	}
	return n
}

// A 1.0 parent stays Open while its batches run, so the abort sweep must not
// take it for abandoned and drop its queued batches.
func TestHousekeepKeepsV1JobsWithUnfinishedBatches(t *testing.T) {
	f := setup(t)
	clock := useClock(f)
	j := f.createV1(V1JobSpec{Operation: "insert", Object: "Account", ContentType: "CSV", ConcurrencyMode: "Serial"})
	f.addV1(j.ID, "text/csv", "Name\nOne\n")
	held := f.addV1(j.ID, "text/csv", "Name\nTwo\n") // waits behind the first
	clock.advance(OpenExpiry + time.Minute)
	if c, e := f.svc.Housekeep(f.ctx, clock.now()); e != nil || c.Aborted != 0 {
		t.Fatalf("sweep of an active job: %+v %v", c, e)
	}
	if got := f.raw(j.ID); got.State != StateOpen {
		t.Fatalf("parent aborted: %s", got.State)
	}
	if got := f.raw(held.ID); got.State != StateUploadComplete {
		t.Fatalf("held batch: %s", got.State)
	}
	// A closed job waits for its batches too.
	if _, e := f.svc.UpdateV1(f.ctx, f.a, j.ID, "Closed"); e != nil {
		t.Fatal(e)
	}
	clock.advance(OpenExpiry + time.Minute)
	if c, e := f.svc.Housekeep(f.ctx, clock.now()); e != nil || c.Aborted != 0 {
		t.Fatalf("sweep of a closed job: %+v %v", c, e)
	}
	if got := f.raw(j.ID); got.State != StateOpen {
		t.Fatalf("closed parent aborted: %s", got.State)
	}
}

func TestHousekeep(t *testing.T) {
	f := setup(t)
	clock := useClock(f)
	t0 := clock.now()
	stale := f.ingest(f.a) // untouched since t0
	doneOld := f.ingest(f.a)
	f.upload(f.a, doneOld.ID, "Name\nOld\n")
	if _, e := f.svc.SetState(f.ctx, f.a, KindIngest, doneOld.ID, StateAborted); e != nil { // finished at t0
		t.Fatal(e)
	}
	if _, e := f.owner.Exec(f.ctx, `INSERT INTO sc_bulk.ingest_rows(tenant_id,job_id,row_no,outcome,line) VALUES($1,$2,1,'success','')`, f.tenant, doneOld.ID); e != nil {
		t.Fatal(e)
	}
	clock.advance(time.Hour + time.Minute)
	fresh := f.ingest(f.a) // 23 hours old at the first sweep
	clock.advance(24 * time.Hour)
	doneNew := f.ingest(f.a)
	if _, e := f.svc.SetState(f.ctx, f.a, KindIngest, doneNew.ID, StateAborted); e != nil { // finished at t0+25h1m
		t.Fatal(e)
	}

	// While another worker housekeeps (it holds the lock), a second call
	// does nothing.
	conn, e := f.owner.Acquire(f.ctx)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = conn.Exec(f.ctx, "SELECT pg_advisory_lock(hashtextextended('sc_bulk.housekeep',0))"); e != nil {
		t.Fatal(e)
	}
	first := t0.Add(OpenExpiry + time.Minute)
	if c, e := f.svc.Housekeep(f.ctx, first); e != nil || c != (HousekeepCounts{}) {
		t.Fatalf("concurrent housekeeping: %+v %v", c, e)
	}
	if got := f.raw(stale.ID); got.State != StateOpen {
		t.Fatalf("stale job %s while another worker held the lock", got.State)
	}
	if _, e = conn.Exec(f.ctx, "SELECT pg_advisory_unlock(hashtextextended('sc_bulk.housekeep',0))"); e != nil {
		t.Fatal(e)
	}
	conn.Release()

	if c, e := f.svc.Housekeep(f.ctx, first); e != nil || c != (HousekeepCounts{Aborted: 1}) {
		t.Fatalf("first sweep: %+v %v", c, e)
	}
	if got := f.raw(stale.ID); got.State != StateAborted || got.FinishedDate == nil || !got.FinishedDate.Equal(first) {
		t.Fatalf("job untouched 24h1m: %s finished %v", got.State, got.FinishedDate)
	}
	if got := f.raw(fresh.ID); got.State != StateOpen {
		t.Fatalf("job untouched 23h: %s", got.State)
	}

	// doneOld finished 7 days and a minute ago; doneNew 6 days ago.
	second := t0.Add(Retention + time.Minute)
	if c, e := f.svc.Housekeep(f.ctx, second); e != nil || c != (HousekeepCounts{Aborted: 1, Deleted: 1}) {
		t.Fatalf("second sweep: %+v %v", c, e)
	}
	for table, col := range map[string]string{"jobs": "id", "files": "job_id", "ingest_rows": "job_id", "job_events": "job_id"} {
		if n := f.count("SELECT count(*) FROM sc_bulk."+table+" WHERE tenant_id=$1 AND "+col+"=$2", f.tenant, doneOld.ID); n != 0 {
			t.Fatalf("%d %s rows left for the deleted job", n, table)
		}
	}
	if got := f.raw(doneNew.ID); got.State != StateAborted {
		t.Fatalf("job finished 6 days ago: %s", got.State)
	}
	if n := f.count("SELECT count(*) FROM sc_bulk.job_events WHERE tenant_id=$1 AND job_id=$2", f.tenant, doneNew.ID); n != 2 {
		t.Fatalf("kept job has %d events", n)
	}
}
