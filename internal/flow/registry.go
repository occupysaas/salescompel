package flow

import "sync"

// The runtime publishes here what it can run. In Plan 66 nothing registers, so
// every check reports runtime-missing; Plan 67 registers its element kinds and
// flow types at start-up.
var registry = struct {
	sync.RWMutex
	kinds map[string]bool
	types map[[2]string]bool
}{kinds: map[string]bool{}, types: map[[2]string]bool{}}

// Supports reports whether the runtime can run an element of this kind.
func Supports(kind string) bool {
	registry.RLock()
	defer registry.RUnlock()
	return registry.kinds[kind]
}

// SupportsType reports whether the runtime can run a flow of this processType
// and start triggerType ("" when the file has none).
func SupportsType(processType, triggerType string) bool {
	registry.RLock()
	defer registry.RUnlock()
	return registry.types[[2]string{processType, triggerType}]
}

// Register marks an element kind as runnable.
func Register(kind string) {
	registry.Lock()
	defer registry.Unlock()
	registry.kinds[kind] = true
}

// RegisterType marks a processType and triggerType pair as runnable.
func RegisterType(processType, triggerType string) {
	registry.Lock()
	defer registry.Unlock()
	registry.types[[2]string{processType, triggerType}] = true
}

// Unregister marks an element kind as not runnable again.
func Unregister(kind string) {
	registry.Lock()
	defer registry.Unlock()
	delete(registry.kinds, kind)
}

// UnregisterType marks a processType and triggerType pair as not runnable again.
func UnregisterType(processType, triggerType string) {
	registry.Lock()
	defer registry.Unlock()
	delete(registry.types, [2]string{processType, triggerType})
}
