package platform

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// PurgeCounts is what a Recycle Bin purge reports: counts only, never the
// names, ids or values of the records.
type PurgeCounts struct {
	Tenants        int   // tenants processed
	Roots          int   // bin roots purged
	Rows           int64 // rows purged, with the rows deleted with the roots
	SkippedTenants int   // tenants whose purge lock another transaction held
}

// PurgeRecycleBins removes, in every tenant, the bin roots deleted more than
// 15 days ago with the rows deleted with them, batch roots per transaction.
// Each tenant runs under its own tenant setting (row-level security stays
// on) and takes the tenant's purge lock without waiting: a tenant whose lock
// is held is skipped and counted.
func (s *Store) PurgeRecycleBins(ctx context.Context, batch int) (PurgeCounts, error) {
	var out PurgeCounts
	if batch <= 0 {
		return out, fmt.Errorf("batch must be positive")
	}
	rows, e := s.pool.Query(ctx, "SELECT id FROM public.tenants ORDER BY id")
	if e != nil {
		return out, fmt.Errorf("enumerate tenants: %w", e)
	}
	tenants, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		return out, fmt.Errorf("enumerate tenants: %w", e)
	}
	for _, tenant := range tenants {
		execution, e := policy.ForAPI(Principal{Tenant: tenant, User: "recyclebin-purge"}, "65.0")
		if e != nil {
			return out, e
		}
		ran := false
		for {
			var roots int
			var removed int64
			var locked bool
			e = records.WithTenantTx(ctx, s.pool, execution, func(tx pgx.Tx) error {
				// A tenant created by OAuth app registration has no catalog yet.
				var provisioned bool
				if e := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM sc_catalog.revisions WHERE tenant_id=$1)", tenant).Scan(&provisioned); e != nil || !provisioned {
					return e
				}
				catalog, e := metadata.Load(ctx, tx, tenant)
				if e != nil {
					return e
				}
				p := execution.Principal
				p.Catalog = &catalog
				roots, removed, locked, e = records.PurgeBinBatch(ctx, tx, p, batch)
				return e
			})
			if e != nil {
				return out, fmt.Errorf("purge recycle bin: %w", e)
			}
			out.Roots += roots
			out.Rows += removed
			if locked {
				// Skipped only when no batch ran; a tenant interrupted by a
				// later lock is processed, never both.
				if !ran {
					out.SkippedTenants++
				}
				break
			}
			ran = true
			if roots < batch {
				break
			}
		}
		if ran {
			out.Tenants++
		}
	}
	return out, nil
}
