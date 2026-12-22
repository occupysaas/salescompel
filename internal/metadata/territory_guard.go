package metadata

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// GuardTerritoryFieldDelete protects both direct catalog changes and deploy preflight.
func GuardTerritoryFieldDelete(ctx context.Context, tx pgx.Tx, tenant, object, field string) error {
	if !strings.EqualFold(object, "Account") {
		return nil
	}
	var rule string
	err := tx.QueryRow(ctx, `SELECT r.developer_name FROM sc_setup.object_territory2_assignment_rules r
 JOIN sc_setup.object_territory2_assignment_rule_items i ON i.tenant_id=r.tenant_id AND i.rule_id=r.id
 WHERE r.tenant_id=$1 AND r.is_active AND lower(trim(i.field)) IN (lower($2::text),'account.'||lower($2::text))
 ORDER BY r.id LIMIT 1`, tenant, field).Scan(&rule)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("cannot delete Account.%s while active territory rule %s uses it", field, rule)
}
