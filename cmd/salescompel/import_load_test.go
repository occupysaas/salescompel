package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"salescompel/internal/load"
	"salescompel/internal/platform"
)

const wantLoadUsage = "usage: salescompel import load --tenant <tenant> [--as <username>] [--metadata <zip>] [--users <csv>] [--source-org <id>] [--on-conflict keep|overwrite] [--base-run <run id>] [--accept-blockers] [--skip-metadata] [--validation-rules skip|run] [--out <dir>] [--force] [--namespace <ns>] <input>... | --status | --abandon"

type fakeLoad struct {
	got       platform.LoadOptions
	res       load.Result
	err       error
	abandoned string
	statusErr error
}

func (f *fakeLoad) Load(_ context.Context, o platform.LoadOptions) (load.Result, error) {
	if f.err == nil && o.CheckReport != nil {
		if err := o.CheckReport(); err != nil {
			return load.Result{Exit: 1}, err
		}
	}
	f.got = o
	return f.res, f.err
}

func (f *fakeLoad) LoadStatus(context.Context, string) (*load.Run, load.Report, error) {
	return &load.Run{ID: "run-1", State: "running", Phase: "records"}, load.Report{Objects: []load.ObjectCounts{{Object: "Account", Phase: "records", Pass: 1, InputRows: 3, Loaded: 2, Failed: map[string]int64{"x": 1}}}}, f.statusErr
}

func (f *fakeLoad) LoadAbandon(_ context.Context, tenant string) error {
	f.abandoned = tenant
	return nil
}

func TestImportLoadUsage(t *testing.T) {
	for _, args := range [][]string{
		{"import", "load"},
		{"import", "load", "in.zip"},
		{"import", "load", "--tenant", "t"},
		{"import", "load", "--tenant", "t", "--status", "in.zip"},
		{"import", "load", "--tenant", "t", "--status", "--abandon"},
		{"import", "load", "--tenant", "t", "--bogus", "in.zip"},
	} {
		if _, err := parseLoad(args); err == nil || err.Error() != wantLoadUsage {
			t.Errorf("%v: %v", args, err)
		}
	}
	t.Setenv("MIGRATION_DATABASE_URL", "")
	if err := dispatch([]string{"import", "load", "in.zip"}, &bytes.Buffer{}); err == nil || err.Error() != wantLoadUsage {
		t.Fatalf("dispatch: %v", err)
	}
}

func TestImportLoadParsesEveryFlag(t *testing.T) {
	a, err := parseLoad([]string{"import", "load", "--tenant", "t1", "--as", "me@example.invalid", "--metadata", "m.zip", "--users", "u.csv",
		"--source-org", "00Dx", "--accept-blockers", "--skip-metadata", "--out", "rep", "--force", "--namespace", "ns", "--max-entry-size", "99", "a.zip", "b"})
	if err != nil {
		t.Fatal(err)
	}
	o := a.opts
	if o.Tenant != "t1" || o.ActingUser != "me@example.invalid" || o.Metadata != "m.zip" || o.UsersFile != "u.csv" || o.SourceOrg != "00Dx" ||
		!o.AcceptBlockers || !o.SkipMetadata || o.Out != "rep" || !a.force || o.Namespace != "ns" || o.Limits.MaxEntry != 99 ||
		strings.Join(o.Inputs, ",") != "a.zip,b" || a.status || a.abandon {
		t.Fatalf("%+v", a)
	}
	d, err := parseLoad([]string{"import", "load", "--tenant", "t", "in"})
	if err != nil || d.opts.OnConflict != "keep" || d.opts.Out != "./load-report" || d.opts.AcceptBlockers || d.force {
		t.Fatalf("defaults %+v %v", d, err)
	}
	if s, err := parseLoad([]string{"import", "load", "--tenant", "t", "--status"}); err != nil || !s.status {
		t.Fatalf("%+v %v", s, err)
	}
	if s, err := parseLoad([]string{"import", "load", "--tenant", "t", "--abandon"}); err != nil || !s.abandon {
		t.Fatalf("%+v %v", s, err)
	}
}

func runLoad(t *testing.T, f *fakeLoad, args ...string) (int, error, string, string) {
	t.Helper()
	a, err := parseLoad(append([]string{"import", "load", "--tenant", "t"}, args...))
	if err != nil {
		t.Fatal(err)
	}
	var out, errw bytes.Buffer
	code, err := loadWith(context.Background(), f, a, &out, &errw)
	return code, err, out.String(), errw.String()
}

