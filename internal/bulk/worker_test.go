package bulk

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// testClock is a fake clock tests move by hand.
type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// useClock gives f's service a movable clock, and scopes workers and
// housekeeping to tenants (f's own when none are given).
func useClock(f fixture, tenants ...string) *testClock {
	c := &testClock{t: time.Date(2026, 12, 9, 8, 25, 2, 0, time.UTC)}
	f.svc.Clock = c.now
	if len(tenants) == 0 {
		tenants = []string{f.tenant}
	}
	f.svc.tenantScope = tenants
	return c
}

func (f fixture) worker(name string) *Worker { return &Worker{Service: f.svc, Name: name} }

// raw reads a job row as the owner, without visibility rules.
func (f fixture) raw(id string) Job {
	f.t.Helper()
	j, e := scanJob(f.owner.QueryRow(f.ctx, "SELECT "+jobColumns+" FROM sc_bulk.jobs WHERE id=$1", id))
	if e != nil {
		f.t.Fatal(e)
	}
	return j
}

// closedJob creates, uploads and closes an ingest job as p.
func (f fixture) closedJob(p policy.Principal, body string) Job {
	f.t.Helper()
	j, e := f.svc.Create(f.ctx, p, JobSpec{Kind: KindIngest, Object: "Account", Operation: "insert"})
	if e != nil {
		f.t.Fatal(e)
	}
	f.upload(p, j.ID, body)
	if j, e = f.svc.SetState(f.ctx, p, KindIngest, j.ID, StateUploadComplete); e != nil {
		f.t.Fatal(e)
	}
	return j
}

func TestClaimSkipsLocked(t *testing.T) {
	f := setupIngest(t)
	useClock(f.fixture)
	f.job(JobSpec{Operation: "insert"}, "Name\nK1\n")
	f.job(JobSpec{Operation: "insert"}, "Name\nK2\n")
	var oldest string
	if e := f.owner.QueryRow(f.ctx, "SELECT id FROM sc_bulk.jobs WHERE tenant_id=$1 ORDER BY created_date,id LIMIT 1", f.tenant).Scan(&oldest); e != nil {
		t.Fatal(e)
	}
	// Another worker's claim transaction holds the oldest job's row.
	held, e := f.owner.Begin(f.ctx)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = held.Exec(f.ctx, "SELECT 1 FROM sc_bulk.jobs WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.tenant, oldest); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(f.ctx, 10*time.Second)
	defer cancel()
	second, e := f.worker("w2").claim(ctx)
	if e != nil || second == nil || second.ID == oldest {
		t.Fatalf("second worker claimed %+v, %v; want the other job", second, e)
	}
	if e = held.Rollback(f.ctx); e != nil {
		t.Fatal(e)
	}
	first, e := f.worker("w1").claim(ctx)
	if e != nil || first == nil || first.ID != oldest {
		t.Fatalf("first worker claimed %+v, %v; want %s", first, e, oldest)
	}
	for _, c := range []struct {
		id, by string
	}{{oldest, "w1"}, {second.ID, "w2"}} {
		if got := f.raw(c.id); !strings.HasPrefix(got.ClaimedBy, c.by+":") || got.LeaseUntil == nil || got.Reclaims != 0 {
			t.Fatalf("job %s claimed by %q lease %v reclaims %d", c.id, got.ClaimedBy, got.LeaseUntil, got.Reclaims)
		}
	}
	if ran, e := f.worker("w3").RunOnce(ctx); ran || e != nil {
		t.Fatalf("third worker ran %v, %v", ran, e)
	}
}

func TestTenantRotation(t *testing.T) {
	f := setupIngest(t)
	other := f.tenant + "_b" // sorts after f.tenant
	if _, e := f.owner.Exec(f.ctx, "INSERT INTO tenants(id) VALUES($1)", other); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { f.owner.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", other) })
	useClock(f.fixture, f.tenant, other)
	pb := f.a
	pb.Tenant = other
	var want []string
	for i := 0; i < 3; i++ {
		f.closedJob(f.a, "Name\nA\n")
	}
	bJob := f.closedJob(pb, "Name\nB\n")
	w := f.worker("w")
	var order []string
	for i := 0; i < 4; i++ {
		if ran, e := w.RunOnce(f.ctx); !ran || e != nil {
			t.Fatalf("run %d: %v, %v", i, ran, e)
		}
		order = append(order, w.last)
	}
	want = []string{f.tenant, other, f.tenant, f.tenant}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("tenant order %v, want %v", order, want)
		}
	}
	if got := f.raw(bJob.ID); got.State != StateJobComplete {
		t.Fatalf("tenant B's job is %s", got.State)
	}
}

