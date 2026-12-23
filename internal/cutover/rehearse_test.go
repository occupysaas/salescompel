package cutover

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/dryrun"
	"salescompel/internal/extract"
	"salescompel/internal/load"
	"salescompel/internal/reconcile"
)

// fake records the calls and lets a test replace a step's result.
type fake struct {
	calls    []string
	now      time.Time
	dry      dryrun.Report
	loads    []load.Result
	loadErr  error
	deltaErr error
	diff     reconcile.Result
}

func (f *fake) steps() Steps {
	call := func(s string) { f.calls = append(f.calls, s); f.now = f.now.Add(10 * time.Second) }
	return Steps{
		Extract: func(_ context.Context, out string) error { call("extract " + filepath.Base(out)); return nil },
		DryRun: func(_ context.Context, in, _ string) (dryrun.Report, error) {
			call("dry-run " + filepath.Base(in))
			return f.dry, nil
		},
		Load: func(_ context.Context, in, _ string, observe func(string, string)) (load.Result, error) {
			call("load " + filepath.Base(in))
			observe("records", "Account")
			var r load.Result
			if len(f.loads) > 0 {
				r, f.loads = f.loads[0], f.loads[1:]
			}
			return r, f.loadErr
		},
		DeltaExtract: func(_ context.Context, base, out string) error {
			call("delta-extract " + filepath.Base(base) + " " + filepath.Base(out))
			return f.deltaErr
		},
		Reconcile: func(_ context.Context, base, delta, _ string) (reconcile.Result, error) {
			call("reconcile " + filepath.Base(base) + " " + filepath.Base(delta))
			return f.diff, nil
		},
		Span: func(string) time.Duration { return 48 * time.Hour },
	}
}

func (f *fake) options(t *testing.T) Options {
	return Options{Tenant: "acme", Out: t.TempDir(), Now: func() time.Time { return f.now }}
}

func states(r Report) string {
	var s []string
	for _, st := range r.Steps {
		s = append(s, st.State)
	}
	return strings.Join(s, " ")
}

func TestRehearseOrg(t *testing.T) {
	f := &fake{}
	o := f.options(t)
	r, err := Rehearse(t.Context(), f.steps(), o)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"extract full", "dry-run full", "load full", "delta-extract full delta", "load delta", "reconcile full delta"}
	if !slices.Equal(f.calls, want) {
		t.Fatalf("calls %q", f.calls)
	}
	if states(r) != "done done done done done done" || r.ExitCode() != 0 || r.Window.Seconds != 30 || !r.Window.Complete || r.Window.DeltaSpanSeconds != 172800 {
		t.Fatalf("%+v", r)
	}
	if got := r.Steps[2].Objects; len(got) != 1 || got[0].Object != "Account" {
		t.Fatalf("objects %v", got)
	}
	for _, name := range []string{"rehearsal.md", "rehearsal.json"} {
		if _, err := os.Stat(filepath.Join(o.Out, name)); err != nil {
			t.Error(err)
		}
	}
}

