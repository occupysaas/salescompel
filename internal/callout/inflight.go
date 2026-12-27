package callout

import (
	"context"
	"errors"
	"sync"
	"time"
)

// inFlight returns the process-wide semaphore of in-flight callouts, built
// once from Limits.InFlight.
func (c *Client) inFlight() chan struct{} {
	c.slotOnce.Do(func() {
		c.slots = make(chan struct{}, max(c.Limits.InFlight, 0))
	})
	return c.slots
}

// takeSlot takes an in-flight slot for a callout of timeout. Without a
// free slot it waits until the callout's deadline, timeout on the client's
// timer; the callout then gets what is left of the deadline, and fails when
// that is below least. It returns the function that frees the slot
// (idempotent) and the timeout left, or the kind of the failure: KindLimit
// when no slot came in time or the limit is zero, KindTimeout or
// KindTransport when ctx ended first. The clock is read only when the
// callout waits.
func (c *Client) takeSlot(ctx context.Context, timeout, least time.Duration) (func(), time.Duration, string) {
	sem := c.inFlight()
	if cap(sem) == 0 {
		return nil, 0, KindLimit
	}
	select {
	case sem <- struct{}{}:
		return freeSlot(sem), timeout, ""
	default:
	}
	after := c.After
	if after == nil {
		after = time.After
	}
	end := c.now().Add(timeout)
	timer := after(timeout)
	select {
	case sem <- struct{}{}:
	case <-timer:
		return nil, 0, KindLimit
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, 0, KindTimeout
		}
		return nil, 0, KindTransport
	}
	free := freeSlot(sem)
	left := min(end.Sub(c.now()), timeout)
	if left <= 0 || left < least {
		free()
		return nil, 0, KindLimit
	}
	return free, left, ""
}

// freeSlot returns a function that gives one slot of sem back, once.
func freeSlot(sem chan struct{}) func() {
	var once sync.Once
	return func() { once.Do(func() { <-sem }) }
}
