package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"salescompel/internal/bundle"
	"salescompel/internal/platform"
	"salescompel/internal/reconcile"
)

const reconcileUsage = "usage: salescompel import reconcile --tenant <tenant> [--source-org <id>] [--metadata <zip>] [--run <id>] [--base <bundle>]... [--out <dir>] [--force] [--namespace <ns>] [--max-entry-size <bytes>] <input>..."

func parseReconcile(args []string) (reconcile.Options, error) {
	o := reconcile.Options{Limits: bundle.DefaultLimits, Chunk: 200}
	fs := flag.NewFlagSet("import reconcile", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.Tenant, "tenant", "", "tenant")
	fs.StringVar(&o.SourceOrg, "source-org", "", "source org ID")
	fs.StringVar(&o.Metadata, "metadata", "", "metadata ZIP")
	fs.StringVar(&o.RunID, "run", "", "completed load run ID")
	fs.Func("base", "base bundle, repeat oldest first", func(path string) error {
		if path == "" {
			return errors.New(reconcileUsage)
		}
		o.Bases = append(o.Bases, path)
		return nil
	})
	fs.StringVar(&o.Out, "out", "./reconcile-report", "report directory")
	fs.BoolVar(&o.Force, "force", false, "overwrite an existing report")
	fs.StringVar(&o.Namespace, "namespace", "", "package namespace")
	fs.Int64Var(&o.Limits.MaxEntry, "max-entry-size", bundle.DefaultLimits.MaxEntry, "largest data entry in bytes")
	if err := fs.Parse(args[2:]); err != nil || o.Tenant == "" || o.Out == "" || fs.NArg() == 0 || o.Limits.MaxEntry <= 0 {
		return o, errors.New(reconcileUsage)
	}
	o.Inputs = fs.Args()
	return o, nil
}

func reconcileEntry(args []string, out io.Writer) (int, error) {
	o, err := parseReconcile(args)
	if err != nil {
		return 1, err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() { <-ctx.Done(); stop() }()
	s, err := platform.OpenOperator(ctx, os.Getenv("MIGRATION_DATABASE_URL"))
	if err != nil {
		return 1, err
	}
	defer s.Close()
	o.Progress = os.Stderr
	return reconcileWith(ctx, s.Reconcile, o, out, os.Stderr)
}

func reconcileWith(ctx context.Context, run func(context.Context, reconcile.Options) (reconcile.Result, error), o reconcile.Options, out, errw io.Writer) (int, error) {
	res, err := run(ctx, o)
	if ctx.Err() != nil {
		return 1, ctx.Err()
	}
	if err != nil {
		if res.Exit == 3 || res.Exit == 5 {
			fmt.Fprintf(errw, "SalesCompel: %v\n", err)
			return res.Exit, nil
		}
		return 1, err
	}
	if _, err := fmt.Fprintf(out, "reconcile: %s, %d unexplained, %d explained, report %s\n", res.Report.Mode, res.Report.Unexplained, res.Report.Explained, o.Out); err != nil {
		return 1, err
	}
	return res.Exit, nil
}
