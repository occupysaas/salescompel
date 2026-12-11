package files

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Sweep deletes the tenant's blobs that no attachment or content version
// references, and returns how many. Rows in the recycle bin still reference
// their blob (the bin tables carry the hash without a foreign key), so an
// undelete never finds its body gone. Chunks go with the blob (cascade).
func Sweep(ctx context.Context, pool *pgxpool.Pool, tenant string) (int, error) {
	var n int
	e := tenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		// Rows locked by a Put that has not committed are skipped.
		tag, e := tx.Exec(ctx, `DELETE FROM sc_files.blobs WHERE (tenant_id,sha256) IN (
 SELECT tenant_id,sha256 FROM sc_files.blobs b WHERE b.tenant_id=$1
 AND NOT EXISTS(SELECT 1 FROM public.attachments x WHERE x.tenant_id=b.tenant_id AND x.blob_sha256=b.sha256)
 AND NOT EXISTS(SELECT 1 FROM public.content_versions x WHERE x.tenant_id=b.tenant_id AND x.blob_sha256=b.sha256)
 AND NOT EXISTS(SELECT 1 FROM sc_bin.attachments x WHERE x.tenant_id=b.tenant_id AND x.blob_sha256=b.sha256)
 AND NOT EXISTS(SELECT 1 FROM sc_bin.content_versions x WHERE x.tenant_id=b.tenant_id AND x.blob_sha256=b.sha256)
 FOR UPDATE SKIP LOCKED)`, tenant)
		n = int(tag.RowsAffected())
		return e
	})
	return n, e
}
