package platform

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
)

// MigratedAs reports a replacement ID only when the load changed the source ID.
func (s *Store) MigratedAs(ctx context.Context, tenant, sourceID string) (target string, ok bool, err error) {
	id, err := recordid.Normalize("", sourceID)
	if err != nil {
		return "", false, nil
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
		return "", false, err
	}
	// REST has no source org. Use the newest mapping across orgs, breaking
	// timestamp ties by target ID, which is unique within the tenant.
	err = tx.QueryRow(ctx, `SELECT target_id FROM sc_load.id_map
		WHERE tenant_id=$1 AND source_id=$2
		ORDER BY loaded_at DESC, target_id LIMIT 1`, tenant, id).Scan(&target)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return target, err == nil && target != id, err
}
