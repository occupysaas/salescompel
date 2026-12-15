package flow

import "testing"

// registerForTest marks kinds as runnable until the test ends.
func registerForTest(t *testing.T, kinds ...string) {
	t.Helper()
	for _, k := range kinds {
		Register(k)
	}
	t.Cleanup(func() {
		registry.Lock()
		defer registry.Unlock()
		for _, k := range kinds {
			delete(registry.kinds, k)
		}
	})
}

// registerTypeForTest marks a flow type as runnable until the test ends.
func registerTypeForTest(t *testing.T, processType, triggerType string) {
	t.Helper()
	RegisterType(processType, triggerType)
	t.Cleanup(func() {
		registry.Lock()
		defer registry.Unlock()
		delete(registry.types, [2]string{processType, triggerType})
	})
}
