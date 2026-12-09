package bulk

import (
	"errors"
	"testing"
	"time"
)

// takeover is a renew for worker A's run that, on its first call, lets A's
// lease expire and has worker B reclaim the job, then reports success: A
// does not notice, as when its last renew raced the expiry.
func takeover(t *testing.T, f fixture, clock *testClock, b *Worker, claimed **Job) func() error {
	return func() error {
		if *claimed != nil {
			return nil
		}
		clock.advance(DefaultLease + time.Second)
		j, e := b.claim(f.ctx)
		if e != nil || j == nil {
			t.Fatalf("B's reclaim: %+v %v", j, e)
		}
		*claimed = j
		return nil
	}
}

// Worker A's lease expires and B reclaims the job: A's next chunk commit
// fails without writing, and so does A's renew.
func TestLeaseFencingIngest(t *testing.T) {
	f := setupIngest(t)
	clock := useClock(f.fixture)
	f.svc.ChunkSize = 2
	f.job(JobSpec{Operation: "insert"}, "Name\nK1\nK2\nK3\nK4\nK5\nK6\n")
	a, b := f.worker("A"), f.worker("B")
	ja, e := a.claim(f.ctx)
	if e != nil || ja == nil {
		t.Fatalf("A's claim: %+v %v", ja, e)
	}
	var jb *Job
	if e = f.svc.ProcessIngest(f.ctx, ja, takeover(t, f.fixture, clock, b, &jb)); !errors.Is(e, errLeaseLost) {
		t.Fatalf("A's run: %v, want errLeaseLost", e)
	}
	got := f.raw(ja.ID)
	if got.State != StateInProgress || got.ClaimedBy != jb.ClaimedBy || got.Reclaims != 1 || got.RecordsProcessed != 2 || f.rowCount(ja.ID) != 2 {
		t.Fatalf("after A: %s by %q reclaims %d processed %d (%d outcomes)", got.State, got.ClaimedBy, got.Reclaims, got.RecordsProcessed, f.rowCount(ja.ID))
	}
	if n := len(f.rec.calls("create")); n != 2 {
		t.Fatalf("%d creates committed, want A's first chunk only", n)
	}
	if e = a.renew(f.ctx, ja); !errors.Is(e, errLeaseLost) {
		t.Fatalf("A's renew: %v", e)
	}
	if e = b.process(f.ctx, jb); e != nil {
		t.Fatal(e)
	}
	if got = f.raw(ja.ID); got.State != StateJobComplete || got.RecordsProcessed != 6 || len(f.rec.calls("create")) != 6 {
		t.Fatalf("after B: %s processed %d creates %d", got.State, got.RecordsProcessed, len(f.rec.calls("create")))
	}
}

// The same for a query job: A's next page flush fails without writing.
func TestLeaseFencingQuery(t *testing.T) {
	f := setupQuery(t, 10)
	clock := useClock(f.fixture)
	f.svc.QueryPageRows = 3
	j, e := f.svc.Create(f.ctx, f.a, JobSpec{Kind: KindQuery, Operation: "query", Query: "SELECT Id, Name FROM Account"})
	if e != nil {
		t.Fatal(e)
	}
	a, b := f.worker("A"), f.worker("B")
	ja, e := a.claim(f.ctx)
	if e != nil || ja == nil || ja.ID != j.ID {
		t.Fatalf("A's claim: %+v %v", ja, e)
	}
	var jb *Job
	if e = f.svc.ProcessQuery(f.ctx, ja, takeover(t, f.fixture, clock, b, &jb)); !errors.Is(e, errLeaseLost) {
		t.Fatalf("A's run: %v, want errLeaseLost", e)
	}
	var chunks int
	if e = f.owner.QueryRow(f.ctx, "SELECT count(*) FROM sc_bulk.files WHERE tenant_id=$1 AND job_id=$2", f.tenant, j.ID).Scan(&chunks); e != nil {
		t.Fatal(e)
	}
	got := f.raw(j.ID)
	if got.State != StateInProgress || got.ClaimedBy != jb.ClaimedBy || got.RecordsProcessed != 3 || chunks != 1 {
		t.Fatalf("after A: %s by %q processed %d, %d chunks", got.State, got.ClaimedBy, got.RecordsProcessed, chunks)
	}
	if e = b.process(f.ctx, jb); e != nil {
		t.Fatal(e)
	}
	if got = f.raw(j.ID); got.State != StateJobComplete || got.RecordsProcessed != 10 {
		t.Fatalf("after B: %s processed %d", got.State, got.RecordsProcessed)
	}
}

// Two workers with the same name (containers sharing a hostname and pid):
// the claim token, not the name, fences the run.
func TestLeaseFencingSameName(t *testing.T) {
	f := setupIngest(t)
	clock := useClock(f.fixture)
	f.svc.ChunkSize = 2
	f.job(JobSpec{Operation: "insert"}, "Name\nK1\nK2\nK3\nK4\n")
	a, b := f.worker("host:1:0"), f.worker("host:1:0")
	ja, e := a.claim(f.ctx)
	if e != nil || ja == nil {
		t.Fatalf("A's claim: %+v %v", ja, e)
	}
	var jb *Job
	if e = f.svc.ProcessIngest(f.ctx, ja, takeover(t, f.fixture, clock, b, &jb)); !errors.Is(e, errLeaseLost) {
		t.Fatalf("A's run: %v, want errLeaseLost", e)
	}
	if jb.ClaimedBy == ja.ClaimedBy {
		t.Fatalf("both claims wrote %q", ja.ClaimedBy)
	}
	got := f.raw(ja.ID)
	if got.ClaimedBy != jb.ClaimedBy || got.RecordsProcessed != 2 || f.rowCount(ja.ID) != 2 || len(f.rec.calls("create")) != 2 {
		t.Fatalf("after A: by %q processed %d (%d outcomes), %d creates", got.ClaimedBy, got.RecordsProcessed, f.rowCount(ja.ID), len(f.rec.calls("create")))
	}
	if e = a.renew(f.ctx, ja); !errors.Is(e, errLeaseLost) {
		t.Fatalf("A's renew: %v", e)
	}
	if e = a.giveBack(f.ctx, ja); e != nil {
		t.Fatal(e)
	}
	if got = f.raw(ja.ID); got.ClaimedBy != jb.ClaimedBy {
		t.Fatalf("A's give-back dropped B's claim: %q", got.ClaimedBy)
	}
}