func TestImportLoadExitCodes(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		name string
		res  load.Result
		err  error
		code int
		want string
	}{
		{"complete", load.Result{Exit: 0}, nil, 0, ""},
		{"failed rows", load.Result{Exit: 4}, nil, 4, ""},
		{"blocked", load.Result{Exit: 2}, load.ErrDryRunBlocked, 2, "accept-blockers"},
		{"invalid", load.Result{Exit: 3}, load.ErrDryRunInvalid, 3, "invalid"},
		{"other run", load.Result{Exit: 5}, load.ErrOtherRun, 5, "--abandon"},
	} {
		code, err, out, errw := runLoad(t, &fakeLoad{res: c.res, err: c.err}, "--out", dir, "in.zip")
		if code != c.code || err != nil || !strings.Contains(errw, c.want) {
			t.Errorf("%s: code %d err %v stderr %q", c.name, code, err, errw)
		}
		if c.code >= 2 && c.code != 4 && out != "" {
			t.Errorf("%s: stdout %q", c.name, out)
		}
	}
	code, err, _, _ := runLoad(t, &fakeLoad{err: errors.New("boom"), res: load.Result{Exit: 1}}, "--out", dir, "in.zip")
	if code != 1 || err == nil {
		t.Fatalf("code %d err %v", code, err)
	}
	f := &fakeLoad{}
	if code, err, _, _ = runLoad(t, f, "--out", dir, "--as", "u@example.invalid", "--accept-blockers", "in.zip"); code != 0 || err != nil ||
		f.got.ActingUser != "u@example.invalid" || !f.got.AcceptBlockers || f.got.Progress == nil {
		t.Fatalf("%d %v %+v", code, err, f.got)
	}
}

func TestImportLoadStatusAbandon(t *testing.T) {
	f := &fakeLoad{}
	code, err, out, _ := runLoad(t, f, "--status")
	if code != 0 || err != nil || !strings.Contains(out, "run-1") || !strings.Contains(out, "Account") || !strings.Contains(out, "failed 1") {
		t.Fatalf("%d %v %q", code, err, out)
	}
	if code, err, _, _ = runLoad(t, f, "--abandon"); code != 0 || err != nil || f.abandoned != "t" {
		t.Fatalf("%d %v %q", code, err, f.abandoned)
	}
	f.statusErr = load.ErrNoRun
	if code, err, _, _ = runLoad(t, f, "--status"); code != 1 || err == nil {
		t.Fatalf("%d %v", code, err)
	}
}

func TestImportLoadRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "load-report.json")
	if err := os.WriteFile(path, []byte(`{"state":"complete","tenant":"t"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &fakeLoad{}
	if code, err, _, _ := runLoad(t, f, "--out", dir, "in.zip"); code != 1 || err == nil || f.got.Tenant != "" {
		t.Fatalf("code %d err %v", code, err)
	}
	if code, err, _, _ := runLoad(t, f, "--out", dir, "--force", "in.zip"); code != 0 || err != nil {
		t.Fatalf("force: code %d err %v", code, err)
	}
	// A report of an unfinished run for this tenant is rewritten on resume.
	if err := os.WriteFile(path, []byte(`{"state":"running","tenant":"t"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, err, _, _ := runLoad(t, f, "--out", dir, "in.zip"); code != 0 || err != nil {
		t.Fatalf("resume: code %d err %v", code, err)
	}
}

func TestImportLoadStopped(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a, err := parseLoad([]string{"import", "load", "--tenant", "t", "--out", t.TempDir(), "in.zip"})
	if err != nil {
		t.Fatal(err)
	}
	var out, errw bytes.Buffer
	code, err := loadWith(ctx, &fakeLoad{err: context.Canceled, res: load.Result{Exit: 1}}, a, &out, &errw)
	if code != 1 || err == nil || !strings.Contains(errw.String(), "stopped") {
		t.Fatalf("code %d err %v stderr %q", code, err, errw.String())
	}
}

func TestLoadFlag(t *testing.T) {
	if a, err := parseLoad([]string{"import", "load", "--tenant", "t", "in"}); err != nil || a.opts.ValidationRules {
		t.Fatal("default must skip rules", err)
	}
	for _, v := range []string{"skip", "run", "bogus"} {
		a, err := parseLoad([]string{"import", "load", "--tenant", "t", "--validation-rules=" + v, "in"})
		if v == "bogus" {
			if err == nil || err.Error() != wantLoadUsage {
				t.Fatal(v, err)
			}
			continue
		}
		if err != nil || a.opts.ValidationRules != (v == "run") {
			t.Fatal(v, err)
		}
	}
}

func TestImportLoadDeltaFlags(t *testing.T) {
	for _, value := range []string{"keep", "overwrite"} {
		a, err := parseLoad([]string{"import", "load", "--tenant", "t", "--on-conflict", value, "--base-run", "run-1", "in"})
		if err != nil || a.opts.OnConflict != value || a.opts.BaseRun != "run-1" {
			t.Errorf("%s: %+v %v", value, a.opts, err)
		}
	}
	code, err := loadEntry([]string{"import", "load", "--tenant", "t", "--on-conflict=bogus", "in"}, &bytes.Buffer{})
	if code != 1 || err == nil || err.Error() != wantLoadUsage {
		t.Fatalf("bad conflict policy: %d %v", code, err)
	}
}

func TestImportLoadDeltaOrder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "load-report.json"), []byte(`{"state":"complete","tenant":"t"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &fakeLoad{err: load.ErrDeltaAlreadyLoaded}
	code, err, out, errw := runLoad(t, f, "--out", dir, "delta")
	if code != 0 || err != nil || !strings.Contains(out, "already loaded") || strings.Count(out, "\n") != 1 || errw != "" {
		t.Fatalf("duplicate: %d %v %q %q", code, err, out, errw)
	}
	for _, refusal := range []error{load.ErrDeltaOutOfOrder, load.ErrDeltaNeedsBaseRun} {
		f.err, f.res.Exit = refusal, 3
		code, err, out, errw := runLoad(t, f, "--out", t.TempDir(), "delta")
		if code != 3 || err != nil || out != "" || !strings.Contains(errw, refusal.Error()) || strings.Contains(errw, "Dry-run report") {
			t.Errorf("refusal: %d %v %q %q", code, err, out, errw)
		}
	}
}

func TestImportLoadDeltaSummary(t *testing.T) {
	var r load.Report
	if err := json.Unmarshal([]byte(`{"delta":{"updated":2,"inserted":3,"deleted":4,"unchanged":5,"conflictsKept":6,"conflictsOverwritten":7,"deleteNotLoaded":8,"deleteAlreadyDeleted":9,"deletionGaps":[{"object":"Contact"}]}}`), &r); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	writeLoadSummary(&out, load.Run{}, r, "")
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(line, "Delta") {
			for _, want := range []string{"updated 2", "inserted 3", "deleted 4", "unchanged 5", "conflicts kept 6", "overwritten 7", "delete not loaded 8", "delete already deleted 9", "deletion gaps 1"} {
				if !strings.Contains(line, want) {
					t.Errorf("missing %q in %q", want, line)
				}
			}
			return
		}
	}
	t.Fatalf("missing delta summary in %q", out.String())
}

// The delta flags do nothing for a full bundle; say so without failing.
func TestImportLoadDeltaFlagsFullBundle(t *testing.T) {
	for _, c := range []struct {
		flags []string
		delta *load.DeltaSummary
		want  []string
	}{
		{[]string{"--base-run", "run-1", "--on-conflict", "keep"}, nil, []string{"--base-run", "--on-conflict"}},
		{nil, nil, nil},
		{[]string{"--base-run", "run-1"}, &load.DeltaSummary{}, nil},
	} {
		f := &fakeLoad{res: load.Result{Report: load.Report{Delta: c.delta}}}
		code, err, out, errw := runLoad(t, f, append(append([]string{"--out", t.TempDir()}, c.flags...), "in.zip")...)
		if code != 0 || err != nil || !strings.HasPrefix(out, "Run ") {
			t.Fatalf("%v: %d %v %q", c.flags, code, err, out)
		}
		if got := strings.Count(errw, "warning:"); got != len(c.want) {
			t.Errorf("%v: %d warnings in %q", c.flags, got, errw)
		}
		for _, name := range c.want {
			if !strings.Contains(errw, name+" applies only to a delta") {
				t.Errorf("%v: no warning for %s in %q", c.flags, name, errw)
			}
		}
	}
}
