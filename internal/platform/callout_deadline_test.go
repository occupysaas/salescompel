package platform

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"
)

// fakeClock is a clock the test moves by hand.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) set(d time.Duration) {
	c.mu.Lock()
	c.t = time.Unix(1_000_000, 0).Add(d)
	c.mu.Unlock()
}

// deadlineAt0 is a calloutDeadline 15 s after the fake clock's start, with
// 120 s of extension, and its context.
func deadlineAt0(t *testing.T) (*fakeClock, *calloutDeadline, context.Context) {
	t.Helper()
	c := &fakeClock{}
	c.set(0)
	ctx, cancel := context.WithCancel(context.Background())
	d := newCalloutDeadline(c.now().Add(15*time.Second), 120*time.Second, c.now, cancel)
	t.Cleanup(d.stop)
	return c, d, ctx
}

// at moves the clock to s seconds and checks the deadline as its timer would.
func at(c *fakeClock, d *calloutDeadline, s float64) {
	c.set(time.Duration(s * float64(time.Second)))
	d.check()
}

func wantDone(t *testing.T, ctx context.Context, done bool, when string) {
	t.Helper()
	if (ctx.Err() != nil) != done {
		t.Fatalf("%s: done %v, want %v", when, ctx.Err() != nil, done)
	}
}

// TestCalloutRunDeadline: the run's own work keeps the request's 15 s; only
// time in callouts moves the deadline on, by at most 120 s in all.
func TestCalloutRunDeadline(t *testing.T) {
	t.Parallel()
	t.Run("no callout", func(t *testing.T) {
		t.Parallel()
		c, d, ctx := deadlineAt0(t)
		at(c, d, 14.9)
		wantDone(t, ctx, false, "14.9 s")
		at(c, d, 15)
		wantDone(t, ctx, true, "15 s")
	})
	t.Run("moved on by a callout's time", func(t *testing.T) {
		t.Parallel()
		c, d, ctx := deadlineAt0(t)
		at(c, d, 10)
		d.Begin()
		at(c, d, 60) // a callout of 50 s, past the 15 s
		wantDone(t, ctx, false, "in the callout")
		d.End()
		at(c, d, 64.9) // 10 s of work before, 4.9 s after
		wantDone(t, ctx, false, "64.9 s")
		at(c, d, 65)
		wantDone(t, ctx, true, "65 s")
	})
	t.Run("overlapping callouts count once", func(t *testing.T) {
		t.Parallel()
		c, d, ctx := deadlineAt0(t)
		at(c, d, 5)
		d.Begin()
		at(c, d, 10)
		d.Begin()
		at(c, d, 20)
		d.End()
		at(c, d, 40)
		d.End() // callouts ran from 5 s to 40 s: deadline 50 s
		at(c, d, 49.9)
		wantDone(t, ctx, false, "49.9 s")
		at(c, d, 50)
		wantDone(t, ctx, true, "50 s")
	})
	t.Run("at most 120 s in all", func(t *testing.T) {
		t.Parallel()
		c, d, ctx := deadlineAt0(t)
		d.Begin()
		at(c, d, 70)
		d.End() // deadline 85 s, 50 s of extension left
		d.Begin()
		at(c, d, 134.9)
		wantDone(t, ctx, false, "134.9 s, in a callout")
		at(c, d, 135)
		wantDone(t, ctx, true, "135 s, in a callout")
	})
	t.Run("an End without its Begin extends nothing", func(t *testing.T) {
		t.Parallel()
		c, d, ctx := deadlineAt0(t)
		d.End()
		at(c, d, 10)
		d.Begin()
		at(c, d, 20)
		d.End() // one callout of 10 s: deadline 25 s
		at(c, d, 24.9)
		wantDone(t, ctx, false, "24.9 s")
		at(c, d, 25)
		wantDone(t, ctx, true, "25 s")
	})
	t.Run("a callout after the deadline extends nothing", func(t *testing.T) {
		t.Parallel()
		c, d, ctx := deadlineAt0(t)
		c.set(16 * time.Second) // the timer hasn't fired yet
		d.Begin()
		wantDone(t, ctx, true, "callout begun at 16 s")
		d.End()
	})
}

// TestCalloutContext: the run's context outlives the request's bound but
// ends when the client goes away, and when its caller ends it.
func TestCalloutContext(t *testing.T) {
	t.Parallel()
	bounded := func() (context.CancelFunc, context.Context, context.CancelFunc) {
		client, leave := context.WithCancel(context.Background())
		bound, end := context.WithTimeout(context.WithValue(client, clientKey{}, client), requestBound)
		return leave, bound, end
	}
	waitDone := func(t *testing.T, ctx context.Context, what string) {
		t.Helper()
		select {
		case <-ctx.Done():
		case <-time.After(10 * time.Second):
			t.Fatal(what + ": the run went on")
		}
	}
	t.Run("bound ends", func(t *testing.T) {
		t.Parallel()
		leave, bound, end := bounded()
		defer leave()
		out, stop := calloutContext(bound, httptest.NewRecorder())
		defer stop()
		end()
		if out.Err() != nil {
			t.Fatal("the run ended with the request's bound")
		}
		stop()
		waitDone(t, out, "stopped")
	})
	t.Run("client goes away", func(t *testing.T) {
		t.Parallel()
		leave, bound, end := bounded()
		defer end()
		out, stop := calloutContext(bound, httptest.NewRecorder())
		defer stop()
		leave()
		waitDone(t, out, "client gone")
	})
	t.Run("bound already passed", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()
		out, stop := calloutContext(ctx, httptest.NewRecorder())
		defer stop()
		waitDone(t, out, "past deadline")
	})
}

// TestCalloutStopPullsInWriteDeadline: once the run is over, its stop pulls
// the server's write deadline in to writeGrace, from the latest deadline the
// run could have had. A response written after that is cut off. A slow
// machine only writes later, past the deadline still.
func TestCalloutStopPullsInWriteDeadline(t *testing.T) {
	old := writeGrace
	writeGrace = time.Millisecond
	t.Cleanup(func() { writeGrace = old })
	flushed := make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), requestBound)
		defer cancel()
		_, stop := calloutContext(ctx, w)
		stop()
		time.Sleep(100 * time.Millisecond)
		w.Write([]byte("late"))
		flushed <- http.NewResponseController(w).Flush()
	}))
	t.Cleanup(srv.Close)
	resp, err := srv.Client().Get(srv.URL)
	if err == nil {
		body, rerr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if rerr == nil && string(body) == "late" {
			t.Fatal("the response was written after the pulled-in write deadline")
		}
	}
	select {
	case err := <-flushed:
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("flush: %v, want the write deadline", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the handler did not flush")
	}
}
