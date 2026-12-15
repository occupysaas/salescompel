package flow

import "testing"

// registerForTest marks kinds as runnable until the test ends.
func registerForTest(t *testing.T, kinds ...string) {
	t.Helper()
	for _, k := range kinds {
		Register(k)
	}
	t.Cleanup(func() {
		for _, k := range kinds {
			Unregister(k)
		}
	})
}

// registerTypeForTest marks a flow type as runnable until the test ends.
func registerTypeForTest(t *testing.T, processType, triggerType string) {
	t.Helper()
	RegisterType(processType, triggerType)
	t.Cleanup(func() { UnregisterType(processType, triggerType) })
}
