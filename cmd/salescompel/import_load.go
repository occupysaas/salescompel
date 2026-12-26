package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"salescompel/internal/bundle"
	"salescompel/internal/credkeys"
	"salescompel/internal/load"
	"salescompel/internal/platform"
)

const loadUsage = "usage: salescompel import load --tenant <tenant> [--as <username>] [--metadata <zip>] [--users <csv>] [--source-org <id>] [--on-conflict keep|overwrite] [--base-run <run id>] [--accept-blockers] [--skip-metadata] [--validation-rules skip|run] [--out <dir>] [--force] [--namespace <ns>] <input>... | --status | --abandon"

// loadStore is the part of the platform store the command uses.
type loadStore interface {
	Load(context.Context, platform.LoadOptions) (load.Result, error)
	LoadStatus(ctx context.Context, tenant string) (*load.Run, load.Report, error)
	LoadAbandon(ctx context.Context, tenant string) error
}

type loadArgs struct {
	opts            platform.LoadOptions
	force           bool
	status, abandon bool
	// deltaFlags lists the delta-only flags given, to warn when the input
	// turns out to be a full bundle.
	deltaFlags []string
}

func parseLoad(args []string) (loadArgs, error) {
	var a loadArgs
	fs := flag.NewFlagSet("import load", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	tenant := fs.String("tenant", "", "tenant")
	as := fs.String("as", "", "acting user")
	metadataPath := fs.String("metadata", "", "metadata ZIP")
	users := fs.String("users", "", "user mapping CSV")
	sourceOrg := fs.String("source-org", "", "source org ID")
	onConflict := fs.String("on-conflict", "keep", "delta conflicts: keep or overwrite")
	baseRun := fs.String("base-run", "", "completed run the delta continues")
	accept := fs.Bool("accept-blockers", false, "load although the dry run is blocked")
	rules := fs.String("validation-rules", "skip", "validation rules: skip or run")
	skip := fs.Bool("skip-metadata", false, "do not deploy the metadata")
	outDir := fs.String("out", "./load-report", "report directory")
	force := fs.Bool("force", false, "overwrite an existing report")
	namespace := fs.String("namespace", "", "package namespace")
	maxEntry := fs.Int64("max-entry-size", bundle.DefaultLimits.MaxEntry, "largest data entry in bytes")
	status := fs.Bool("status", false, "print the latest run")
	abandon := fs.Bool("abandon", false, "abandon the unfinished run")
	if err := fs.Parse(args[2:]); err != nil || (*rules != "skip" && *rules != "run") || *tenant == "" || *maxEntry <= 0 || (*status && *abandon) {
		return a, errors.New(loadUsage)
	}
	if *onConflict != "keep" && *onConflict != "overwrite" {
		return a, errors.New(loadUsage)
	}
	if inputs := fs.NArg(); (*status || *abandon) == (inputs > 0) {
		return a, errors.New(loadUsage)
	}
	limits := bundle.DefaultLimits
	limits.MaxEntry = *maxEntry
	a.opts = platform.LoadOptions{Tenant: *tenant, ActingUser: *as, Metadata: *metadataPath, UsersFile: *users, SourceOrg: *sourceOrg,
		OnConflict: *onConflict, BaseRun: *baseRun,
		ValidationRules: *rules == "run", AcceptBlockers: *accept, SkipMetadata: *skip, Out: *outDir, Namespace: *namespace, Inputs: fs.Args(), Limits: limits}
	a.force, a.status, a.abandon = *force, *status, *abandon
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "on-conflict" || f.Name == "base-run" {
			a.deltaFlags = append(a.deltaFlags, "--"+f.Name)
		}
	})
	return a, nil
}

