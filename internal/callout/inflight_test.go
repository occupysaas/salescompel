// Tests of the process-wide in-flight limit (Review Focus 4) with an
// injected clock and timer, of Budget.Left, and of the deadline the
// credential read gets. No database, no sleeps: a waiting callout is seen
// through the timer it asks for.
package callout

import (
	"context"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"
)

// fakeTimer hands out one channel per wait and reports each wait's length.
type fakeTimer struct {
	asked chan time.Duration
	fire  chan time.Time
}

func newFakeTimer() *fakeTimer {
	return &fakeTimer{asked: make(chan time.Duration, 4), fire: make(chan time.Time, 1)}
}

func (f *fakeTimer) After(d time.Duration) <-chan time.Time {
	f.asked <- d
	return f.fire
}

func (f *fakeTimer) waited(t *testing.T) time.Duration {
	t.Helper()
	select {
	case d := <-f.asked:
		return d
	case <-time.After(10 * time.Second):
		t.Fatal("the callout did not wait for a slot")
		return 0
	}
}

func TestInFlightLimit(t *testing.T) {
	t.Parallel()
	hold, arrived := make(chan struct{}), make(chan struct{}, 1)
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(hold) }) })
	srv := startServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hold" {
			arrived <- struct{}{}
			<-hold
		}
		io.WriteString(w, "ok")
	}), true)
	c := testClient(t, "127.0.0.1/32", srv)
	c.Limits.InFlight = 2
	clock := &fakeClock{now: time.Unix(1_000_000_000, 0)}
	timer := newFakeTimer()
	c.Now, c.After = clock.Now, timer.After

	first, err := get(t, c, "t1", srv.URL, nil)
	if err != nil {
		t.Fatalf("first: %s", kindOf(err))
	}
	second, err := get(t, c, "t2", srv.URL, nil)
	if err != nil {
		t.Fatalf("second: %s", kindOf(err))
	}
	if n := len(c.inFlight()); n != 2 {
		t.Fatalf("in flight after two unreleased answers = %d, want 2", n)
	}

	// The third waits its whole deadline on the timer, then fails.
	conns := srv.conns.Load()
	third := make(chan error, 1)
	go func() { _, err := get(t, c, "t3", srv.URL, nil); third <- err }()
	if d := timer.waited(t); d != c.Limits.DefaultTimeout {
		t.Errorf("waited %v, want the callout's timeout %v", d, c.Limits.DefaultTimeout)
	}
	timer.fire <- clock.Now()
	if err := <-third; kindOf(err) != KindLimit {
		t.Errorf("third: got %s, want limit", kindOf(err))
	}
	if srv.conns.Load() != conns {
		t.Error("a callout without a slot reached the network")
	}

	// The fourth waits, 4 s pass, a slot is released: it runs with the 6 s
	// left of its deadline, which its budget reserves while it runs.
	b := NewBudget()
	fourth := make(chan *Response, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/hold", nil)
		resp, err := sendReq(t, c, "t4", req, 0, b)
		if err != nil {
			t.Errorf("fourth: %s", kindOf(err))
		}
		fourth <- resp
	}()
	timer.waited(t)
	clock.advance(4 * time.Second)
	first.Release()
	select {
	case <-arrived:
	case <-time.After(10 * time.Second):
		t.Fatal("the fourth did not run after a release")
	}
	if left := b.Left(c.Limits); left != c.Limits.TotalTime-6*time.Second {
		t.Errorf("reserved %v, want the 6s left of the deadline", c.Limits.TotalTime-left)
	}
	once.Do(func() { close(hold) })
	resp := <-fourth

	// Each answer keeps its slot until released; Release is idempotent and
	// safe on nil.
	first.Release()
	if n := len(c.inFlight()); n != 2 {
		t.Errorf("in flight after a second Release of the first = %d, want 2", n)
	}
	second.Release()
	resp.Release()
	resp.Release()
	var none *Response
	none.Release()
	if n := len(c.inFlight()); n != 0 {
		t.Errorf("in flight after all releases = %d, want 0", n)
	}
}

