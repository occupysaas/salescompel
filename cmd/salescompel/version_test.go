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
