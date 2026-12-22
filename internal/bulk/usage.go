package bulk

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// UsageWindow is the span the daily Bulk limits count over.
const UsageWindow = 24 * time.Hour

// RowsPerBatch is the rows one Bulk API batch stands for (D32-27).
const RowsPerBatch = 10000

// Usage is what /limits reports as used for the three Bulk keys.
type Usage struct{ QueryJobs, Batches, QueryStorageMB int }

// UsageFor counts a tenant's Bulk usage in the 24 hours before now, in the
// caller's tenant transaction tx (D32-27):
//   - QueryJobs: query jobs created in the window.
//   - Batches: for each ingest job closed with an upload in the window, one
//     per 10,000 rows processed, rounded up, minimum 1. A job counts when
//     it left Open (an aborted one only if it had an upload) and its last
//     change is in the window.
//   - QueryStorageMB: bytes of stored query result pages of query jobs
//     created in the window, rounded up to whole MB.
func UsageFor(ctx context.Context, tx pgx.Tx, tenant string, now time.Time) (Usage, error) {
	u, e := jobsUsed(ctx, tx, tenant, now)
	if e != nil {
		return Usage{}, e
	}
	var bytes int64
	if e = tx.QueryRow(ctx, `SELECT coalesce(sum(octet_length(f.data)),0)::bigint FROM sc_bulk.files f JOIN sc_bulk.jobs j ON j.tenant_id=f.tenant_id AND j.id=f.job_id
 WHERE f.tenant_id=$1 AND j.kind='query' AND j.created_date>$2 AND f.name LIKE 'query-page-%'`, tenant, now.Add(-UsageWindow)).Scan(&bytes); e != nil {
		return Usage{}, e
	}
	u.QueryStorageMB = int((bytes + 1<<20 - 1) >> 20)
	return u, nil
}

// jobsUsed is UsageFor without the storage.
func jobsUsed(ctx context.Context, tx pgx.Tx, tenant string, now time.Time) (u Usage, e error) {
	e = tx.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM sc_bulk.jobs WHERE tenant_id=$1 AND kind='query' AND created_date>$2 AND coalesce(options->>'role','')<>'job'),
 (SELECT coalesce(sum(greatest(1,(records_processed+$3-1)/$3)),0) FROM sc_bulk.jobs j
   WHERE tenant_id=$1 AND kind='ingest' AND state<>'Open' AND system_modstamp>$2 AND coalesce(options->>'role','')<>'job'
    AND (state<>'Aborted' OR EXISTS(SELECT 1 FROM sc_bulk.files f WHERE f.tenant_id=j.tenant_id AND f.job_id=j.id AND f.name='upload')))`,
		tenant, now.Add(-UsageWindow), int64(RowsPerBatch)).Scan(&u.QueryJobs, &u.Batches)
	return u, e
}

// The daily Bulk maxima of a tenant that has not set its own (D30-26).
const (
	DefaultDailyBatches   = 15000
	DefaultDailyQueryJobs = 10000
)

// Maxima are a tenant's daily Bulk allowances (D48-11).
type Maxima struct{ QueryJobs, Batches int }

// maximaFor reads the tenant's settings in its transaction tx. A tenant
// without a settings row has the defaults; the server never gets that far with
// one, because its catalog does not load.
func maximaFor(ctx context.Context, tx pgx.Tx, tenant string) (Maxima, error) {
	m := Maxima{QueryJobs: DefaultDailyQueryJobs, Batches: DefaultDailyBatches}
	e := tx.QueryRow(ctx, "SELECT coalesce(daily_bulk_query_jobs,$2),coalesce(daily_bulk_batches,$3) FROM sc_catalog.settings WHERE tenant_id=$1",
		tenant, m.QueryJobs, m.Batches).Scan(&m.QueryJobs, &m.Batches)
	if errors.Is(e, pgx.ErrNoRows) {
		e = nil
	}
	return m, e
}

// checkAllowance refuses a new job of kind when the tenant has used up its
// allowance of the last 24 hours (D48-25). It takes no lock, so creates that
// overlap at the maximum can pass it together (G48-12).
func checkAllowance(ctx context.Context, tx pgx.Tx, tenant string, kind Kind, now time.Time) error {
	m, e := maximaFor(ctx, tx, tenant)
	if e != nil {
		return e
	}
	u, e := jobsUsed(ctx, tx, tenant, now)
	switch {
	case e != nil:
		return e
	case kind == KindQuery && u.QueryJobs >= m.QueryJobs:
		return errAllowanceUsed("query jobs")
	case kind == KindIngest && u.Batches >= m.Batches:
		return errAllowanceUsed("batches")
	}
	return nil
}

// Usage is UsageFor and the tenant's maxima, in a tenant transaction of its own.
func (s *Service) Usage(ctx context.Context, tenant string) (u Usage, m Maxima, err error) {
	err = s.tenantTx(ctx, tenant, func(tx pgx.Tx) (e error) {
		if m, e = maximaFor(ctx, tx, tenant); e == nil {
			u, e = UsageFor(ctx, tx, tenant, s.now())
		}
		return e
	})
	return u, m, err
}
