package bulk

import (
	"context"
	"testing"
	"time"
)

// beatRig runs one job on a worker whose heartbeat ticks on cue. hold runs
// once inside the run: in the header's Describe, a stretch with no chunk
// boundary and no job row lock (like the upload's first pass), or, with
// inChunk, in the first record operation, while the chunk holds the job
// row.
type beatRig struct {
	f       ingestFixture
	w       *Worker
	beats   chan time.Time
	results chan error
	entered chan struct{}
	done    chan error
}

func startBeatRig(t *testing.T, inChunk bool, hold func(ctx context.Context) error) (beatRig, *testClock, Job) {
	f := setupIngest(t)
	clock := useClock(f.fixture)
	j := f.job(JobSpec{Operation: "insert"}, "Name\nH1\n")
	r := beatRig{f: f, beats: make(chan time.Time), results: make(chan error, 4), entered: make(chan struct{}), done: make(chan error, 1)}
	first := true
	once := func(ctx context.Context) error {
		if !first {
			return nil
		}
		first = false
		close(r.entered)
		return hold(ctx)
	}
	if inChunk {
		f.rec.fail = func(ctx context.Context, _ string) error { return once(ctx) }
	} else {
		f.rec.describe = once
	}
	r.w = f.worker("hb")
	r.w.beats, r.w.onBeat = r.beats, func(e error) { r.results <- e }
	// A failing test stops the worker, so the pool can close.
	stop, cancel := context.WithCancel(f.ctx)
	t.Cleanup(cancel)
	go func() { _, e := r.w.RunOnce(stop); r.done <- e }()
	r.wait(t, r.entered, "the job to start")
	return r, clock, j
}

func (r beatRig) wait(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func (r beatRig) beat(t *testing.T) error {
	t.Helper()
	select {
	case r.beats <- time.Time{}:
	case <-time.After(10 * time.Second):
		t.Fatal("the heartbeat is not listening")
	}
	select {
	case e := <-r.results:
		return e
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the renewal")
		return nil
	}
}

func (r beatRig) finish(t *testing.T) error {
	t.Helper()
	select {
	case e := <-r.done:
		return e
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the run to end")
		return nil
	}
}

// The heartbeat renews the lease while the run is between chunk boundaries.
func TestWorkerHeartbeatRenewsLease(t *testing.T) {
	resume := make(chan struct{})
	r, clock, j := startBeatRig(t, false, func(ctx context.Context) error { return waitFor(ctx, resume) })
	clock.advance(time.Minute)
	if e := r.beat(t); e != nil {
		close(resume)
		t.Fatal(e)
	}
	got := r.f.raw(j.ID)
	close(resume)
	if want := clock.now().Add(DefaultLease); got.LeaseUntil == nil || !got.LeaseUntil.Equal(want) {
		t.Fatalf("lease until %v, want %v", got.LeaseUntil, want)
	}
	if e := r.finish(t); e != nil {
		t.Fatal(e)
	}
	if got = r.f.raw(j.ID); got.State != StateJobComplete {
		t.Fatalf("job %s %q", got.State, got.ErrorMessage)
	}
}

// A renewal that finds the job claimed by another worker cancels the run,
// which then writes nothing.
func TestWorkerHeartbeatLostLeaseCancelsRun(t *testing.T) {
	r, _, j := startBeatRig(t, false, func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	if _, e := r.f.owner.Exec(r.f.ctx, "UPDATE sc_bulk.jobs SET claimed_by='another:worker' WHERE id=$1", j.ID); e != nil {
		t.Fatal(e)
	}
	if e := r.beat(t); e != errLeaseLost {
		t.Fatalf("renewal: %v", e)
	}
	if e := r.finish(t); e != nil {
		t.Fatalf("a lost lease is not an error: %v", e)
	}
	if got := r.f.raw(j.ID); got.State != StateInProgress || got.ClaimedBy != "another:worker" || r.f.rowCount(j.ID) != 0 {
		t.Fatalf("job %s by %s, %d rows", got.State, got.ClaimedBy, r.f.rowCount(j.ID))
	}
}

// While a chunk holds the job row the beat does not wait for it: it renews
// nothing and the chunk's own renewal follows.
func TestWorkerHeartbeatSkipsHeldRow(t *testing.T) {
	resume := make(chan struct{})
	r, clock, j := startBeatRig(t, true, func(ctx context.Context) error { return waitFor(ctx, resume) })
	before := r.f.raw(j.ID).LeaseUntil
	clock.advance(time.Minute)
	e := r.beat(t)
	after := r.f.raw(j.ID).LeaseUntil
	close(resume)
	if e != nil || before == nil || after == nil || !after.Equal(*before) {
		t.Fatalf("beat %v: lease %v -> %v", e, before, after)
	}
	if e = r.finish(t); e != nil {
		t.Fatal(e)
	}
}

// waitFor holds a run until resume closes or the run is cancelled.
func waitFor(ctx context.Context, resume <-chan struct{}) error {
	select {
	case <-resume:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// The run rewrites *j while a beat runs; the beat reads only its own copy
// (run under -race). beforeBeat lets the run go on as the beat starts, with
// nothing ordering the two.
func TestWorkerHeartbeatOverlapsJobWrites(t *testing.T) {
	resume := make(chan struct{})
	f := setupIngest(t)
	useClock(f.fixture)
	j := f.job(JobSpec{Operation: "insert"}, "Name\nH1\n")
	entered := make(chan struct{})
	first := true
	f.rec.describe = func(ctx context.Context) error {
		if !first {
			return nil
		}
		first = false
		close(entered)
		return waitFor(ctx, resume)
	}
	w := f.worker("hb")
	beats, results := make(chan time.Time), make(chan error, 4)
	w.beats, w.onBeat = beats, func(e error) { results <- e }
	w.beforeBeat = func() { close(resume) }
	stop, cancel := context.WithCancel(f.ctx)
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { _, e := w.RunOnce(stop); done <- e }()
	r := beatRig{f: f, w: w, beats: beats, results: results, entered: entered, done: done}
	r.wait(t, entered, "the job to start")
	if e := r.beat(t); e != nil {
		t.Fatal(e)
	}
	if e := r.finish(t); e != nil {
		t.Fatal(e)
	}
	if got := f.raw(j.ID); got.State != StateJobComplete {
		t.Fatalf("job %s %q", got.State, got.ErrorMessage)
	}
}

// A panic in the heartbeat is recovered: the run is cancelled and the
// worker returns an error instead of crashing.
func TestWorkerHeartbeatPanicCancelsRun(t *testing.T) {
	r, _, j := startBeatRig(t, false, func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	r.w.beforeBeat = func() { panic("heartbeat fault") }
	select {
	case r.beats <- time.Time{}:
	case <-time.After(10 * time.Second):
		t.Fatal("the heartbeat is not listening")
	}
	if e := r.finish(t); e == nil {
		t.Fatal("a cancelled run reported no error")
	}
	if got := r.f.raw(j.ID); got.State != StateInProgress || r.f.rowCount(j.ID) != 0 {
		t.Fatalf("job %s, %d rows", got.State, r.f.rowCount(j.ID))
	}
}
