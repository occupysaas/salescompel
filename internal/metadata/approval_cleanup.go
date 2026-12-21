package metadata

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// deleteApprovalProcessesTx removes an object's approval processes, their
// requests and their stored components when the object is deleted (Plan 75).
func deleteApprovalProcessesTx(ctx context.Context, tx pgx.Tx, tenant, object string) error {
	for _, q := range []string{
		"DELETE FROM sc_setup.process_instance_rows WHERE tenant_id=$1 AND process_definition_id IN (SELECT id FROM sc_setup.approval_processes WHERE tenant_id=$1 AND lower(sobject_type)=lower($2))",
		"DELETE FROM sc_setup.approval_processes WHERE tenant_id=$1 AND lower(sobject_type)=lower($2)",
		"DELETE FROM sc_setup.metadata_components WHERE tenant_id=$1 AND type='ApprovalProcess' AND lower(split_part(full_name,'.',1))=lower($2)",
	} {
		if _, e := tx.Exec(ctx, q, tenant, object); e != nil {
			return e
		}
	}
	return nil
}
