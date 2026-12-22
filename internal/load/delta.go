package load

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

var (
	ErrDeltaOutOfOrder    = errors.New("load: delta is out of order")
	ErrDeltaNeedsBaseRun  = errors.New("load: give --base-run to name the completed run this delta continues")
	ErrDeltaAlreadyLoaded = errors.New("load: delta is already loaded")
)

// Task 5 will supply the outcome code when the records phase handles conflicts.
const keptConflict = "delta-conflict-kept"

type deltaRun struct {
	BaseRun string
	Rerun   bool
}

func (l *Loader) isDelta() bool {
	return l.in != nil && l.in.Manifest != nil && l.in.Manifest.Delta != nil
}

// checkChain runs under the tenant lock, before the dry run can write a report.
func (l *Loader) checkChain(ctx context.Context) (deltaRun, error) {
	if !l.isDelta() {
		return deltaRun{}, nil
	}
	tenant := l.opts.Tenant
	org, _ := SourceOrg(l.opts.SourceOrg, l.in)
	m := l.in.Manifest
	base := m.Delta.Base
	var chain deltaRun
	err := withTenant(ctx, l.db, tenant, func(tx pgx.Tx) error {
		// A duplicate can be older than the last run, or have been loaded
		// under a different --source-org. Only the latest run can be retried.
		var duplicate string
		err := tx.QueryRow(ctx, `SELECT id FROM sc_load.runs
			WHERE tenant_id=$1 AND state='complete' AND options->>'manifestSha256'=$2
			ORDER BY finished_at DESC,id DESC LIMIT 1`, tenant, l.in.ManifestSHA256).Scan(&duplicate)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if duplicate != "" && l.opts.OnConflict != "overwrite" {
			return ErrDeltaAlreadyLoaded
		}

		var id, hash, created string
		err = tx.QueryRow(ctx, `SELECT id,coalesce(options->>'manifestSha256',''),coalesce(options->>'manifestCreatedAt','unknown')
			FROM sc_load.runs WHERE tenant_id=$1 AND source_org=$2 AND state='complete'
			ORDER BY finished_at DESC,id DESC LIMIT 1`, tenant, org).Scan(&id, &hash, &created)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if duplicate != "" {
			if duplicate != id {
				return ErrDeltaAlreadyLoaded
			}
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sc_load.row_outcomes
				WHERE tenant_id=$1 AND run_id=$2 AND code=$3)`, tenant, id, keptConflict).Scan(&chain.Rerun); err != nil {
				return err
			}
			if !chain.Rerun {
				return ErrDeltaAlreadyLoaded
			}
			chain.BaseRun = id
			return nil
		}

		if id == "" {
			return fmt.Errorf("%w: delta created %s has no completed load for source org %q", ErrDeltaOutOfOrder, m.CreatedAt, org)
		}
		if base != nil && hash != "" && base.ManifestSHA256 != hash {
			return fmt.Errorf("%w: delta created %s continues the bundle created %s, but the last completed load used the bundle created %s",
				ErrDeltaOutOfOrder, m.CreatedAt, base.CreatedAt, created)
		}
		if l.opts.BaseRun != "" && l.opts.BaseRun != id {
			return fmt.Errorf("%w: delta created %s must continue run %s (bundle created %s)", ErrDeltaOutOfOrder, m.CreatedAt, id, created)
		}
		if (base == nil || hash == "") && l.opts.BaseRun == "" {
			return ErrDeltaNeedsBaseRun
		}
		chain.BaseRun = id
		return nil
	})
	return chain, err
}
