package metadata

import (
	"context"
	"github.com/jackc/pgx/v5"
)

// ClearWorkflowTx removes the parsed workflow set and its scheduled work.
func ClearWorkflowTx(ctx context.Context, tx pgx.Tx, tenant, obj string) (bool, error) {
	// Rule deletion cascades to triggers and references. Queue entries use definition_id.
	changed := false
	for _, sql := range []string{
		`delete from sc_flow.scheduled_items where tenant_id=$1 and kind='workflow' and definition_id in (select id from sc_setup.workflow_rules where tenant_id=$1 and lower(sobject_type)=lower($2))`,
		`delete from sc_setup.workflow_rules where tenant_id=$1 and lower(sobject_type)=lower($2)`,
		`delete from sc_setup.workflow_actions where tenant_id=$1 and lower(sobject_type)=lower($2)`,
	} {
		tag, err := tx.Exec(ctx, sql, tenant, obj)
		if err != nil {
			return false, err
		}
		changed = changed || tag.RowsAffected() > 0
	}
	return changed, nil
}
