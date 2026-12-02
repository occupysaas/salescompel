package layout_test

import (
	"salescompel/internal/layout"
	"salescompel/internal/recordid"
	"testing"
)

func TestGeneratedLayoutIDChecksum(t *testing.T) {
	id, err := recordid.Normalize("00h", layout.GeneratedLayoutID)
	if err != nil || id != layout.GeneratedLayoutID {
		t.Fatalf("generated layout ID %q: %v", layout.GeneratedLayoutID, err)
	}
}
