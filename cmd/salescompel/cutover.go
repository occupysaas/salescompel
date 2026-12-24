package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"salescompel/internal/bundle"
	"salescompel/internal/cutover"
	"salescompel/internal/extract"
	"salescompel/internal/platform"
)

const cutoverUsage = "usage: salescompel cutover rehearse --tenant <new tenant> (--sf-org <alias> | --instance-url <url> | <full bundle> [<delta bundle>]) [--api-version 65.0] [--accept-blockers] [--out <dir>] [--force]\n" +
	"       salescompel cutover cleanup --tenant <tenant> --confirm <the same tenant>\n" +
	"The access token is read from SALESCOMPEL_SOURCE_TOKEN when --instance-url is used."

// defaultAPIVersion is the one that extract uses too.
const defaultAPIVersion = "65.0"

type rehearseArgs struct {
	opts                        cutover.Options
	instance, sfOrg, apiVersion string
	force                       bool
}

func parseRehearse(args []string) (rehearseArgs, error) {
	var a rehearseArgs
	fs := flag.NewFlagSet("cutover rehearse", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&a.opts.Tenant, "tenant", "", "staging tenant to create")
	fs.StringVar(&a.opts.Out, "out", "./cutover-rehearsal", "output directory")
	fs.BoolVar(&a.opts.AcceptBlockers, "accept-blockers", false, "go on although the dry run is blocked")
	fs.StringVar(&a.instance, "instance-url", "", "org instance URL")
	fs.StringVar(&a.sfOrg, "sf-org", "", "Salesforce CLI org alias")
	fs.StringVar(&a.apiVersion, "api-version", defaultAPIVersion, "API version")
	fs.BoolVar(&a.force, "force", false, "replace an earlier rehearsal's output")
	sources := 0
	err := fs.Parse(args)
	for name, value := range map[string]string{"--sf-org": a.sfOrg, "--instance-url": a.instance} {
		if value != "" {
			sources++
			a.opts.SourceArgs = []string{name, value}
		}
	}
	if fs.NArg() > 0 {
		sources++
	}
	if err != nil || a.opts.Tenant == "" || a.opts.Out == "" || sources != 1 || fs.NArg() > 2 {
		return a, errors.New(cutoverUsage)
	}
	if a.instance != "" {
		// Only the origin: a pasted sign-in link holds a session, and the
		// report repeats these arguments.
		u, err := url.Parse(a.instance)
		if err != nil || u.Hostname() == "" || u.User != nil {
			return a, errors.New("the instance URL is not valid; give it like https://example.my.salesforce.com")
		}
		a.instance = u.Scheme + "://" + u.Host
		a.opts.SourceArgs[1] = a.instance
	}
	if a.opts.SourceArgs != nil && a.apiVersion != defaultAPIVersion {
		a.opts.SourceArgs = append(a.opts.SourceArgs, "--api-version", a.apiVersion)
	}
	a.opts.Full, a.opts.Delta = fs.Arg(0), fs.Arg(1)
	return a, nil
}

