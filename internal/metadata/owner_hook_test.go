package metadata

// SetOwnerHookForTest exposes instrumentation only to this package's external tests.
func SetOwnerHookForTest(fn func()) { ownerTxHook = fn }