// loadEntry validates the flags, opens the operator store and runs the
// command. SIGINT and SIGTERM cancel the context: the loader stops after
// the current chunk commits, and the exit code is 1; rerun resumes.
func loadEntry(args []string, out io.Writer) (int, error) {
	a, err := parseLoad(args)
	if err != nil {
		return 1, err
	}
	// The deploy seals a legacy password with these keys. A malformed list
	// stops the command; the error names the variable, never its value.
	keys, err := credkeys.FromEnv()
	if err != nil {
		return 1, err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// After the first signal the default handling returns, so a second
	// Ctrl-C ends the process at once.
	go func() { <-ctx.Done(); stop() }()
	s, err := platform.OpenOperator(ctx, os.Getenv("MIGRATION_DATABASE_URL"))
	if err != nil {
		return 1, err
	}
	defer s.Close()
	s.SetCredentialKeys(keys)
	if err := s.WarnRehearsal(ctx, a.opts.Tenant, os.Stderr); err != nil {
		return 1, err
	}
	a.opts.Progress = os.Stderr
	a.opts.Version, a.opts.Commit = buildInfo()
	return loadWith(ctx, s, a, out, os.Stderr)
}

// loadWith runs one parsed command. Progress, warnings and refusals go to
// errw; out gets only the summary, which holds counts and paths, never
// record values. An error is exit 1; refusals with their own code (2, 3, 5)
// are printed and returned as the code with no error.
func loadWith(ctx context.Context, st loadStore, a loadArgs, out, errw io.Writer) (int, error) {
	switch {
	case a.abandon:
		if err := st.LoadAbandon(ctx, a.opts.Tenant); err != nil {
			return 1, err
		}
		fmt.Fprintln(out, "Abandoned the unfinished run, if there was one. Loaded records and their ID map rows stay.")
		return 0, nil
	case a.status:
		run, rep, err := st.LoadStatus(ctx, a.opts.Tenant)
		if errors.Is(err, load.ErrNoRun) {
			return 1, errors.New("no load has run for this tenant")
		}
		if err != nil {
			return 1, err
		}
		writeLoadSummary(out, *run, rep, "")
		return 0, nil
	}
	a.opts.CheckReport = a.checkReportFree
	if a.opts.Progress == nil {
		a.opts.Progress = errw
	}
	res, err := st.Load(ctx, a.opts)
	if err != nil {
		if errors.Is(err, load.ErrDeltaAlreadyLoaded) {
			fmt.Fprintln(out, "The delta is already loaded.")
			return 0, nil
		}
		if errors.Is(err, load.ErrDeltaOutOfOrder) || errors.Is(err, load.ErrDeltaNeedsBaseRun) {
			fmt.Fprintf(errw, "SalesCompel: %v\n", err)
			return 3, nil
		}
		switch res.Exit {
		case 2, 3:
			fmt.Fprintf(errw, "SalesCompel: %v\nDry-run report: %s\n", err, filepath.Join(a.opts.Out, "dry-run", "report.md"))
			return res.Exit, nil
		case 5:
			fmt.Fprintf(errw, "SalesCompel: %v; use --status to see it or --abandon to drop it\n", err)
			return 5, nil
		}
		if ctx.Err() != nil {
			fmt.Fprintln(errw, "stopped; rerun the same command to resume")
		}
		return 1, err
	}
	if res.Report.Delta == nil {
		for _, name := range a.deltaFlags {
			fmt.Fprintf(errw, "SalesCompel: warning: %s applies only to a delta; the input is a full bundle, so it was ignored\n", name)
		}
	}
	writeLoadSummary(out, res.Run, res.Report, a.opts.Out)
	return res.Exit, nil
}

// checkReportFree refuses to overwrite another run's report without
// --force. A run that resumes rewrites its own report.
func (a loadArgs) checkReportFree() error {
	path := filepath.Join(a.opts.Out, "load-report.json")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) || a.force {
		return nil
	}
	if err != nil {
		return err
	}
	var prev load.Report
	if json.Unmarshal(raw, &prev) == nil && prev.State == "running" && prev.Tenant == a.opts.Tenant {
		return nil
	}
	return fmt.Errorf("%s exists; use --force to overwrite", path)
}

// writeLoadSummary prints the run and per-object counts. Counts only.
func writeLoadSummary(w io.Writer, run load.Run, r load.Report, outDir string) {
	fmt.Fprintf(w, "Run %s: %s (phase %q, source org %s)\n", run.ID, run.State, run.Phase, run.SourceOrg)
	if d := r.Delta; d != nil {
		fmt.Fprintf(w, "Delta: updated %d, inserted %d, restored %d, deleted %d, delete not loaded %d, delete already deleted %d, unchanged %d, conflicts kept %d, overwritten %d, maybe deleted %d, deletion gaps %d\n",
			d.Updated, d.Inserted, d.Restored, d.Deleted, d.DeleteNotLoaded, d.DeleteAlreadyDeleted, d.Unchanged, d.ConflictsKept, d.ConflictsOverwritten, d.MaybeDeleted, len(d.DeletionGaps))
	}
	for _, o := range r.Objects {
		fmt.Fprintf(w, "  %s %s pass %d: %d rows, loaded %d, already loaded %d, skipped %d, failed %d\n",
			o.Object, o.Phase, o.Pass, o.InputRows, o.Loaded, o.Already, sum(o.Skipped), sum(o.Failed))
	}
	if outDir != "" {
		fmt.Fprintf(w, "Report: %s\n", filepath.Join(outDir, "load-report.md"))
	}
}

func sum(m map[string]int64) int64 {
	var n int64
	for _, v := range m {
		n += v
	}
	return n
}