func TestInFlightReleasedInside(t *testing.T) {
	t.Parallel()
	ts := startTokenServer(t, map[string]string{clientSecret: "A"})
	api := startEcho(t)
	api.setStatus(func(n int) int {
		if n == 1 {
			return http.StatusUnauthorized
		}
		return http.StatusOK
	})
	src := newSource("t1", oauthCred(api.URL, ts, "/token", variantBody, clientSecret))
	r := newRuntime(t, src, api.testServer, ts.testServer)
	r.Client.Limits.InFlight = 1
	// A slot never released would make the next exchange wait; fail it at once.
	r.Client.After = func(time.Duration) <-chan time.Time {
		ch := make(chan time.Time, 1)
		ch <- time.Time{}
		return ch
	}
	resp, err := doCall(t, r, Call{})
	if err != nil {
		t.Fatalf("callout: %s", kindOf(err))
	}
	if hits, _ := ts.counts(); resp.Status != http.StatusOK || api.hits() != 2 || hits != 2 {
		t.Errorf("status %d, %d callouts, %d tokens; want 200, 2, 2", resp.Status, api.hits(), hits)
	}
	if n := len(r.Client.inFlight()); n != 1 {
		t.Errorf("in flight before the caller's Release = %d, want 1", n)
	}
	resp.Release()
	if n := len(r.Client.inFlight()); n != 0 {
		t.Errorf("in flight after the caller's Release = %d, want 0", n)
	}
}

func TestBudgetLeft(t *testing.T) {
	t.Parallel()
	l := DefaultLimits()
	b := NewBudget()
	if got := b.Left(l); got != l.TotalTime {
		t.Errorf("fresh: %v, want %v", got, l.TotalTime)
	}
	reserved, ok := b.start(l, 30*time.Second)
	if !ok || b.Left(l) != l.TotalTime-30*time.Second {
		t.Errorf("while running: %v, want %v", b.Left(l), l.TotalTime-30*time.Second)
	}
	b.finish(reserved, 10*time.Second)
	if got := b.Left(l); got != l.TotalTime-10*time.Second {
		t.Errorf("partly used: %v, want %v", got, l.TotalTime-10*time.Second)
	}
	b.start(l, l.MaxTimeout)
	if got := b.Left(l); got != 0 {
		t.Errorf("spent: %v, want 0", got)
	}
	short := l
	short.TotalTime = time.Second
	if got := b.Left(short); got != 0 {
		t.Errorf("used beyond the total: %v, want 0", got)
	}
}

// deadlineSource records the deadline of the context Load gets.
type deadlineSource struct {
	*fakeSource
	mu       sync.Mutex
	deadline time.Time
	has      bool
}

func (d *deadlineSource) Load(ctx context.Context, tenant, user, credential string) (*Loaded, error) {
	d.mu.Lock()
	d.deadline, d.has = ctx.Deadline()
	d.mu.Unlock()
	return d.fakeSource.Load(ctx, tenant, user, credential)
}

// blockingSource waits in Load until its context ends.
type blockingSource struct{}

func (blockingSource) Load(ctx context.Context, _, _, _ string) (*Loaded, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestLoadUsesDeadline(t *testing.T) {
	t.Parallel()
	api := startEcho(t)
	src := &deadlineSource{fakeSource: newSource("t1", legacyPassword(api.URL, "svc", secretMarker))}
	r := newRuntime(t, src, api.testServer)
	const timeout = 5 * time.Second
	start := time.Now()
	resp, err := r.Do(context.Background(), Call{Tenant: "t1", User: testUser, Credential: "Api", Timeout: timeout})
	end := time.Now()
	if err != nil {
		t.Fatalf("callout: %s", kindOf(err))
	}
	resp.Release()
	src.mu.Lock()
	has, deadline := src.has, src.deadline
	src.mu.Unlock()
	// Do sets the deadline between start and end, so it lies within these
	// bounds however slowly the machine runs.
	if !has || deadline.Before(start.Add(timeout)) || deadline.After(end.Add(timeout)) {
		t.Errorf("Load's context: deadline set %v, %v after the start; want the %v timeout", has, deadline.Sub(start), timeout)
	}

	// A read that outlasts the deadline fails as a timeout, not as the
	// credential's configuration, and sends nothing.
	blocked := newRuntime(t, blockingSource{}, api.testServer)
	if _, err := blocked.Do(context.Background(), Call{Tenant: "t1", User: testUser, Credential: "Api", Timeout: 50 * time.Millisecond}); kindOf(err) != KindTimeout {
		t.Errorf("slow read: got %s, want timeout", kindOf(err))
	}
	gone, cancel := context.WithCancel(context.Background())
	go func() {
		// Cancelled while Load waits: reported as Exchange reports it.
		cancel()
	}()
	if _, err := blocked.Do(gone, Call{Tenant: "t1", User: testUser, Credential: "Api", Timeout: 10 * time.Second}); kindOf(err) != KindTransport {
		t.Errorf("cancelled read: got %s, want transport", kindOf(err))
	}
	if api.hits() != 1 {
		t.Errorf("%d requests, want only the first callout's", api.hits())
	}
}
