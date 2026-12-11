package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"salescompel/internal/extract"
	"salescompel/internal/platform"
	"strings"
	"syscall"
	"time"
)

const exportUsage = "usage: salescompel export --tenant <tenant> --out <dir> [--as <username>] [--api-version 65.0] [--objects A,B] [--no-data] [--no-metadata] [--no-files] [--force]"

func runExport(ctx context.Context, o platform.ExportOptions) (extract.Summary, error) {
	open, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if !o.Extract.NoMetadata {
		url := os.Getenv("MIGRATION_DATABASE_URL")
		if url == "" {
			return extract.Summary{}, errors.New("set MIGRATION_DATABASE_URL to export metadata or use --no-metadata")
		}
		operator, err := platform.OpenOperator(open, url)
		if err != nil {
			return extract.Summary{}, err
		}
		defer operator.Close()
		o.MetadataOperator = operator
	}
	s, err := platform.OpenRuntime(open, platform.StoreConfig{RecordsURL: os.Getenv("DATABASE_URL"), IdentityURL: os.Getenv("AUTH_DATABASE_URL")})
	if err != nil {
		return extract.Summary{}, err
	}
	defer s.Close()
	return s.Export(ctx, o)
}

func exportCommand(args []string, stdout, stderr io.Writer, run func(context.Context, platform.ExportOptions) (extract.Summary, error)) error {
	var o platform.ExportOptions
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.Tenant, "tenant", "", "tenant")
	fs.StringVar(&o.As, "as", "", "acting username")
	fs.StringVar(&o.Extract.Out, "out", "", "output directory")
	fs.StringVar(&o.Extract.APIVersion, "api-version", "65.0", "API version")
	objects := fs.String("objects", "", "comma-separated objects")
	fs.BoolVar(&o.Extract.NoData, "no-data", false, "skip data")
	fs.BoolVar(&o.Extract.NoMetadata, "no-metadata", false, "skip metadata")
	fs.BoolVar(&o.Extract.NoFiles, "no-files", false, "skip files")
	fs.BoolVar(&o.Extract.Force, "force", false, "replace output")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || o.Tenant == "" || o.Extract.Out == "" {
		return errors.New(exportUsage)
	}
	for _, n := range strings.Split(*objects, ",") {
		if n = strings.TrimSpace(n); n != "" {
			o.Extract.Objects = append(o.Extract.Objects, n)
		}
	}
	o.Extract.Progress = stderr
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	sum, err := run(ctx, o)
	if errors.Is(err, extract.ErrUnauthorized) {
		return errors.New(sessionExpiredHint)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Wrote %s: %d objects, %d rows, %d files, %d metadata components, %d inaccessible\n", sum.Path, sum.Objects, sum.Rows, sum.Files, sum.Components, sum.Inaccessible)
	return nil
}
