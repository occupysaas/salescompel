package platform

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/cutover"
	"salescompel/internal/dryrun"
	"salescompel/internal/load"
	"salescompel/internal/reconcile"
)

// RehearsalOptions are the settings of a rehearsal's steps in the database.
type RehearsalOptions struct {
	Tenant          string
	AcceptBlockers  bool
	Progress        io.Writer
	Version, Commit string
}

// RehearsalSteps are the steps that need the database: the dry run, the
// loads and reconcile, as their own commands run them. The caller adds the
// two extracts when an org is the source.
func (s *Store) RehearsalSteps(o RehearsalOptions) cutover.Steps {
	return cutover.Steps{
		DryRun: func(ctx context.Context, input, out string) (dryrun.Report, error) {
			r, err := s.DryRun(ctx, DryRunOptions{Tenant: o.Tenant, Inputs: []string{input}, Limits: bundle.DefaultLimits,
				Version: o.Version, Commit: o.Commit, Now: time.Now()})
			if err != nil {
				return r, err
			}
			return r, writeDryRunReport(out, r, o.Commit)
		},
		Load: func(ctx context.Context, input, out string, observe func(string, string)) (load.Result, error) {
			return s.Load(ctx, LoadOptions{Tenant: o.Tenant, Inputs: []string{input}, Limits: bundle.DefaultLimits, AcceptBlockers: o.AcceptBlockers,
				Out: out, Progress: o.Progress, Observe: observe, Version: o.Version, Commit: o.Commit})
		},
		Reconcile: func(ctx context.Context, base, delta, out string) (reconcile.Result, error) {
			ro := reconcile.Options{Tenant: o.Tenant, Inputs: []string{delta}, Limits: bundle.DefaultLimits, Out: out, Force: true, Progress: o.Progress}
			if base != "" {
				ro.Bases = []string{base}
			}
			return s.Reconcile(ctx, ro)
		},
		Span: deltaSpan,
	}
}

// deltaSpan is the time between a delta bundle's start and its end, or 0 when
// the bundle doesn't say. Bundles cut both to the minute, so a delta within
// one minute counts as a minute.
func deltaSpan(path string) time.Duration {
	m, _, err := bundle.ReadManifest(filepath.Clean(path))
	if err != nil || m.Delta == nil {
		return 0
	}
	since, err1 := time.Parse(time.RFC3339, m.Delta.Since)
	until, err2 := time.Parse(time.RFC3339, m.Until())
	if err1 != nil || err2 != nil {
		return 0
	}
	return max(until.Sub(since), time.Minute)
}

// WarnRehearsal writes a warning when a rehearsal made tenant: real data
// loaded there would go with the next cleanup, and its flows never run.
func (s *Store) WarnRehearsal(ctx context.Context, tenant string, w io.Writer) error {
	var rehearsal bool
	err := s.pool.QueryRow(ctx, "SELECT rehearsal FROM public.tenants WHERE id=$1", tenant).Scan(&rehearsal)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !rehearsal {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "SalesCompel: warning: tenant %s was made by a cutover rehearsal. Its flows and email are off, and `salescompel cutover cleanup` deletes it. Don't use it for real data.\n", tenant)
	return err
}
