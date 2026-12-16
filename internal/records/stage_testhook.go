package records

import "context"

// ObserveStagesForTest installs an observer for serial integration tests.
// The returned cleanup restores the observer and removes test slots.
func ObserveStagesForTest(fn func(Stage, string)) func() {
	old := stageObserved
	if fn != nil {
		stageObserved = func(_ context.Context, st Stage, s *saveState) { fn(st, s.object) }
	}
	return func() { stageObserved = old; resetSlotsForTest() }
}
