package platform

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/dryrun"
	"salescompel/internal/load"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// LoadOptions are the import load command's settings.
type LoadOptions = load.Options

// deployDeadline only guards against a hang; no test depends on its length.
const deployDeadline = 10 * time.Minute

// Load runs one data load (spec "Command"): the acting user check, the dry
// run into <out>/dry-run/, the gate, the metadata deploy and the loader's
// phases. The result's Exit is the process exit code; a non-nil error comes
// with Exit 1 unless the result says 2, 3 or 5.
func (s *Store) Load(ctx context.Context, o LoadOptions) (load.Result, error) {
	l := load.New(s.pool, loadBinder{s}, o)
	dry := func(ctx context.Context) (dryrun.Report, error) {
		r, err := s.DryRun(ctx, DryRunOptions{Tenant: o.Tenant, Inputs: o.Inputs, Metadata: o.Metadata,
			Namespace: o.Namespace, Limits: o.Limits, Version: o.Version, Commit: o.Commit, Now: time.Now()})
		if err != nil || o.Out == "" {
			return r, err
		}
		return r, writeDryRunReport(filepath.Join(o.Out, "dry-run"), r, o.Commit)
	}
	return l.Run(ctx, dry, func(ctx context.Context, zip []byte) ([]load.LeftOut, error) {
		return s.deployMetadata(ctx, o.Tenant, l.ActingUsername(), zip, o.AcceptBlockers)
	})
}

// LoadStatus is the tenant's latest run and its report, or load.ErrNoRun.
func (s *Store) LoadStatus(ctx context.Context, tenant string) (*load.Run, load.Report, error) {
	run, err := load.Latest(ctx, s.pool, tenant)
	if err != nil {
		return nil, load.Report{}, err
	}
	r, err := load.BuildReport(ctx, s.pool, run)
	return run, r, err
}

// LoadAbandon marks the tenant's unfinished run abandoned.
func (s *Store) LoadAbandon(ctx context.Context, tenant string) error {
	return load.Abandon(ctx, s.pool, tenant)
}

// loadBinder runs a records transaction for a load-mode principal.
type loadBinder struct{ s *Store }

func (b loadBinder) Within(ctx context.Context, p policy.Principal, fn func(tx pgx.Tx, ops *records.Tx) error) error {
	e := policy.ExecutionContext{Principal: p, APIVersion: "65.0", PrivilegeMode: "user", SharingMode: "tenant"}
	return records.WithTenantTx(ctx, b.s.pool, e, func(tx pgx.Tx) error {
		catalog, err := metadata.Load(ctx, tx, p.Tenant)
		if err != nil {
			return err
		}
		perms, _, err := policy.LoadPermissions(ctx, tx, p.Tenant, p.User)
		if err != nil {
			return err
		}
		e.Principal.Perms, e.Principal.Catalog = perms, &catalog
		ops := records.Bind(tx, e, catalog)
		if err := fn(tx, ops); err != nil {
			return err
		}
		return ops.EndUnit(ctx)
	})
}

// deployMetadata submits zip as a Plan 35 deploy job and runs the engine in
// process until the job is final. A failed deploy is an error. user is the
// resolved acting user, never "". The engine has no way to cancel a job, so
// if ctx ends while the job is queued or running, the job is left for a
// server worker (or the next load's engine) to finish. With partial set, it
// applies what it can and returns the components the deploy refused.
func (s *Store) deployMetadata(ctx context.Context, tenant, user string, zip []byte, partial bool) ([]load.LeftOut, error) {
	ctx, cancel := context.WithTimeout(ctx, deployDeadline)
	defer cancel()
	// Row security applies to the operator, so each statement names the tenant.
	scoped := func(fn func(tx pgx.Tx) error) error {
		return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
				return err
			}
			return fn(tx)
		})
	}
	// The metadata worker converts every tenant's credentials stored before
	// Plan 104 (Task 10), then its External Service registrations stored
	// before Plan 105, when it starts, and then checks the outbound messages
	// stored before Plan 98; import does so for its own tenant before it
	// deploys, in the same order, and fails when that fails.
	if err := metadeploy.ConvertTenantCredentials(ctx, s.pool, s.keys, tenant, nil); err != nil {
		return nil, err
	}
	if err := metadeploy.ConvertTenantExternalServices(ctx, s.pool, tenant, nil); err != nil {
		return nil, err
	}
	if err := metadeploy.CheckTenantMessages(ctx, s.pool, tenant); err != nil {
		return nil, err
	}
	var id string
	err := scoped(func(tx pgx.Tx) (err error) {
		id, err = metadeploy.StartHeldDeploy(ctx, tx, tenant, user, zip, mdapi.DeployOptions{RollbackOnError: !partial})
		return err
	})
	if err != nil {
		return nil, err
	}
	engine := &metadeploy.Engine{Pool: s.pool, Keys: s.keys}
	for {
		ran, err := engine.RunOnceDeploy(ctx)
		if err != nil {
			return nil, err
		}
		var r mdapi.DeployResult
		err = scoped(func(tx pgx.Tx) (err error) {
			r, err = metadeploy.DeployStatus(ctx, tx, tenant, id, true)
			return err
		})
		if err != nil {
			return nil, err
		}
		if r.Done {
			left := refused(r)
			if r.Status != "Succeeded" && (r.Status != "SucceededPartial" || !partial) {
				return nil, deployError(r, left)
			}
			return left, nil
		}
		if !ran {
			// Another worker holds the job, or none is claimable yet.
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
}

// refused lists the components a deploy refused.
func refused(r mdapi.DeployResult) []load.LeftOut {
	var out []load.LeftOut
	if r.Details != nil {
		for _, m := range r.Details.ComponentFailures {
			out = append(out, load.LeftOut{Type: m.ComponentType, Name: m.FullName, File: m.FileName, Problem: m.Problem})
		}
	}
	return out
}

// deployError names the deploy's own message, or its first refused components.
func deployError(r mdapi.DeployResult, left []load.LeftOut) error {
	text := strings.TrimSpace(r.ErrorMessage)
	const shown = 5
	for i, c := range left {
		if i == shown {
			text += fmt.Sprintf("\n  and %d more", len(left)-shown)
			break
		}
		text += fmt.Sprintf("\n  %s: %s", c.File, c.Problem)
	}
	return fmt.Errorf("the metadata deploy failed: %s", text)
}

// writeDryRunReport writes the dry run's report.json and report.md in dir,
// each through a temporary file and a rename.
func writeDryRunReport(dir string, r dryrun.Report, commit string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(dir, "report.json"), r.WriteJSON); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, "report.md"), func(w io.Writer) error { return r.WriteMarkdown(w, commit) })
}

func writeFileAtomic(path string, write func(io.Writer) error) error {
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
