package main

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"salescompel/internal/credentials"
	"salescompel/internal/credkeys"
)

// TestRotateKeysCommand: the rotation refuses a wrong subcommand, runs
// nothing without a key, and stops at a malformed list naming the variable,
// never its value; each before it opens the database (MIGRATION_DATABASE_URL
// is unset, so reaching it would fail with that message instead).
func TestRotateKeysCommand(t *testing.T) {
	const value = "KEY-MARKER-91d2"
	t.Setenv("MIGRATION_DATABASE_URL", "")
	t.Setenv(credkeys.EnvKeysFile, "")
	os.Unsetenv(credkeys.EnvKeysFile)
	t.Setenv(credkeys.EnvKeys, "")
	os.Unsetenv(credkeys.EnvKeys)

	if err := dispatch([]string{"admin", "rotate"}, io.Discard); err == nil || err.Error() != rotateUsage {
		t.Errorf("wrong subcommand: %v", err)
	}
	if err := dispatch([]string{"admin", "rotate-credential-keys"}, io.Discard); !errors.Is(err, credkeys.ErrNoKey) {
		t.Errorf("no key: %v", err)
	}
	t.Setenv(credkeys.EnvKeys, "k1:"+value)
	err := dispatch([]string{"admin", "rotate-credential-keys"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), credkeys.EnvKeys) || strings.Contains(err.Error(), value) {
		t.Errorf("malformed list: error names the variable %v, holds the value %v",
			err != nil && strings.Contains(err.Error(), credkeys.EnvKeys), err != nil && strings.Contains(err.Error(), value))
	}
}

// TestRotateReportOutput: counts first, then one line per key id in id order;
// a run that stopped before the count says only what it re-sealed.
func TestRotateReportOutput(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	rep := credentials.RotateReport{Resealed: 3, Changed: 1, Unreadable: 2, Keys: map[string]int64{"new": 4, "gone": 2}, Counted: true}
	if err := writeRotateReport(&b, "new", rep); err != nil {
		t.Fatal(err)
	}
	want := "re-sealed 3 credential secrets with key new; 1 changed while running, 2 could not be opened\nkey gone: 2 secrets\nkey new: 4 secrets\n"
	if b.String() != want {
		t.Errorf("got %q", b.String())
	}
	b.Reset()
	rep = credentials.RotateReport{Resealed: 5, Keys: map[string]int64{}}
	if err := writeRotateReport(&b, "new", rep); err != nil {
		t.Fatal(err)
	}
	if want = "rotation stopped before it finished: 5 credential secrets re-sealed with key new so far; counts per key not taken\n"; b.String() != want {
		t.Errorf("stopped: got %q", b.String())
	}
}
