// Tests of the shared budget, without network or real time: callouts that
// run at once each reserve their timeout, so together they never exceed the
// total time, and finishing settles the reservation to the time used.
package callout

import (
	"slices"
	"sync"
	"testing"
	"time"
)

func TestBudgetCount(t *testing.T) {
	t.Parallel()
	b, l := NewBudget(), DefaultLimits()
	b.start(l, time.Second)
	if _, ok := b.start(l, time.Second); !ok || b.Count() != 2 {
		t.Fatalf("Count = %d after two starts, want 2", b.Count())
	}
}

func TestBudgetReservesTimeout(t *testing.T) {
	t.Parallel()
	l := DefaultLimits()
	l.TotalTime = 10 * time.Second
	b := NewBudget()

	got := make(chan time.Duration, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, ok := b.start(l, 8*time.Second)
			if !ok {
				d = -1
			}
			got <- d
		}()
	}
	wg.Wait()
	close(got)
	var reserved []time.Duration
	for d := range got {
		reserved = append(reserved, d)
	}
	slices.Sort(reserved)
	if len(reserved) != 2 || reserved[0] != 2*time.Second || reserved[1] != 8*time.Second {
		t.Fatalf("concurrent reservations = %v, want [2s 8s]", reserved)
	}
	if _, ok := b.start(l, 8*time.Second); ok {
		t.Error("a third callout started with the total time reserved")
	}

	// The 8 s callout took 3 s; the 2 s one reports 5 s, clamped to 2 s.
	b.finish(8*time.Second, 3*time.Second)
	b.finish(2*time.Second, 5*time.Second)
	d, ok := b.start(l, 8*time.Second)
	if !ok || d != 5*time.Second {
		t.Fatalf("after settling: reserved %v (ok %v), want 5s", d, ok)
	}
	// A negative elapsed time counts as zero.
	b.finish(d, -time.Second)
	if d, ok := b.start(l, 8*time.Second); !ok || d != 5*time.Second {
		t.Errorf("after a zero-time callout: reserved %v (ok %v), want 5s", d, ok)
	}

	// The count limit holds as well.
	l.MaxCallouts = 1
	one := NewBudget()
	if _, ok := one.start(l, time.Second); !ok {
		t.Fatal("first callout refused")
	}
	if _, ok := one.start(l, time.Second); ok {
		t.Error("second callout started beyond MaxCallouts")
	}
}