func TestReclaimExpiredLease(t *testing.T) {
	f := setupIngest(t)
	clock := useClock(f.fixture)
	f.svc.ChunkSize = 3
	f.job(JobSpec{Operation: "insert"}, "Name\nK1\nK2\nK3\nK4\nK5\nK6\nK7\nK8\n")
	dead, e := f.worker("dead:1:0").claim(f.ctx)
	if e != nil || dead == nil {
		t.Fatalf("claim: %+v %v", dead, e)
	}
	// The first worker dies in its second chunk, keeping its lease.
	ctx, cancel := context.WithCancel(f.ctx)
	f.rec.fail = func(c context.Context, key string) error {
		if key == "K5" {
			cancel()
			return c.Err()
		}
		return nil
	}
	if e = f.svc.ProcessIngest(ctx, dead, nil); !errors.Is(e, context.Canceled) {
		t.Fatalf("first run: %v", e)
	}
	f.rec.fail = nil
	live := f.worker("live:1:0")
	if ran, e := live.RunOnce(f.ctx); ran || e != nil {
		t.Fatalf("claimed under a live lease: %v, %v", ran, e)
	}
	clock.advance(DefaultLease + time.Second)
	if ran, e := live.RunOnce(f.ctx); !ran || e != nil {
		t.Fatalf("reclaim: %v, %v", ran, e)
	}
	got := f.raw(dead.ID)
	if got.State != StateJobComplete || got.Reclaims != 1 || !strings.HasPrefix(got.ClaimedBy, "live:1:0:") || got.RecordsProcessed != 8 {
		t.Fatalf("job %s reclaims %d by %q processed %d", got.State, got.Reclaims, got.ClaimedBy, got.RecordsProcessed)
	}
	if n := len(f.rec.calls("create")); n != 8 {
		t.Fatalf("%d creates, want 8", n)
	}
}

func TestReclaimLimit(t *testing.T) {
	f := setupIngest(t)
	clock := useClock(f.fixture)
	j := f.job(JobSpec{Operation: "insert"}, "Name\nK1\n")
	if _, e := f.owner.Exec(f.ctx, "UPDATE sc_bulk.jobs SET reclaims=$2,claimed_by='dead',lease_until=$3 WHERE id=$1", j.ID, MaxReclaims, clock.now().Add(-time.Second)); e != nil {
		t.Fatal(e)
	}
	if ran, e := f.worker("w").RunOnce(f.ctx); !ran || e != nil {
		t.Fatalf("run: %v, %v", ran, e)
	}
	got := f.raw(j.ID)
	if got.State != StateFailed || got.ErrorMessage != msgRetryLimit || got.Reclaims != MaxReclaims+1 || got.FinishedDate == nil {
		t.Fatalf("job %s %q reclaims %d", got.State, got.ErrorMessage, got.Reclaims)
	}
	if n := len(f.rec.calls("")); n != 0 {
		t.Fatalf("%d record calls on a failed job", n)
	}
}

