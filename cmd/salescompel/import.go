package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"salescompel/internal/buildinfo"
	"salescompel/internal/bundle"
	"salescompel/internal/dryrun"
	"salescompel/internal/platform"
)

const importUsage = "usage: salescompel import dry-run --tenant <tenant> [--metadata <zip>] [--out <dir>] [--force] [--namespace <ns>] [--base <bundle>] <input>..."

// exitError carries a process exit code out of dispatch.
type exitError struct{ code int }

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

type dryRunFunc func(context.Context, platform.DryRunOptions) (dryrun.Report, error)

type importArgs struct {
	opts  platform.DryRunOptions
	out   string
	force bool
}

func parseImport(args []string) (importArgs, error) {
	var a importArgs
	if len(args) < 2 || args[1] != "dry-run" {
		return a, errors.New(importUsage)
	}
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	tenant := fs.String("tenant", "", "tenant")
	metadataPath := fs.String("metadata", "", "metadata ZIP")
	outDir := fs.String("out", "./dry-run-report", "report directory")
	force := fs.Bool("force", false, "overwrite an existing report")
	namespace := fs.String("namespace", "", "package namespace")
	maxEntry := fs.Int64("max-entry-size", bundle.DefaultLimits.MaxEntry, "largest data entry in bytes")
	base := fs.String("base", "", "the bundle a delta continues")
	if err := fs.Parse(args[2:]); err != nil || *tenant == "" || fs.NArg() == 0 || *maxEntry <= 0 {
		return a, errors.New(importUsage)
	}
	limits := bundle.DefaultLimits
	limits.MaxEntry = *maxEntry
	a.opts = platform.DryRunOptions{Tenant: *tenant, Inputs: fs.Args(), Metadata: *metadataPath, Namespace: *namespace, Limits: limits, Base: *base}
	a.out, a.force = *outDir, *force
	return a, nil
}

// importCommand runs `salescompel import dry-run` against an open store. The
// exit code is 0, 2 or 3 for the verdicts; errors mean exit 1.
func importCommand(ctx context.Context, s *platform.Store, args []string, out io.Writer) (int, error) {
	return importWith(ctx, s.DryRun, args, out)
}

func importWith(ctx context.Context, run dryRunFunc, args []string, out io.Writer) (int, error) {
	a, err := parseImport(args)
	if err != nil {
		return 1, err
	}
	return executeImport(ctx, run, a, out)
}

// importEntry validates the flags, then opens the operator store. It has no
// timeout: a dry run over a large export takes as long as it takes. It
// installs no signal handler, so Ctrl-C ends the process at once: the run is
// read-only and the reports are written by rename, so nothing is left half
// done.
func importEntry(args []string, out io.Writer) (int, error) {
	if len(args) > 1 && args[1] == "reconcile" {
		return reconcileEntry(args, out)
	}
	if len(args) > 1 && args[1] == "load" {
		return loadEntry(args, out)
	}
	a, err := parseImport(args)
	if err != nil {
		return 1, err
	}
	ctx := context.Background()
	s, err := platform.OpenOperator(ctx, os.Getenv("MIGRATION_DATABASE_URL"))
	if err != nil {
		return 1, err
	}
	defer s.Close()
	return executeImport(ctx, s.DryRun, a, out)
}

func executeImport(ctx context.Context, run dryRunFunc, a importArgs, out io.Writer) (int, error) {
	jsonPath := filepath.Join(a.out, "report.json")
	if _, err := os.Stat(jsonPath); err == nil && !a.force {
		return 1, fmt.Errorf("%s exists; use --force to overwrite", jsonPath)
	}
	a.opts.Version, a.opts.Commit = buildInfo()
	a.opts.Now = time.Now()
	report, err := run(ctx, a.opts)
	if err != nil {
		return 1, err
	}
	if err = os.MkdirAll(a.out, 0o755); err != nil {
		return 1, err
	}
	mdPath := filepath.Join(a.out, "report.md")
	if err = writeAtomic(jsonPath, report.WriteJSON); err != nil {
		return 1, err
	}
	if err = writeAtomic(mdPath, func(w io.Writer) error { return report.WriteMarkdown(w, a.opts.Commit) }); err != nil {
		return 1, err
	}
	writeSummary(out, report, jsonPath, mdPath)
	return report.ExitCode(), nil
}

// buildInfo is the version and commit reports name: those the release build
// set, or what Go recorded for any other build.
func buildInfo() (version, commit string) {
	if buildinfo.Version != "" {
		return buildinfo.Version, buildinfo.Commit
	}
	version = "dev"
	if bi, ok := debug.ReadBuildInfo(); ok {
		if v := bi.Main.Version; v != "" && v != "(devel)" {
			version = v
		}
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" {
				commit = s.Value
			}
		}
	}
	return version, commit
}

// writeAtomic writes to a temp file next to path, then renames it, so the
// file is complete or absent.
func writeAtomic(path string, write func(io.Writer) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = write(f); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Chmod(f.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func writeSummary(out io.Writer, r dryrun.Report, jsonPath, mdPath string) {
	counts := map[string]int{}
	invalid := 0
	for _, it := range r.Items {
		if it.Classification == dryrun.Invalid {
			invalid++
		}
		if it.Severity == dryrun.Blocker {
			counts[it.Code]++
		}
	}
	codes := make([]string, 0, len(counts))
	for c := range counts {
		codes = append(codes, c)
	}
	slices.SortFunc(codes, func(a, b string) int {
		if counts[a] != counts[b] {
			return counts[b] - counts[a]
		}
		return strings.Compare(a, b)
	})
	if len(codes) > 5 {
		codes = codes[:5]
	}
	fmt.Fprintf(out, "Verdict: %s\n", r.Verdict)
	fmt.Fprintf(out, "Blockers %d · Warnings %d · Info %d · Invalid %d\n", r.Counts["blocker"], r.Counts["warning"], r.Counts["info"], invalid)
	if len(codes) > 0 {
		fmt.Fprintln(out, "Top blockers:")
		for _, c := range codes {
			fmt.Fprintf(out, "  %s (%d)\n", c, counts[c])
		}
	}
	fmt.Fprintf(out, "Report: %s\n        %s\n", mdPath, jsonPath)
}
