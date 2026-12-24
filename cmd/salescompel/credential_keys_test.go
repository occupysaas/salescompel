package main

import (
	"io"
	"os"
	"strings"
	"testing"

	"salescompel/internal/credkeys"
)

// TestCommandsRefuseMalformedCredentialKeys: the metadata worker and import
// load stop at start with a malformed key list, naming the variable and
// never its value (D104-05). Without the check both would stop at the
// missing database address instead.
func TestCommandsRefuseMalformedCredentialKeys(t *testing.T) {
	const value = "KEY-MARKER-0c5e"
	t.Setenv(credkeys.EnvKeys, "k1:"+value)
	t.Setenv(credkeys.EnvKeysFile, "")
	os.Unsetenv(credkeys.EnvKeysFile)
	t.Setenv("MIGRATION_DATABASE_URL", "")
	check := func(name string, err error) {
		t.Helper()
		names := err != nil && strings.Contains(err.Error(), credkeys.EnvKeys)
		holds := err != nil && strings.Contains(err.Error(), value)
		if !names || holds {
			t.Errorf("%s: error names the variable %v, holds the value %v", name, names, holds)
		}
	}
	check("metadata worker", dispatch([]string{"metadata", "worker"}, io.Discard))
	code, err := loadEntry([]string{"import", "load", "--tenant", "t", "input"}, io.Discard)
	if code != 1 {
		t.Errorf("import load exit %d", code)
	}
	check("import load", err)
}
