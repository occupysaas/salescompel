package records

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Undelete entries that keep invariants the live write path enforces in its
// Before and After hooks: the campaign and account hierarchies
// (hierarchy.go) and one primary contact role per opportunity
// (opportunity.go).

// contactRolesRestored clears IsPrimary on restored roles whose opportunity
// gained another primary role while they were in the bin. It locks those
// opportunities first, as role writes do.
func contactRolesRestored(ctx context.Context, db database, p Principal, s *restoreState) error {
	roles := s.set["OpportunityContactRole"]
	rows, err := db.Query(ctx, "SELECT DISTINCT opportunity_id FROM public.opportunity_contact_roles WHERE tenant_id=$1 AND id=ANY($2) AND is_primary ORDER BY 1", p.Tenant, roles)
	if err != nil {
		return dbError(err)
	}
	opportunities, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(opportunities) == 0 {
		return dbError(err)
	}
	if _, err = db.Exec(ctx, "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=ANY($2) ORDER BY id FOR NO KEY UPDATE", p.Tenant, opportunities); err != nil {
		return dbError(err)
	}
	_, err = db.Exec(ctx, `UPDATE public.opportunity_contact_roles r SET is_primary=false,system_modstamp=now()
 WHERE r.tenant_id=$1 AND r.id=ANY($2) AND r.is_primary AND EXISTS(SELECT FROM public.opportunity_contact_roles o
 WHERE o.tenant_id=r.tenant_id AND o.opportunity_id=r.opportunity_id AND o.is_primary AND o.id<>ALL($2))`, p.Tenant, roles)
	return dbError(err)
}
