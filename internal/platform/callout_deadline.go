package platform

import (
	"context"
	"net/http"
	"sync"
	"time"

	"salescompel/internal/callout"
)

// writeGrace is how long the server's write deadline outlasts a callout
// run's deadline, or its end, to write its response; a variable so a test
// can see the deadline pulled in without waiting 10 s.
var writeGrace = 10 * time.Second

// calloutContext gives a run that may call out (a REST flow action, or a
// screen step whose graph calls out) a deadline of its own: ctx's, moved on
// by the time the run's callouts take, by at most the callout limits'
// TotalTime in all. So the run's own work (its transactions before, between
// and after callouts) keeps the request's 15 s bound. The run still ends
// when the client goes away. The server's write deadline is moved to the
// latest such deadline; the returned stop, called once the run is over, ends
// the run's context and pulls the write deadline in to writeGrace from then.
func calloutContext(ctx context.Context, w http.ResponseWriter) (context.Context, context.CancelFunc) {
	extra := callout.DefaultLimits().TotalTime
	until, ok := ctx.Deadline()
	if !ok {
		until = time.Now().Add(requestBound)
	}
	out, cancel := context.WithCancel(context.WithoutCancel(ctx))
	d := newCalloutDeadline(until, extra, time.Now, cancel)
	stopClient := func() bool { return true }
	if client, ok := ctx.Value(clientKey{}).(context.Context); ok {
		stopClient = context.AfterFunc(client, cancel)
	}
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(until.Add(extra + writeGrace))
	return callout.WithWatch(out, d), func() {
		stopClient()
		d.stop()
		_ = rc.SetWriteDeadline(time.Now().Add(writeGrace))
	}
}

// calloutDeadline is a deadline that stands still while callouts run, for
// at most extra in all. It is the callout.Watch of a run's context and
// cancels the context when it passes.
type calloutDeadline struct {
	now    func() time.Time
	cancel context.CancelFunc
	extra  time.Duration

	mu       sync.Mutex
	until    time.Time     // the deadline, moved on by finished callouts
	running  int           // callouts running now
	since    time.Time     // when running last went from 0 to 1
	extended time.Duration // how far until has been moved on, at most extra
	timer    *time.Timer
	ended    bool
}

func newCalloutDeadline(until time.Time, extra time.Duration, now func() time.Time, cancel context.CancelFunc) *calloutDeadline {
	d := &calloutDeadline{now: now, cancel: cancel, extra: extra, until: until}
	d.mu.Lock()
	d.arm()
	d.mu.Unlock()
	return d
}

// current is the deadline as it stands. While callouts run it is as late as
// the extension left allows; when they end, it moves on by the time they
// took. Under mu.
func (d *calloutDeadline) current() time.Time {
	if d.running > 0 {
		return d.until.Add(d.extra - d.extended)
	}
	return d.until
}

// Begin stops the deadline while a callout runs. A callout that begins
// after the deadline has passed extends nothing: the run ends.
func (d *calloutDeadline) Begin() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.running == 0 {
		d.since = d.now()
		if !d.since.Before(d.until) {
			d.end()
		}
	}
	d.running++
	d.arm()
}

// End moves the deadline on by the time callouts ran, once none runs. An
// End without its Begin changes nothing.
func (d *calloutDeadline) End() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.running <= 0 {
		return
	}
	d.running--
	if d.running == 0 {
		if e := min(d.now().Sub(d.since), d.extra-d.extended); e > 0 {
			d.until = d.until.Add(e)
			d.extended += e
		}
	}
	d.arm()
}

// arm sets the timer to the current deadline, or ends the run when it has
// passed. Under mu.
func (d *calloutDeadline) arm() {
	if d.ended {
		return
	}
	if d.timer != nil {
		d.timer.Stop()
	}
	wait := d.current().Sub(d.now())
	if wait <= 0 {
		d.end()
		return
	}
	d.timer = time.AfterFunc(wait, d.check)
}

// check runs when the timer fires: a timer set before the deadline moved
// sets it again.
func (d *calloutDeadline) check() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.arm()
}

// end cancels the run and stops the timer for good. Under mu.
func (d *calloutDeadline) end() {
	d.ended = true
	if d.timer != nil {
		d.timer.Stop()
	}
	d.cancel()
}

func (d *calloutDeadline) stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.end()
}
