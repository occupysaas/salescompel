package cutover

import (
	"slices"
	"time"
)

// ObjectTime is the time a load spent on one object in one phase, or on a
// whole phase that has no objects.
type ObjectTime struct {
	Phase   string  `json:"phase"`
	Object  string  `json:"object,omitempty"`
	Seconds float64 `json:"seconds"`
}

// Clock splits a load's time over its objects.
type Clock struct {
	now   func() time.Time
	last  time.Time
	times []ObjectTime
}

// NewClock starts a clock that reads the time from now.
func NewClock(now func() time.Time) *Clock { return &Clock{now: now, last: now()} }

// Observe says that a part of object was just finished in phase, or with no
// object that the whole phase was. The time since the call before belongs to
// it. The end of a phase whose objects were seen counts for none of them.
func (c *Clock) Observe(phase, object string) {
	now := c.now()
	spent := now.Sub(c.last).Seconds()
	c.last = now
	if object == "" && slices.ContainsFunc(c.times, func(t ObjectTime) bool { return t.Phase == phase }) {
		return
	}
	for i := range c.times {
		if c.times[i].Phase == phase && c.times[i].Object == object {
			c.times[i].Seconds += spent
			return
		}
	}
	c.times = append(c.times, ObjectTime{phase, object, spent})
}

// Objects lists the times in the order the objects were first seen.
func (c *Clock) Objects() []ObjectTime { return c.times }

// shortDelta is the span below which a delta says little about the real one,
// which covers the days between the full copy and the cutover.
const shortDelta = 24 * time.Hour

// Window is the projected freeze: the time from the last change in the
// source to a checked copy.
type Window struct {
	Seconds float64 `json:"seconds"`
	// Complete is false when a step of the freeze did not finish; Missing
	// names those steps.
	Complete bool     `json:"complete"`
	Missing  []string `json:"missing,omitempty"`
	// DeltaSpanSeconds is how much time in the source the delta covers, or 0
	// when that is unknown.
	DeltaSpanSeconds float64 `json:"deltaSpanSeconds"`
	ShortDelta       bool    `json:"shortDelta"`
}

// Project adds up the steps that the real cutover runs during its freeze.
func Project(steps []Step, deltaSpan time.Duration) Window {
	w := Window{DeltaSpanSeconds: deltaSpan.Seconds(), ShortDelta: deltaSpan > 0 && deltaSpan < shortDelta}
	for _, name := range []string{StepDeltaExtract, StepDeltaLoad, StepReconcile} {
		finished := false
		for _, s := range steps {
			if s.Name == name && s.finished() {
				finished = true
				w.Seconds += s.Seconds
			}
		}
		if !finished {
			w.Missing = append(w.Missing, name)
		}
	}
	w.Complete = len(w.Missing) == 0
	return w
}
