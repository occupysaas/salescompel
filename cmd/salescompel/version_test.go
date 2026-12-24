package main

import (
	"bytes"
	"testing"

	"salescompel/internal/buildinfo"
)

func TestVersionCommand(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("MIGRATION_DATABASE_URL", "")
	var out bytes.Buffer
	if err := dispatch([]string{"version"}, &out); err != nil {
		t.Fatal(err)
	}
	if want := buildinfo.String() + "\n"; out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

// Reports name the release they were made with, as `salescompel version` does.
func TestReportsNameTheReleasedVersion(t *testing.T) {
	version, commit := buildinfo.Version, buildinfo.Commit
	t.Cleanup(func() { buildinfo.Version, buildinfo.Commit = version, commit })
	buildinfo.Version, buildinfo.Commit = "1.2.3", "abc123"
	if v, c := buildInfo(); v != "1.2.3" || c != "abc123" {
		t.Fatalf("reports name version %q, commit %q", v, c)
	}
}
