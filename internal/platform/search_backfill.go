package platform

import (
	"context"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
	"salescompel/internal/search"
)

// BackfillSearch runs before serving requests. Only tenant IDs are enumerated
// outside RLS; every catalog, record and index access uses a tenant transaction.
func (s *Store) BackfillSearch(ctx context.Context, log io.Writer) error {
	rows, e := s.pool.Query(ctx, "SELECT id FROM public.tenants ORDER BY id")
	if e != nil {
		return fmt.Errorf("enumerate search tenants: %w", e)
	}
	tenants, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		return e
	}
	if log == nil {
		log = io.Discard
	}
	for _, tenant := range tenants {
		execution, e := policy.ForAPI(Principal{Tenant: tenant, User: "search-backfill"}, "65.0")
		if e != nil {
			return e
		}
		e = records.WithTenantTx(ctx, s.pool, execution, func(tx pgx.Tx) error {
			var done bool
			if e := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM sc_search.backfill WHERE tenant_id=$1)", tenant).Scan(&done); e != nil {
				return e
			}
			// OAuth app registration can create a tenant before provisioning seeds
			// its catalog. Leave its marker absent until normal provisioning.
			var provisioned bool
			if e := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM sc_catalog.revisions WHERE tenant_id=$1)", tenant).Scan(&provisioned); e != nil {
				return e
			}
			if !provisioned {
				return nil
			}

			if e := listviews.EnsureTenant(ctx, tx, tenant); e != nil {
				return e
			}
			if done {
				return nil
			}
			if _, e := fmt.Fprintf(log, "Search backfill tenant %s: starting\n", tenant); e != nil {
				return e
			}
			snap, e := metadata.Load(ctx, tx, tenant)
			if e != nil {
				return e
			}
			return search.Backfill(ctx, tx, tenant, snap)
		})
		if e != nil {
			return fmt.Errorf("search backfill tenant %s: %w", tenant, e)
		}
	}
	return nil
}

// seedSearchCompletion runs only with a newly seeded catalog. Subsequent writes
// maintain their own index entries, so startup must not rebuild this tenant.
func seedSearchCompletion(ctx context.Context, db search.DB, tenant string) error {
	_, e := db.Exec(ctx, "INSERT INTO sc_search.backfill(tenant_id,completed_at) VALUES($1,now()) ON CONFLICT(tenant_id) DO NOTHING", tenant)
	return e
}
