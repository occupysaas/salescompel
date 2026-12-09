package bulk

import (
	"context"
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
	since := now.Add(-UsageWindow)
	var u Usage
	e := tx.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM sc_bulk.jobs WHERE tenant_id=$1 AND kind='query' AND created_date>$2),
 (SELECT coalesce(sum(greatest(1,(records_processed+$3-1)/$3)),0) FROM sc_bulk.jobs j
   WHERE tenant_id=$1 AND kind='ingest' AND state<>'Open' AND system_modstamp>$2
    AND (state<>'Aborted' OR EXISTS(SELECT 1 FROM sc_bulk.files f WHERE f.tenant_id=j.tenant_id AND f.job_id=j.id AND f.name='upload')))`,
		tenant, since, int64(RowsPerBatch)).Scan(&u.QueryJobs, &u.Batches)
	if e != nil {
		return Usage{}, e
	}
	var bytes int64
	if e = tx.QueryRow(ctx, `SELECT coalesce(sum(octet_length(f.data)),0)::bigint FROM sc_bulk.files f JOIN sc_bulk.jobs j ON j.tenant_id=f.tenant_id AND j.id=f.job_id
 WHERE f.tenant_id=$1 AND j.kind='query' AND j.created_date>$2 AND f.name LIKE 'query-page-%'`, tenant, since).Scan(&bytes); e != nil {
		return Usage{}, e
	}
	u.QueryStorageMB = int((bytes + 1<<20 - 1) >> 20)
	return u, nil
}

// Usage is UsageFor in its own tenant transaction.
func (s *Service) Usage(ctx context.Context, tenant string) (u Usage, err error) {
	err = s.tenantTx(ctx, tenant, func(tx pgx.Tx) (e error) {
		u, e = UsageFor(ctx, tx, tenant, s.now())
		return e
	})
	return u, err
}
