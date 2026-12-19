package run

import (
	"testing"

	"salescompel/internal/flow"
)

func TestFlowEmailRegistered(t *testing.T) {
	if !flow.Supports("actionCalls") {
		t.Fatal("actionCalls unavailable")
	}
}
