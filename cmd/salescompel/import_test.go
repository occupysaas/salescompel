package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"salescompel/internal/dryrun"
	"salescompel/internal/platform"
)

func canned(items ...dryrun.Item) dryRunFunc {
	return func(context.Context, platform.DryRunOptions) (dryrun.Report, error) {
		return dryrun.Build(items, dryrun.Meta{MetadataGiven: true, Tenant: "t"}), nil
	}
}

func it(code string, class dryrun.Class, sev dryrun.Severity) dryrun.Item {
	return dryrun.Item{Area: "metadata", Type: "T", Name: "N", Classification: class, Severity: sev, Code: code, Message: "m"}
}

func TestImportUsage(t *testing.T) {
	for _, args := range [][]string{
		{"import", "dry-run", "--tenant", "t"},
		{"import", "dry-run", "in.zip"},
		{"import", "other", "--tenant", "t", "in.zip"},
		{"import"},
	} {
		var out bytes.Buffer
		code, err := importWith(context.Background(), canned(), args, &out)
		if code != 1 || err == nil || !strings.HasPrefix(err.Error(), "usage: salescompel import dry-run --tenant <tenant> [--metadata <zip>] [--out <dir>] [--force] [--namespace <ns>] [--base <bundle>] <input>...") {
			t.Fatalf("%v: code %d err %v", args, code, err)
		}
	}
	// Validation happens before any database is needed.
	t.Setenv("MIGRATION_DATABASE_URL", "")
	if err := dispatch([]string{"import", "dry-run", "in.zip"}, &bytes.Buffer{}); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
		t.Fatalf("dispatch: %v", err)
	}
}

func TestImportRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.json")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	args := []string{"import", "dry-run", "--tenant", "t", "--out", dir, "in.zip"}
	code, err := importWith(context.Background(), canned(), args, &bytes.Buffer{})
	if code != 1 || err == nil {
		t.Fatalf("code %d err %v", code, err)
	}
	if b, _ := os.ReadFile(path); string(b) != "old" {
		t.Fatal("file was touched")
	}
	code, err = importWith(context.Background(), canned(), append(args[:6:6], "--force", "in.zip"), &bytes.Buffer{})
	if code != 0 || err != nil {
		t.Fatalf("force: code %d err %v", code, err)
	}
	if b, _ := os.ReadFile(path); string(b) == "old" {
		t.Fatal("not overwritten")
	}
	if _, err := os.Stat(filepath.Join(dir, "report.md")); err != nil {
		t.Fatal(err)
	}
	if m, _ := filepath.Glob(filepath.Join(dir, ".*.tmp-*")); len(m) != 0 {
		t.Fatalf("temp files left: %v", m)
	}
}

func TestImportCreatesOutAndKeepsFailuresClean(t *testing.T) {
	out := filepath.Join(t.TempDir(), "a", "b")
	failing := func(context.Context, platform.DryRunOptions) (dryrun.Report, error) {
		return dryrun.Report{}, errors.New("boom")
	}
	args := []string{"import", "dry-run", "--tenant", "t", "--out", out, "in.zip"}
	if code, err := importWith(context.Background(), failing, args, &bytes.Buffer{}); code != 1 || err == nil {
		t.Fatalf("code %d err %v", code, err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("out created on failure")
	}
	if code, err := importWith(context.Background(), canned(), args, &bytes.Buffer{}); code != 0 || err != nil {
		t.Fatalf("code %d err %v", code, err)
	}
	if _, err := os.Stat(filepath.Join(out, "report.json")); err != nil {
		t.Fatal(err)
	}
}

func TestImportExitCodes(t *testing.T) {
	cases := []struct {
		name string
		run  dryRunFunc
		want int
	}{
		{"ready", canned(), 0},
		{"warnings", canned(it("w", dryrun.Absent, dryrun.Warning)), 0},
		{"blocked", canned(it("b", dryrun.Unsupported, dryrun.Blocker)), 2},
		{"invalid", canned(it("i", dryrun.Invalid, dryrun.Blocker)), 3},
	}
	for _, c := range cases {
		args := []string{"import", "dry-run", "--tenant", "t", "--out", t.TempDir(), "in.zip"}
		code, err := importWith(context.Background(), c.run, args, &bytes.Buffer{})
		if err != nil || code != c.want {
			t.Fatalf("%s: code %d err %v", c.name, code, err)
		}
	}
}

func TestImportSummary(t *testing.T) {
	var items []dryrun.Item
	add := func(code string, n int, class dryrun.Class, sev dryrun.Severity) {
		for range n {
			items = append(items, it(code, class, sev))
		}
	}
	add("apex-not-run", 3, dryrun.Unsupported, dryrun.Blocker)
	add("formula-not-live", 2, dryrun.Unsupported, dryrun.Blocker)
	add("a-one", 1, dryrun.Unsupported, dryrun.Blocker)
	add("b-one", 1, dryrun.Unsupported, dryrun.Blocker)
	add("c-one", 1, dryrun.Unsupported, dryrun.Blocker)
	add("d-one", 1, dryrun.Unsupported, dryrun.Blocker)
	add("w", 2, dryrun.Absent, dryrun.Warning)
	add("ok", 4, dryrun.Supported, dryrun.Info)
	add("bad", 1, dryrun.Invalid, dryrun.Blocker)
	dir := t.TempDir()
	var out bytes.Buffer
	args := []string{"import", "dry-run", "--tenant", "t", "--out", dir, "in.zip"}
	code, err := importWith(context.Background(), canned(items...), args, &out)
	if err != nil || code != 3 {
		t.Fatalf("code %d err %v", code, err)
	}
	want := "Verdict: invalid\n" +
		"Blockers 10 · Warnings 2 · Info 4 · Invalid 1\n" +
		"Top blockers:\n  apex-not-run (3)\n  formula-not-live (2)\n  a-one (1)\n  b-one (1)\n  bad (1)\n" +
		"Report: " + filepath.Join(dir, "report.md") + "\n        " + filepath.Join(dir, "report.json") + "\n"
	if out.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}
