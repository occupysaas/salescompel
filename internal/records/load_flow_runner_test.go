package records_test

import (
	_ "salescompel/internal/flow/run"
	"salescompel/internal/records"
)

// The runner imports records, so it must be linked from the external test package.
func init() { records.CaptureLoadTestFlows() }
