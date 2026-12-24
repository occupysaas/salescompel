package cutover

import (
	"slices"
	"testing"
	"time"
)

func TestProject(t *testing.T) {
	steps := []Step{
		{Name: StepExtract, State: Done, Seconds: 900}, {Name: StepLoad, State: Done, Seconds: 700},
		{Name: StepDeltaExtract, State: Done, Seconds: 60}, {Name: StepDeltaLoad, State: DoneWithLosses, Seconds: 120}, {Name: StepReconcile, State: Done, Seconds: 30},
	}
	w := Project(steps, 72*time.Hour)
	if w.Seconds != 210 || !w.Complete || len(w.Missing) != 0 || w.ShortDelta || w.DeltaSpanSeconds != 259200 {
		t.Fatalf("%+v", w)
	}
	if w = Project(steps, time.Hour); !w.ShortDelta {
		t.Fatalf("an hour's delta is short: %+v", w)
	}
	if w = Project(steps, 0); w.ShortDelta {
		t.Fatalf("an unknown span is not called short: %+v", w)
	}
	steps[4].State = NotRun
	steps[4].Seconds = 0
	if w = Project(steps, 72*time.Hour); w.Complete || !slices.Equal(w.Missing, []string{StepReconcile}) || w.Seconds != 180 {
		t.Fatalf("%+v", w)
	}
	if w = Project(steps[:2], 0); !slices.Equal(w.Missing, []string{StepDeltaExtract, StepDeltaLoad, StepReconcile}) {
		t.Fatalf("%+v", w)
	}
}

func TestClock(t *testing.T) {
	now := time.Unix(0, 0)
	c := NewClock(func() time.Time { return now })
	for _, e := range []struct {
		after         time.Duration
		phase, object string
	}{{8 * time.Minute, "metadata", ""}, {2 * time.Second, "records", "Account"}, {3 * time.Second, "records", "Account"}, {time.Second, "records", "Contact"}, {4 * time.Second, "references", "Account"}, {time.Second, "references", ""}} {
		now = now.Add(e.after)
		c.Observe(e.phase, e.object)
	}
	want := []ObjectTime{{"metadata", "", 480}, {"records", "Account", 5}, {"records", "Contact", 1}, {"references", "Account", 4}}
	if got := c.Objects(); !slices.Equal(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
}
