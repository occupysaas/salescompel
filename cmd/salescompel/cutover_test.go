package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseRehearse(t *testing.T) {
	for _, bad := range [][]string{
		{}, {"--tenant", "t"}, {"--sf-org", "o"}, {"--tenant", "t", "--sf-org", "o", "--instance-url", "u"},
		{"--tenant", "t", "--sf-org", "o", "./full"}, {"--tenant", "t", "a", "b", "c"}, {"--tenant", "t", "--out", "", "a"}, {"--nope"},
	} {
		if _, err := parseRehearse(bad); err == nil || !strings.HasPrefix(err.Error(), "usage: salescompel cutover") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	a, err := parseRehearse([]string{"--tenant", "t", "--sf-org", "my org", "--accept-blockers"})
	if err != nil || a.opts.Out != "./cutover-rehearsal" || !a.opts.AcceptBlockers || !slices.Equal(a.opts.SourceArgs, []string{"--sf-org", "my org"}) {
		t.Fatalf("%+v %v", a, err)
	}
	a, err = parseRehearse([]string{"--tenant", "t", "./full", "./delta"})
	if err != nil || a.opts.Full != "./full" || a.opts.Delta != "./delta" || a.opts.SourceArgs != nil {
		t.Fatalf("%+v %v", a, err)
	}
}

func TestParseCleanup(t *testing.T) {
	for _, bad := range [][]string{{}, {"--tenant", "t"}, {"--tenant", "t", "--confirm", "T"}, {"--confirm", "t"}, {"--tenant", "t", "--confirm", "t", "x"}} {
		if _, err := parseCleanup(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if tenant, err := parseCleanup([]string{"--tenant", "t", "--confirm", "t"}); err != nil || tenant != "t" {
		t.Fatal(tenant, err)
	}
}

// Everything that can be refused is refused before a tenant is created.
func TestRehearseChecksFirst(t *testing.T) {
	t.Setenv("SALESCOMPEL_SOURCE_TOKEN", "")
	old := runSF
	defer func() { runSF = old }()
	runSF = func(context.Context, string) (string, string, error) { return "", "", errors.New("no such org") }
	out := t.TempDir()
	if err := os.WriteFile(filepath.Join(out, "rehearsal.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	full := t.TempDir()
	for _, c := range []struct {
		want string
		args []string
	}{
		{"use --force", []string{"--tenant", "t", "--out", out, full}},
		{"no such org", []string{"--tenant", "t", "--out", out, "--force", "--sf-org", "o"}},
		{"SALESCOMPEL_SOURCE_TOKEN", []string{"--tenant", "t", "--out", t.TempDir(), "--instance-url", "https://example.invalid"}},
		{"missing", []string{"--tenant", "t", "--out", t.TempDir(), filepath.Join(full, "missing")}},
		{"delta", []string{"--tenant", "t", "--out", t.TempDir(), full, full}},
	} {
		a, err := parseRehearse(c.args)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.check(t.Context()); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v", c.args, err)
		}
	}
}

func TestCutoverUsage(t *testing.T) {
	var b bytes.Buffer
	for _, args := range [][]string{{"cutover"}, {"cutover", "nope"}} {
		if code, err := cutoverEntry(args, &b, &b); code != 1 || err == nil || !strings.Contains(err.Error(), "rehearse") || !strings.Contains(err.Error(), "cleanup") {
			t.Errorf("%q: %d %v", args, code, err)
		}
	}
}
