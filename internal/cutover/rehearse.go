package cutover

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"time"

	"salescompel/internal/dryrun"
	"salescompel/internal/load"
	"salescompel/internal/reconcile"
)

// Steps are the parts of a cutover. Every out is the folder for the step's
// own bundle or report.
type Steps struct {
	Extract      func(ctx context.Context, out string) error
	DryRun       func(ctx context.Context, input, out string) (dryrun.Report, error)
	Load         func(ctx context.Context, input, out string, observe func(phase, object string)) (load.Result, error)
	DeltaExtract func(ctx context.Context, base, out string) error
	// Reconcile checks delta on top of base, or delta alone when base is "".
	Reconcile func(ctx context.Context, base, delta, out string) (reconcile.Result, error)
	// Span is how much time in the source a delta bundle covers, or 0 when
	// that is unknown.
	Span func(delta string) time.Duration
}

// Options say what to rehearse. Without Full, both bundles are extracted
// into Out.
type Options struct {
	Tenant, Out, Version string
	Full, Delta          string
	// SourceArgs are the extract command's arguments that name the org.
	SourceArgs     []string
	AcceptBlockers bool
	Now            func() time.Time
}

// Rehearse runs the steps in order and writes rehearsal.json and
// rehearsal.md in Out after each, so that a killed run leaves a report too.
// A step that fails ends the run, and the report says so. The error is only
// for a report that can't be written.
func Rehearse(ctx context.Context, s Steps, o Options) (Report, error) {
	r := New(o.Tenant, o.Version, o.SourceArgs, o.AcceptBlockers)
	r.StartedAt = o.Now().UTC().Format(time.RFC3339)
	var span time.Duration
	if err := r.write(o.Out); err != nil {
		return r, err
	}
	// run runs one step and reports whether the next may start.
	run := func(name string, step func(*Step) error) (bool, error) {
		var st *Step
		for i := range r.Steps {
			if r.Steps[i].Name == name {
				st = &r.Steps[i]
			}
		}
		start := o.Now()
		err := step(st)
		st.Seconds = o.Now().Sub(start).Seconds()
		switch {
		case err != nil && st.Exit == 2:
			st.State, st.Error = Blocked, err.Error()
		case err != nil:
			st.State, st.Error = Failed, err.Error()
			if st.Exit == 0 {
				st.Exit = 1
			}
		case st.State != NotRun: // set by the step
		case st.Exit == 4:
			st.State = DoneWithLosses
		default:
			st.State = Done
		}
		r.Window = Project(r.Steps, span)
		return st.finished(), r.write(o.Out)
	}
	loadStep := func(input, out string) func(*Step) error {
		return func(st *Step) error {
			clock := NewClock(o.Now)
			res, err := s.Load(ctx, input, filepath.Join(o.Out, out), clock.Observe)
			st.Exit, st.Objects = res.Exit, clock.Objects()
			for _, c := range res.Report.Objects {
				add(r.Failed, c.Failed)
				add(r.Skipped, c.Skipped)
			}
			return err
		}
	}

	full, delta := o.Full, o.Delta
	if full == "" {
		full, delta = filepath.Join(o.Out, "full"), filepath.Join(o.Out, "delta")
		if ok, err := run(StepExtract, func(*Step) error { return s.Extract(ctx, full) }); !ok || err != nil {
			return r, err
		}
	}
	if ok, err := run(StepDryRun, func(st *Step) error {
		rep, err := s.DryRun(ctx, full, filepath.Join(o.Out, "dry-run"))
		if err != nil {
			return err
		}
		for _, it := range rep.Items {
			if it.Severity == dryrun.Blocker {
				r.Blockers[it.Code]++
			}
		}
		switch code := rep.ExitCode(); {
		case code == 3:
			st.State, st.Exit = Failed, code
		case code == 2 && !o.AcceptBlockers:
			st.State, st.Exit = Blocked, code
		}
		return nil
	}); !ok || err != nil {
		return r, err
	}
	if ok, err := run(StepLoad, loadStep(full, "load")); !ok || err != nil {
		return r, err
	}
	if o.Full == "" {
		if ok, err := run(StepDeltaExtract, func(*Step) error { return s.DeltaExtract(ctx, full, delta) }); !ok || err != nil {
			return r, err
		}
	}
	base, last := "", full
	if delta != "" {
		base, last, span = full, delta, s.Span(delta)
		if ok, err := run(StepDeltaLoad, loadStep(delta, "delta-load")); !ok || err != nil {
			return r, err
		}
	}
	_, err := run(StepReconcile, func(st *Step) error {
		res, err := s.Reconcile(ctx, base, last, filepath.Join(o.Out, "reconcile"))
		st.Exit = res.Exit
		r.Unexplained, r.Explained = res.Report.Unexplained, res.Report.Explained
		for _, c := range res.Report.Objects {
			add(r.Differences, c.Codes)
		}
		return err
	})
	return r, err
}

func add(total, more map[string]int64) {
	for code, n := range more {
		total[code] += n
	}
}

// write writes both reports in dir, each through a temporary file.
func (r Report) write(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, body := range map[string]func(io.Writer) error{"rehearsal.json": r.WriteJSON, "rehearsal.md": r.WriteMarkdown} {
		if err := writeFile(filepath.Join(dir, name), body); err != nil {
			return err
		}
	}
	return nil
}

func writeFile(path string, body func(io.Writer) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := body(f); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(f.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
