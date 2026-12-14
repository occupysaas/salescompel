package ratelimit

import (
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// fakeClock is moved by the test, never by the machine.
type fakeClock struct{ at time.Time }

func (c *fakeClock) now() time.Time { return c.at }

func expect(t *testing.T, l *Limiter, key string, wantOK bool, wantRetry time.Duration) {
	t.Helper()
	ok, retry := l.Allow(key)
	if ok != wantOK || retry != wantRetry {
		t.Fatalf("Allow(%q) = %v, %v; want %v, %v", key, ok, retry, wantOK, wantRetry)
	}
}

func TestBurstThenRefill(t *testing.T) {
	c := &fakeClock{at: t0}
	l := New(1, 3, 10, c.now)
	for range 3 {
		expect(t, l, "a", true, 0)
	}
	expect(t, l, "a", false, time.Second)

	c.at = t0.Add(time.Second)
	expect(t, l, "a", true, 0)
	expect(t, l, "a", false, time.Second)

	// Ten idle seconds earn ten tokens, but the bucket holds three.
	c.at = t0.Add(11 * time.Second)
	for range 3 {
		expect(t, l, "a", true, 0)
	}
	expect(t, l, "a", false, time.Second)
}

func TestRetryAfterIsWholeSecondsRoundedUp(t *testing.T) {
	c := &fakeClock{at: t0}
	l := New(0.5, 1, 10, c.now)
	expect(t, l, "a", true, 0)
	expect(t, l, "a", false, 2*time.Second)
	c.at = t0.Add(500 * time.Millisecond)
	expect(t, l, "a", false, 2*time.Second)
	c.at = t0.Add(1999 * time.Millisecond)
	expect(t, l, "a", false, time.Second)
	c.at = t0.Add(2 * time.Second)
	expect(t, l, "a", true, 0)
}

// Waiting exactly as long as the refusal says must be enough, also for rates
// that have no exact binary fraction.
func TestWaitingRetryAfterIsEnough(t *testing.T) {
	for _, perMinute := range []float64{1, 7, 60, 300, 333} {
		c := &fakeClock{at: t0}
		l := New(perMinute/60, 1, 10, c.now)
		for range 50 {
			expect(t, l, "a", true, 0)
			ok, retry := l.Allow("a")
			if ok || retry < time.Second || retry%time.Second != 0 {
				t.Fatalf("%v per minute: second call = %v, %v", perMinute, ok, retry)
			}
			c.at = c.at.Add(retry)
		}
	}
	l := New(1.0/60, 1, 10, func() time.Time { return t0 })
	expect(t, l, "a", true, 0)
	expect(t, l, "a", false, time.Minute)
}

func TestRefusedCallsCostNothing(t *testing.T) {
	c := &fakeClock{at: t0}
	l := New(1, 1, 10, c.now)
	expect(t, l, "a", true, 0)
	for range 100 {
		expect(t, l, "a", false, time.Second)
	}
	c.at = t0.Add(time.Second)
	expect(t, l, "a", true, 0)
}

func TestKeyCapDropsLeastRecentlyUsed(t *testing.T) {
	c := &fakeClock{at: t0}
	l := New(1, 1, 2, c.now)
	expect(t, l, "a", true, 0)
	expect(t, l, "a", false, time.Second)
	expect(t, l, "b", true, 0)
	expect(t, l, "c", true, 0) // drops a
	if got := l.size(); got != 2 {
		t.Fatalf("buckets = %d, want 2", got)
	}
	expect(t, l, "b", false, time.Second) // kept, and now the most recent
	expect(t, l, "a", true, 0)            // started again full; drops c
	expect(t, l, "b", false, time.Second)
	expect(t, l, "c", true, 0)
	if got := l.size(); got != 2 {
		t.Fatalf("buckets = %d, want 2", got)
	}
}

func TestClockGoingBackwardsAddsNothing(t *testing.T) {
	c := &fakeClock{at: t0}
	l := New(1, 2, 10, c.now)
	expect(t, l, "a", true, 0)
	expect(t, l, "a", true, 0)
	c.at = t0.Add(-time.Hour)
	expect(t, l, "a", false, time.Second)
	expect(t, l, "new", true, 0) // a full bucket still serves
	c.at = t0
	expect(t, l, "a", false, time.Second)
	c.at = t0.Add(time.Second)
	expect(t, l, "a", true, 0)
	expect(t, l, "a", false, time.Second)
}

func TestConcurrentCallsNeverExceedTheBurst(t *testing.T) {
	l := New(1, 100, 10, func() time.Time { return t0 })
	var allowed atomic.Int64
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 1000 {
				if ok, _ := l.Allow("a"); ok {
					allowed.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != 100 {
		t.Fatalf("allowed = %d, want 100", got)
	}
}

func TestNilLimiterAllowsEverything(t *testing.T) {
	var l *Limiter
	for range 1000 {
		expect(t, l, "a", true, 0)
	}
}

// A limiter that cannot limit is a programming error, not an open door.
func TestNewRefusesValuesThatCannotLimit(t *testing.T) {
	now := func() time.Time { return t0 }
	for name, build := range map[string]func(){
		"zero rate":     func() { New(0, 1, 1, now) },
		"negative rate": func() { New(-1, 1, 1, now) },
		"NaN rate":      func() { New(math.NaN(), 1, 1, now) },
		"infinite rate": func() { New(math.Inf(1), 1, 1, now) },
		"too fast":      func() { New(1e10, 1, 1, now) },
		"too slow":      func() { New(1e-12, 1, 1, now) },
		"no burst":      func() { New(1, 0, 1, now) },
		"huge burst":    func() { New(1, math.MaxInt, 1, now) },
		"no keys":       func() { New(1, 1, 0, now) },
		"no clock":      func() { New(1, 1, 1, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("New accepted it")
				}
			}()
			build()
		})
	}
}
