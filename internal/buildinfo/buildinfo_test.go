package buildinfo

import (
	"strings"
	"testing"
)

func TestStringWithLinkerValues(t *testing.T) {
	v, c, d := Version, Commit, Date
	t.Cleanup(func() { Version, Commit, Date = v, c, d })
	Version, Commit, Date = "0.1.0", "abc123def456", "2026-12-12T00:00:00Z"
	if got, want := String(), "salescompel 0.1.0 (abc123def456, 2026-12-12T00:00:00Z)"; got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
}

func TestStringDefaults(t *testing.T) {
	v, c, d := Version, Commit, Date
	t.Cleanup(func() { Version, Commit, Date = v, c, d })
	Version, Commit, Date = "", "", ""
	got := String()
	if !strings.HasPrefix(got, "salescompel dev (") || !strings.HasSuffix(got, ", unknown)") {
		t.Fatalf("String() = %q", got)
	}
}
