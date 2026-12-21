package metadata

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// deleteProcessItemsTx removes the scheduled actions of processes, in any
// state, for the records of a deleted object. One without a due time would
// otherwise stay forever and keep its process from being deleted. Record IDs
// name the object by prefix, which a later object may take over.
func deleteProcessItemsTx(ctx context.Context, tx pgx.Tx, tenant, prefix string) error {
	_, err := tx.Exec(ctx, "DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND kind='process' AND left(record_id,3)=$2", tenant, prefix)
	return err
}
