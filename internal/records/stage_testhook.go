package records

import (
	"context"
	"maps"
	"slices"
)

// ObserveStagesForTest installs an observer for serial integration tests.
// The returned cleanup restores the observer and the slots registered before
// the call, removing the slots the test added.
func ObserveStagesForTest(fn func(Stage, string)) func() {
	slots.RLock()
	saved := maps.Clone(slots.byKey)
	slots.RUnlock()
	for key, fns := range saved {
		saved[key] = slices.Clone(fns)
	}
	var observe func(context.Context, Stage, *saveState)
	if fn != nil {
		observe = func(_ context.Context, st Stage, s *saveState) { fn(st, s.object) }
	}
	old := observer()
	if fn != nil {
		setObserver(observe)
	}
	return func() {
		slots.Lock()
		defer slots.Unlock()
		stageObserved = old
		slots.byKey = saved
	}
}
