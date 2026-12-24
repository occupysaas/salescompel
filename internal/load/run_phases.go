package load

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/dryrun"
)

var (
	// ErrDryRunInvalid means the dry run found the input invalid (exit 3).
	ErrDryRunInvalid = errors.New("load: the dry run found the input invalid")
	// ErrDryRunBlocked means the dry run is blocked and blockers weren't
	// accepted (exit 2).
	ErrDryRunBlocked = errors.New("load: the dry run is blocked; give --accept-blockers to load anyway")
)

// dryRunReportPath is where the dry run's report sits under --out.
const dryRunReportPath = "dry-run/report.json"

// Result is a load's outcome: the run, its report, and the exit code.
type Result struct {
	Run    Run
	Report Report
	Exit   int
	// Blockers counts the dry run's blockers by code, also when they stopped
	// the load.
	Blockers map[string]int
}

// Run runs the load's phases in order (spec "Run lifecycle and resume"),
// resuming an unfinished run of the same input from its first incomplete
// phase. dry runs the dry run; deploy deploys a metadata ZIP. The reports
// are rewritten in Options.Out after every phase. Exit is 0 or 4 for a
// complete load, 0 for a duplicate delta, 2 or 3 for a refusal, 5 for
// another input's unfinished run, and 1 otherwise.
func (l *Loader) Run(ctx context.Context, dry func(context.Context) (dryrun.Report, error), deploy DeployFunc) (Result, error) {
	res := Result{Exit: 1}
	if l.in == nil {
		in, err := bundle.Open(l.opts.Inputs, l.opts.Limits)
		if err != nil {
			return res, err
		}
		defer in.Close()
		l.in = in
	}
	hash, err := InputHash(l.in, l.opts.Metadata)
	if err != nil {
		return res, err
	}
	org, warned := SourceOrg(l.opts.SourceOrg, l.in)
	if warned {
		l.progress("warning: the source org is unknown; give --source-org to name it\n")
	}
	if err := l.resolveActor(ctx); err != nil {
		return res, err
	}
	// Another input's unfinished run is exit 5 before anything else. The
	// tenant's lock comes next, before the dry run: a second process with
	// the same input is refused (exit 1) without touching the running
	// load's dry-run report. A refused dry run leaves no run behind, so it
	// runs before the run opens unless the run it would resume is past it.
	pending, err := l.unfinishedRun(ctx)
	if err != nil {
		return res, err
	}
	if pending != nil && pending.InputHash != hash {
		res.Exit = 5
		return res, ErrOtherRun
	}
	unlock, err := LockTenant(ctx, l.db, l.opts.Tenant)
	if err != nil {
		return res, err
	}
	defer unlock()
	if pending, err = l.unfinishedRun(ctx); err != nil { // as it is now we hold the lock
		return res, err
	}
	if pending != nil && pending.InputHash != hash {
		res.Exit = 5
		return res, ErrOtherRun
	}
	if pending != nil && l.isDelta() {
		// The chain was checked when the run opened; a resume keeps its policy.
		l.delta, err = l.resumedChain(ctx, pending)
	} else {
		l.delta, err = l.checkChain(ctx)
	}
	if err != nil {
		switch {
		case errors.Is(err, ErrDeltaAlreadyLoaded):
			res.Exit = 0
		case errors.Is(err, ErrDeltaOutOfOrder), errors.Is(err, ErrDeltaNeedsBaseRun):
			res.Exit = 3
		}
		return res, err
	}
	// A duplicate writes nothing, even when the previous report still exists.
	if l.opts.CheckReport != nil {
		if err := l.opts.CheckReport(); err != nil {
			return res, err
		}
	}
	var report *dryrun.Report
	if pending == nil || !pending.Done("dry-run") {
		report, res.Exit, err = l.gate(ctx, dry)
		res.Blockers = blockers(report)
		if err != nil {
			return res, err
		}
	}
	opts := l.opts
	opts.BaseRun, opts.retryOf = l.delta.BaseRun, l.delta.RetryOf
	run, err := openRunLocked(ctx, l.db, opts.Tenant, hash, org, l.actor.username, opts, l.in)
	if errors.Is(err, ErrOtherRun) {
		res.Exit = 5
	}
	if err != nil {
		return res, err
	}
	l.run = run
	if err = l.phases(ctx, report, dry, deploy); err != nil {
		res.Exit = 1
		// Best effort, so a stopped run still has up-to-date reports.
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if r, rerr := l.writeReports(wctx); rerr == nil {
			res.Report = r
		}
		res.Run = *l.run
		return res, err
	}
	res.Run = *l.run
	if res.Report, err = l.writeReports(ctx); err != nil {
		res.Exit = 1
		return res, err
	}
	res.Exit = res.Report.ExitCode()
	return res, nil
}

// phases runs every incomplete phase, writing the reports after each.
func (l *Loader) phases(ctx context.Context, report *dryrun.Report, dry func(context.Context) (dryrun.Report, error), deploy DeployFunc) error {
	steps := []struct {
		name string
		run  func(context.Context) error
	}{
		{"dry-run", func(ctx context.Context) error { return l.recordDryRun(ctx, report, dry) }},
		{"metadata", func(ctx context.Context) error { return l.deployMetadata(ctx, deploy) }},
		{"users", l.loadUsers},
		{"records", l.loadRecords},
		{phaseReferences, l.loadReferences},
		{phaseDeletions, l.loadDeletions},
		{phaseFiles, l.loadFiles},
		{phaseDerived, l.runDerived},
		{"complete", func(ctx context.Context) error {
			return withTenant(ctx, l.db, l.run.Tenant, func(tx pgx.Tx) error { return l.run.CompletePhase(ctx, tx, "complete") })
		}},
	}
	for _, s := range steps {
		if l.run.Done(s.name) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.run(ctx); err != nil {
			return fmt.Errorf("%s phase: %w", s.name, err)
		}
		l.committed(s.name, "", "phase "+s.name+" done\n")
		if _, err := l.writeReports(ctx); err != nil {
			return err
		}
	}
	return nil
}

