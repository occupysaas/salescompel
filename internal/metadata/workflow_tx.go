package metadata

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// ClearWorkflowTx removes the parsed workflow set and its scheduled work, with
// the outbound messages' rows and their deliveries. It keeps the stored
// Workflow file.
func ClearWorkflowTx(ctx context.Context, tx pgx.Tx, tenant, obj string) (bool, error) {
	// Rule deletion cascades to triggers and references. Queue entries use definition_id.
	changed := false
	for _, sql := range []string{
		`delete from sc_flow.scheduled_items where tenant_id=$1 and kind='workflow' and definition_id in (select id from sc_setup.workflow_rules where tenant_id=$1 and lower(sobject_type)=lower($2))`,
		`delete from sc_setup.workflow_rules where tenant_id=$1 and lower(sobject_type)=lower($2)`,
		`delete from sc_setup.workflow_actions where tenant_id=$1 and lower(sobject_type)=lower($2)`,
		`delete from sc_flow.outbound_messages where tenant_id=$1 and lower(sobject_type)=lower($2)`,
	} {
		tag, err := tx.Exec(ctx, sql, tenant, obj)
		if err != nil {
			return false, err
		}
		changed = changed || tag.RowsAffected() > 0
	}
	return changed, nil
}

// deleteWorkflowTx is ClearWorkflowTx for a deleted object: the stored Workflow
// file goes too, in any case of the name. A later deploy would otherwise read
// it as a file from before workflow rules ran and bring its rules back.
func deleteWorkflowTx(ctx context.Context, tx pgx.Tx, tenant, obj string) error {
	if _, err := ClearWorkflowTx(ctx, tx, tenant, obj); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "DELETE FROM sc_setup.metadata_components WHERE tenant_id=$1 AND type='Workflow' AND lower(full_name)=lower($2)", tenant, obj)
	return err
}
