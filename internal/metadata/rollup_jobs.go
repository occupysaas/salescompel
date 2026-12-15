package metadata

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// QueueRollupJobTx queues a recalculation job for the roll-up summary field
// f in tx and returns the job's id. The job is Pending and keeps the
// definition f has now, so a later change of the field ends it unrun. It
// runs after tx commits, never inside it (internal/rollup).
func QueueRollupJobTx(ctx context.Context, tx pgx.Tx, tenant string, f Field) (string, error) {
	if f.Options.Summary == nil {
		return "", fmt.Errorf("field %s is not a roll-up summary field", f.Name)
	}
	definition, err := json.Marshal(*f.Options.Summary)
	if err != nil {
		return "", err
	}
	id := randomID()
	if _, err = tx.Exec(ctx, `INSERT INTO sc_setup.rollup_jobs(tenant_id,id,field_id,definition,status) VALUES($1,$2,$3,$4::jsonb,'Pending')`,
		tenant, id, f.ID, string(definition)); err != nil {
		return "", err
	}
	return id, nil
}