// A job whose chunks keep failing on a storage error (not a lock conflict)
// is reclaimed after each lease and fails past the limit.
func TestReclaimLimitAfterRepeatedFailures(t *testing.T) {
	f := setupIngest(t)
	clock := useClock(f.fixture)
	j := f.job(JobSpec{Operation: "insert"}, "Name\nK1\n")
	f.rec.fail = func(context.Context, string) error { return errors.New("storage unavailable") }
	w := f.worker("w")
	for i := 0; i <= MaxReclaims; i++ {
		if ran, e := w.RunOnce(f.ctx); !ran || e == nil {
			t.Fatalf("attempt %d: ran %v, err %v", i, ran, e)
		}
		clock.advance(DefaultLease + time.Second)
	}
	if ran, e := w.RunOnce(f.ctx); !ran || e != nil {
		t.Fatalf("last claim: %v, %v", ran, e)
	}
	got := f.raw(j.ID)
	if got.State != StateFailed || got.ErrorMessage != msgRetryLimit || got.Reclaims != MaxReclaims+1 || got.RecordsProcessed != 0 {
		t.Fatalf("job %s %q reclaims %d processed %d", got.State, got.ErrorMessage, got.Reclaims, got.RecordsProcessed)
	}
}

// inactiveRecords is the record service for a creator deactivated after
// the job was closed: the platform answers ErrInactiveCreator.
type inactiveRecords struct{ stubRecords }

func (inactiveRecords) Describe(context.Context, policy.Principal, string) (metadata.Object, error) {
	return metadata.Object{}, ErrInactiveCreator
}

func (inactiveRecords) Snapshot(context.Context, policy.Principal, func(RecordOps) error) error {
	return ErrInactiveCreator
}

func TestInactiveCreatorFails(t *testing.T) {
	f := setup(t)
	useClock(f)
	ingest := f.closedJob(f.a, "Name\nNever\n")
	query, e := f.svc.Create(f.ctx, f.a, JobSpec{Kind: KindQuery, Operation: "query", Query: "SELECT Id FROM Account"})
	if e != nil {
		t.Fatal(e)
	}
	f.svc.Records = inactiveRecords{} // the creator is deactivated now
	w := f.worker("w")
	for i := 0; i < 2; i++ {
		if ran, e := w.RunOnce(f.ctx); !ran || e != nil {
			t.Fatalf("run %d: %v, %v", i, ran, e)
		}
	}
	for _, id := range []string{ingest.ID, query.ID} {
		if got := f.raw(id); got.State != StateFailed || got.ErrorMessage != msgInactiveCreator || got.RecordsProcessed != 0 {
			t.Fatalf("job %s: %s %q processed %d", id, got.State, got.ErrorMessage, got.RecordsProcessed)
		}
	}
}

// Stopping a worker lets the chunk in flight commit, then gives the job
// back without counting a reclaim.
func TestWorkerStopFinishesChunk(t *testing.T) {
	f := setupIngest(t)
	useClock(f.fixture)
	f.svc.ChunkSize = 2
	j := f.job(JobSpec{Operation: "insert"}, "Name\nK1\nK2\nK3\nK4\n")
	ctx, cancel := context.WithCancel(f.ctx)
	f.rec.fail = func(context.Context, string) error {
		cancel() // the stop arrives during the first chunk
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- f.worker("w").Run(ctx) }()
	select {
	case e := <-done:
		if !errors.Is(e, context.Canceled) {
			t.Fatalf("Run: %v", e)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Run did not stop")
	}
	got := f.raw(j.ID)
	if got.State != StateInProgress || got.RecordsProcessed != 2 || f.rowCount(j.ID) != 2 || got.ClaimedBy != "" || got.LeaseUntil != nil {
		t.Fatalf("job %s processed %d (%d outcomes) claimed by %q lease %v", got.State, got.RecordsProcessed, f.rowCount(j.ID), got.ClaimedBy, got.LeaseUntil)
	}
	if ran, e := f.worker("next").RunOnce(f.ctx); !ran || e != nil {
		t.Fatal(ran, e)
	}
	if got = f.raw(j.ID); got.State != StateJobComplete || got.Reclaims != 0 || got.RecordsProcessed != 4 {
		t.Fatalf("job %s reclaims %d processed %d", got.State, got.Reclaims, got.RecordsProcessed)
	}
}