func parseCleanup(args []string) (string, error) {
	fs := flag.NewFlagSet("cutover cleanup", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	tenant := fs.String("tenant", "", "tenant to delete")
	confirm := fs.String("confirm", "", "the tenant again")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *tenant == "" || *confirm == "" {
		return "", errors.New(cutoverUsage)
	}
	if *confirm != *tenant {
		return "", errors.New("--confirm must repeat the tenant's name exactly; nothing was deleted")
	}
	return *tenant, nil
}

// check refuses what would fail later, before a tenant is created.
func (a rehearseArgs) check(ctx context.Context) error {
	report := filepath.Join(a.opts.Out, "rehearsal.json")
	if _, err := os.Stat(report); err == nil && !a.force {
		return fmt.Errorf("%s exists; use --force to overwrite", report)
	}
	if a.opts.Full == "" {
		_, err := sourceClient(ctx, a.instance, a.sfOrg, a.apiVersion)
		return err
	}
	if _, err := os.Stat(a.opts.Full); err != nil {
		return err
	}
	if a.opts.Delta != "" {
		m, _, err := bundle.ReadManifest(a.opts.Delta)
		if err != nil || m.Delta == nil {
			return fmt.Errorf("%s is not a delta bundle; make one with salescompel extract --since %s", a.opts.Delta, a.opts.Full)
		}
		// The loader would refuse it, but only after the full load.
		_, sum, err := bundle.ReadManifest(a.opts.Full)
		if err != nil || m.Delta.Base == nil || m.Delta.Base.ManifestSHA256 != sum {
			return fmt.Errorf("the delta %s doesn't continue %s; make one with salescompel extract --since %s", a.opts.Delta, a.opts.Full, a.opts.Full)
		}
	}
	return nil
}

// extract writes a bundle to out, or a delta since the bundle base. It signs
// in anew each time: a session may end while a full copy is loaded.
func (a rehearseArgs) extract(ctx context.Context, base, out string, progress io.Writer) error {
	var delta *extract.Delta
	if base != "" {
		var err error
		if delta, err = extract.DeltaFrom(base); err != nil {
			return err
		}
	}
	clean, err := extract.PrepareOut(out, a.force)
	if err != nil {
		return err
	}
	c, err := sourceClient(ctx, a.instance, a.sfOrg, a.apiVersion)
	if err != nil {
		return err
	}
	_, err = extract.Run(ctx, c, extract.Options{Out: clean, Force: a.force, APIVersion: a.apiVersion, Now: time.Now(), Progress: progress, Delta: delta, NoResume: true})
	return explainExtract(err)
}

// cutoverEntry runs `salescompel cutover`. It has no timeout: a rehearsal
// takes as long as the cutover.
func cutoverEntry(args []string, out, errw io.Writer) (int, error) {
	if len(args) < 2 || args[1] != "rehearse" && args[1] != "cleanup" {
		return 1, errors.New(cutoverUsage)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() { <-ctx.Done(); stop() }() // a second Ctrl-C ends the process at once
	if args[1] == "cleanup" {
		tenant, err := parseCleanup(args[2:])
		if err != nil {
			return 1, err
		}
		s, err := platform.OpenOperator(ctx, os.Getenv("MIGRATION_DATABASE_URL"))
		if err != nil {
			return 1, err
		}
		defer s.Close()
		if err := s.DeleteRehearsalTenant(ctx, tenant); err != nil {
			return 1, err
		}
		fmt.Fprintf(out, "Deleted the rehearsal tenant %s with its users, records, files and custom fields. The bundles and reports on disk stay.\n", tenant)
		return 0, nil
	}
	a, err := parseRehearse(args[2:])
	if err != nil {
		return 1, err
	}
	if err := a.check(ctx); err != nil {
		return 1, err
	}
	s, err := platform.OpenOperator(ctx, os.Getenv("MIGRATION_DATABASE_URL"))
	if err != nil {
		return 1, err
	}
	defer s.Close()
	return rehearse(ctx, s, a, out, errw)
}

func rehearse(ctx context.Context, s *platform.Store, a rehearseArgs, out, errw io.Writer) (int, error) {
	tenant := a.opts.Tenant
	if _, err := s.CreateRehearsalTenant(ctx, tenant); err != nil {
		return 1, err
	}
	fmt.Fprintf(errw, "created the staging tenant %s; its flows and email are off\n", tenant)
	version, commit := buildInfo()
	a.opts.Version, a.opts.Now = version, time.Now
	steps := s.RehearsalSteps(platform.RehearsalOptions{Tenant: tenant, AcceptBlockers: a.opts.AcceptBlockers, Progress: errw, Version: version, Commit: commit})
	steps.Extract = func(ctx context.Context, dir string) error { return a.extract(ctx, "", dir, errw) }
	steps.DeltaExtract = func(ctx context.Context, base, dir string) error { return a.extract(ctx, base, dir, errw) }
	r, err := cutover.Rehearse(ctx, steps, a.opts)
	if err != nil {
		return 1, err
	}
	for _, st := range r.Steps {
		fmt.Fprintf(out, "%-14s %s\n", st.Name, st.State)
		if st.Err != nil {
			fmt.Fprintf(errw, "SalesCompel: %s: %v\n", st.Name, st.Err)
		}
	}
	fmt.Fprintf(out, "Report: %s\nWhen you are done with the tenant: salescompel cutover cleanup --tenant %s --confirm %s\n", filepath.Join(a.opts.Out, "rehearsal.md"), tenant, tenant)
	return r.ExitCode(), nil
}