// unfinishedRun is the tenant's unfinished run, or nil when there is none.
func (l *Loader) unfinishedRun(ctx context.Context) (*Run, error) {
	var run *Run
	err := withTenant(ctx, l.db, l.opts.Tenant, func(tx pgx.Tx) error {
		r, err := scanRun(tx.QueryRow(ctx, "SELECT "+runColumns+" FROM sc_load.runs WHERE tenant_id=$1 AND state='running'", l.opts.Tenant))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		run = r
		return err
	})
	return run, err
}

// gate runs the dry run and refuses an invalid input or, without
// --accept-blockers, a blocked one.
func (l *Loader) gate(ctx context.Context, dry func(context.Context) (dryrun.Report, error)) (*dryrun.Report, int, error) {
	r, err := dry(ctx)
	if err != nil {
		return nil, 1, err
	}
	switch {
	case r.Verdict == "invalid":
		return &r, 3, ErrDryRunInvalid
	case r.Verdict == "blocked" && !l.opts.AcceptBlockers:
		return &r, 2, ErrDryRunBlocked
	}
	return &r, 1, nil
}

// blockers counts report's blockers by code.
func blockers(report *dryrun.Report) map[string]int {
	counts := map[string]int{}
	if report != nil {
		for _, it := range report.Items {
			if it.Severity == dryrun.Blocker {
				counts[it.Code]++
			}
		}
	}
	return counts
}

// recordDryRun completes the dry-run phase, storing the verdict, the
// report's path and the accepted blocker counts on the run.
func (l *Loader) recordDryRun(ctx context.Context, report *dryrun.Report, dry func(context.Context) (dryrun.Report, error)) error {
	if report == nil {
		r, _, err := l.gate(ctx, dry)
		if err != nil {
			return err
		}
		report = r
	}
	accepted := map[string]int{}
	if report.Verdict == "blocked" {
		accepted = blockers(report)
	}
	acceptedJSON, err := json.Marshal(accepted)
	if err != nil {
		return err
	}
	opts, err := json.Marshal(map[string]string{"dryRunVerdict": report.Verdict, "dryRunReport": dryRunReportPath})
	if err != nil {
		return err
	}
	return withTenant(ctx, l.db, l.run.Tenant, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE sc_load.runs SET accepted_blockers=$3,options=options||$4::jsonb WHERE tenant_id=$1 AND id=$2",
			l.run.Tenant, l.run.ID, acceptedJSON, opts); err != nil {
			return err
		}
		return l.run.CompletePhase(ctx, tx, "dry-run")
	})
}

// LeftOut is a metadata component the deploy refused, which a load with
// accepted blockers goes on without.
type LeftOut struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	File    string `json:"file"`
	Problem string `json:"problem"`
}

// DeployFunc deploys a metadata ZIP and returns what it left out.
type DeployFunc func(ctx context.Context, zip []byte) ([]LeftOut, error)

// deployMetadata completes the metadata phase: it deploys the metadata ZIP
// (--metadata, else a bundle's own) unless --skip-metadata, then checks
// that the reloaded catalog gives a load order.
func (l *Loader) deployMetadata(ctx context.Context, deploy DeployFunc) error {
	leftOut := []LeftOut{}
	if !l.opts.SkipMetadata && deploy != nil {
		zip := l.in.Metadata
		if l.opts.Metadata != "" {
			var err error
			if zip, err = os.ReadFile(l.opts.Metadata); err != nil {
				return err
			}
		}
		if len(zip) > 0 {
			var err error
			if leftOut, err = deploy(ctx, zip); err != nil {
				return err
			}
			if len(leftOut) > 0 {
				l.progress(fmt.Sprintf("metadata: %d components left out, see the load report\n", len(leftOut)))
			}
		}
	}
	if _, _, err := l.buildPlan(ctx); err != nil {
		return err
	}
	opts, err := json.Marshal(map[string][]LeftOut{"metadataLeftOut": leftOut})
	if err != nil {
		return err
	}
	return withTenant(ctx, l.db, l.run.Tenant, func(tx pgx.Tx) error {
		if len(leftOut) > 0 {
			if _, err := tx.Exec(ctx, "UPDATE sc_load.runs SET options=options||$3::jsonb WHERE tenant_id=$1 AND id=$2", l.run.Tenant, l.run.ID, opts); err != nil {
				return err
			}
		}
		return l.run.CompletePhase(ctx, tx, "metadata")
	})
}

// writeReports rebuilds the report from the database and writes it to
// Options.Out (nothing is written without one).
func (l *Loader) writeReports(ctx context.Context) (Report, error) {
	r, err := BuildReport(ctx, l.db, l.run)
	if err != nil || l.opts.Out == "" {
		return r, err
	}
	return r, WriteReports(l.opts.Out, r, RunOutcomes(ctx, l.db, l.run))
}

// committed reports a committed part of object, or with no object the end of
// phase: to Options.Observe, and as a
// progress line.
func (l *Loader) committed(phase, object, line string) {
	if l.opts.Observe != nil {
		l.opts.Observe(phase, object)
	}
	l.progress(line)
}

func (l *Loader) progress(s string) {
	if l.opts.Progress != nil {
		fmt.Fprint(l.opts.Progress, s)
	}
}