func TestRehearseBundles(t *testing.T) {
	f := &fake{}
	o := f.options(t)
	o.Full, o.Delta = "/in/a", "/in/b"
	r, err := Rehearse(t.Context(), f.steps(), o)
	if err != nil || !slices.Equal(f.calls, []string{"dry-run a", "load a", "load b", "reconcile a b"}) {
		t.Fatal(f.calls, err)
	}
	if states(r) != "not-run done done not-run done done" || r.Window.Complete || r.ExitCode() != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestRehearseOneBundle(t *testing.T) {
	f := &fake{}
	o := f.options(t)
	o.Full = "/in/a"
	r, err := Rehearse(t.Context(), f.steps(), o)
	if err != nil || !slices.Equal(f.calls, []string{"dry-run a", "load a", "reconcile  a"}) && !slices.Equal(f.calls, []string{"dry-run a", "load a", "reconcile . a"}) {
		t.Fatalf("%q %v", f.calls, err)
	}
	if states(r) != "not-run done done not-run not-run done" {
		t.Fatal(states(r))
	}
}

func TestRehearseBlocked(t *testing.T) {
	f := &fake{dry: dryrun.Report{Verdict: "blocked", Items: []dryrun.Item{
		{Severity: dryrun.Blocker, Code: "object-absent"}, {Severity: dryrun.Blocker, Code: "object-absent"}, {Severity: dryrun.Warning, Code: "other"}}}}
	o := f.options(t)
	r, err := Rehearse(t.Context(), f.steps(), o)
	if err != nil || r.ExitCode() != 2 || states(r) != "done blocked not-run not-run not-run not-run" || r.Blockers["object-absent"] != 2 || len(r.Blockers) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	f.calls = nil
	o = f.options(t)
	o.AcceptBlockers = true
	if r, err = Rehearse(t.Context(), f.steps(), o); err != nil || states(r) != "done done done done done done" || !strings.Contains(r.Commands[2], "--accept-blockers") {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestRehearseInvalid(t *testing.T) {
	f := &fake{dry: dryrun.Report{Verdict: "invalid"}}
	o := f.options(t)
	o.AcceptBlockers = true
	r, err := Rehearse(t.Context(), f.steps(), o)
	if err != nil || r.ExitCode() != 3 || states(r) != "done failed not-run not-run not-run not-run" {
		t.Fatalf("%+v %v", r, err)
	}
}

// The org's session can expire between the two extracts.
func TestRehearseDeltaExtractFails(t *testing.T) {
	f := &fake{deltaErr: fmt.Errorf("%w; sign in again", extract.ErrUnauthorized)}
	o := f.options(t)
	r, err := Rehearse(t.Context(), f.steps(), o)
	if err != nil || r.ExitCode() != 1 || states(r) != "done done done failed not-run not-run" || r.Window.Complete || r.Steps[3].Error != extract.ErrUnauthorized.Error() || !errors.Is(r.Steps[3].Err, extract.ErrUnauthorized) {
		t.Fatalf("%+v %v", r, err)
	}
	b, err := os.ReadFile(filepath.Join(o.Out, "rehearsal.md"))
	if err != nil || !strings.Contains(string(b), extract.ErrUnauthorized.Error()) {
		t.Fatal(string(b), err)
	}
}

func TestRehearseLossesGoOn(t *testing.T) {
	lost := load.Result{Exit: 4, Report: load.Report{Objects: []load.ObjectCounts{
		{Object: "Contact", Failed: map[string]int64{"REQUIRED_FIELD_MISSING": 2}, Skipped: map[string]int64{"reference-unresolved": 1}}}}}
	f := &fake{loads: []load.Result{lost, lost}, diff: reconcile.Result{Exit: 4, Report: reconcile.Report{Unexplained: 3, Explained: 1,
		Objects: []reconcile.ObjectResult{{Object: "Contact", Codes: map[string]int64{"value-differs": 3}}}}}}
	r, err := Rehearse(t.Context(), f.steps(), f.options(t))
	if err != nil || states(r) != "done done done-with-losses done done-with-losses done-with-losses" || r.ExitCode() != 4 {
		t.Fatalf("%s %v", states(r), err)
	}
	if r.Failed["REQUIRED_FIELD_MISSING"] != 4 || r.Skipped["reference-unresolved"] != 2 || r.Unexplained != 3 || r.Explained != 1 || r.Differences["value-differs"] != 3 {
		t.Fatalf("%+v", r)
	}
}

func TestRehearseCancelled(t *testing.T) {
	f := &fake{}
	ctx, cancel := context.WithCancel(t.Context())
	s := f.steps()
	s.Load = func(ctx context.Context, _, _ string, _ func(string, string)) (load.Result, error) {
		cancel()
		return load.Result{Exit: 1}, ctx.Err()
	}
	o := f.options(t)
	r, err := Rehearse(ctx, s, o)
	if err != nil || states(r) != "done done failed not-run not-run not-run" || r.ExitCode() != 1 {
		t.Fatalf("%s %v", states(r), err)
	}
	if _, err := os.Stat(filepath.Join(o.Out, "rehearsal.json")); err != nil {
		t.Fatal(err)
	}
}

// Reports are shared, and a database error can quote a record's value.
func TestRehearseKeepsValuesOutOfReports(t *testing.T) {
	f := &fake{loadErr: fmt.Errorf("records phase: row 12: %w", &pgconn.PgError{Code: "22P02", Message: `invalid input syntax: "jane@private.example"`})}
	o := f.options(t)
	r, err := Rehearse(t.Context(), f.steps(), o)
	if err != nil || r.ExitCode() != 1 || !strings.Contains(r.Steps[2].Err.Error(), "jane@") {
		t.Fatalf("%+v %v", r, err)
	}
	for _, name := range []string{"rehearsal.md", "rehearsal.json"} {
		b, err := os.ReadFile(filepath.Join(o.Out, name))
		if err != nil || strings.Contains(string(b), "jane") || !strings.Contains(string(b), "22P02") {
			t.Errorf("%s: %s %v", name, b, err)
		}
	}
}

func TestRehearseDeltaBlockers(t *testing.T) {
	f := &fake{loads: []load.Result{{}, {Exit: 2, Blockers: map[string]int{"field-absent": 2}}}}
	s, n := f.steps(), 0
	inner := s.Load
	s.Load = func(ctx context.Context, in, out string, observe func(string, string)) (load.Result, error) {
		if n++; n == 2 {
			f.loadErr = load.ErrDryRunBlocked
		}
		return inner(ctx, in, out, observe)
	}
	r, err := Rehearse(t.Context(), s, f.options(t))
	if err != nil || r.ExitCode() != 2 || len(r.Blockers) != 0 || len(r.DeltaBlockers) != 1 || r.DeltaBlockers["field-absent"] != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	var b strings.Builder
	if err := r.WriteMarkdown(&b); err != nil || !strings.Contains(b.String(), "| `field-absent` | 2 |") || !strings.Contains(b.String(), "- [ ] No blockers") {
		t.Fatal(b.String(), err)
	}
}
