package records

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Undelete entries that keep invariants the live write path enforces in its
// Before and After hooks: the campaign hierarchy (campaign.go) and one
// primary contact role per opportunity (opportunity.go).

// campaignsRestored keeps the campaign hierarchy acyclic and at most five
// levels deep. A ParentId set back by a restore link is checked first, then
// the restored campaigns' own ParentId; one that would close a cycle or
// exceed the depth is left null. It takes the exclusive hierarchy lock that
// reparenting takes.
func campaignsRestored(ctx context.Context, db database, p Principal, s *restoreState) error {
	var candidates []string
	for _, l := range s.links {
		if l.Object == "Campaign" && l.Field == "ParentId" {
			candidates = append(candidates, l.ID)
		}
	}
	candidates = append(sortedUnique(candidates), s.set["Campaign"]...)
	if len(candidates) == 0 {
		return nil
	}
	if _, err := db.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('campaign hierarchy:' || $1, 0))", p.Tenant); err != nil {
		return dbError(err)
	}
	for _, id := range candidates {
		ok, err := campaignPlacementValid(ctx, db, p, id)
		if err != nil {
			return err
		}
		if !ok {
			if _, err = db.Exec(ctx, "UPDATE public.campaigns SET parent_id=NULL,last_modified_date=now(),system_modstamp=now() WHERE tenant_id=$1 AND id=$2", p.Tenant, id); err != nil {
				return dbError(err)
			}
		}
	}
	return nil
}

// campaignPlacementValid walks up from id's parent and down to its deepest
// descendant: false when the walk returns to id or the levels exceed five.
func campaignPlacementValid(ctx context.Context, db database, p Principal, id string) (bool, error) {
	depth, current := 1, id
	for {
		var parent *string
		err := db.QueryRow(ctx, "SELECT parent_id FROM public.campaigns WHERE tenant_id=$1 AND id=$2", p.Tenant, current).Scan(&parent)
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err != nil {
			return false, dbError(err)
		}
		if parent == nil {
			break
		}
		if *parent == id || depth >= 5 {
			return false, nil // a cycle, or id would sit below the fifth level
		}
		depth, current = depth+1, *parent
	}
	var deepest int
	// The guard bounds the walk; the upward walk proved there is no cycle
	// through id, and the live hierarchy has none elsewhere.
	err := db.QueryRow(ctx, `WITH RECURSIVE descendants(id,depth) AS (
 SELECT id,1 FROM public.campaigns WHERE tenant_id=$1 AND parent_id=$2
 UNION ALL SELECT c.id,d.depth+1 FROM descendants d JOIN public.campaigns c ON c.tenant_id=$1 AND c.parent_id=d.id WHERE d.depth<6
 ) SELECT coalesce(max(depth),0) FROM descendants`, p.Tenant, id).Scan(&deepest)
	if err != nil {
		return false, dbError(err)
	}
	return depth+deepest <= 5, nil
}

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
