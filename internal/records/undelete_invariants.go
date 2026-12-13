package records

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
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

// lockRestoreAccounts reserves Account parents before live Opportunities.
// Restore inserts recheck their Account FKs, so taking an Opportunity first
// can invert the Account-delete lock order.
func lockRestoreAccounts(ctx context.Context, db database, p Principal, roots []string, set binSet, links []Link) error {
	var sources []string
	for _, name := range set.objects() {
		o, err := p.Catalog.Object(name)
		if err != nil {
			return err
		}
		for _, f := range o.Fields {
			if f.Options.Kind.Reference() && references(p, f, "Account") {
				sources = append(sources, "SELECT "+pgx.Identifier{f.Column}.Sanitize()+" FROM "+metadata.BinTableSQL(o)+" WHERE tenant_id=$1 AND delete_root=ANY($2)")
			}
		}
	}
	if len(set["OpportunityContactRole"]) > 0 {
		sources = append(sources, "SELECT o.account_id FROM public.opportunities o JOIN sc_bin.opportunity_contact_roles r ON r.tenant_id=o.tenant_id AND r.opportunity_id=o.id WHERE r.tenant_id=$1 AND r.delete_root=ANY($2) AND r.is_primary")
	}
	if len(set["OpportunityLineItem"]) > 0 {
		sources = append(sources, "SELECT o.account_id FROM public.opportunities o JOIN sc_bin.opportunity_line_items l ON l.tenant_id=o.tenant_id AND l.opportunity_id=o.id WHERE l.tenant_id=$1 AND l.delete_root=ANY($2)")
	}
	if len(set["QuoteLineItem"]) > 0 {
		sources = append(sources, "SELECT o.account_id FROM public.opportunities o JOIN public.quotes q ON q.tenant_id=o.tenant_id AND q.opportunity_id=o.id JOIN sc_bin.quote_line_items l ON l.tenant_id=q.tenant_id AND l.quote_id=q.id WHERE l.tenant_id=$1 AND l.delete_root=ANY($2) AND q.is_syncing")
	}
	linked := (&restoreState{links: links}).linked("Opportunity")
	args := []any{p.Tenant, roots}
	if len(linked) > 0 {
		sources = append(sources, "SELECT account_id FROM public.opportunities WHERE tenant_id=$1 AND id=ANY($3)")
		args = append(args, linked)
	}
	if len(sources) == 0 {
		return nil
	}
	_, err := db.Exec(ctx, "SELECT id FROM public.accounts WHERE tenant_id=$1 AND id IN ("+strings.Join(sources, " UNION ALL ")+") ORDER BY id FOR KEY SHARE", args...)
	return dbError(err)
}

// Take the final write locks before a restore insert can take KEY SHARE
// on a Contact. Contact delete locks Opportunities before the Contact.
// Only live parents need locking; restored Opportunities are our own inserts.
func lockRestoreOpportunities(ctx context.Context, db database, p Principal, roots []string, set binSet, links []Link) error {
	var sources []string
	if len(set["OpportunityContactRole"]) > 0 {
		sources = append(sources, "SELECT opportunity_id FROM sc_bin.opportunity_contact_roles WHERE tenant_id=$1 AND delete_root=ANY($3) AND is_primary")
	}
	if len(set["OpportunityLineItem"]) > 0 {
		sources = append(sources, "SELECT opportunity_id FROM sc_bin.opportunity_line_items WHERE tenant_id=$1 AND delete_root=ANY($3)")
	}
	if len(set["QuoteLineItem"]) > 0 {
		sources = append(sources, `SELECT q.opportunity_id FROM sc_bin.quote_line_items l
 JOIN public.quotes q ON q.tenant_id=l.tenant_id AND q.id=l.quote_id
 WHERE l.tenant_id=$1 AND l.delete_root=ANY($3) AND q.is_syncing`)
	}
	linked := (&restoreState{links: links}).linked("Opportunity")
	if len(sources) == 0 && len(linked) == 0 {
		return nil
	}
	args := []any{p.Tenant, linked}
	targets := "id=ANY($2)"
	if len(sources) > 0 {
		args = append(args, roots)
		targets += " OR id IN (" + strings.Join(sources, " UNION ALL ") + ")"
	}
	_, err := db.Exec(ctx, "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND ("+targets+") ORDER BY id FOR NO KEY UPDATE", args...)
	return dbError(err)
}

// contactRolesRestored keeps the current primary if one was chosen while
// the role was in the bin. lockRestoreOpportunities already holds its parent.
func contactRolesRestored(ctx context.Context, db database, p Principal, s *restoreState) error {
	roles := s.set["OpportunityContactRole"]
	_, err := db.Exec(ctx, `UPDATE public.opportunity_contact_roles r SET is_primary=false,system_modstamp=now()
 WHERE r.tenant_id=$1 AND r.id=ANY($2) AND r.is_primary AND EXISTS(SELECT FROM public.opportunity_contact_roles o
 WHERE o.tenant_id=r.tenant_id AND o.opportunity_id=r.opportunity_id AND o.is_primary AND o.id<>ALL($2))`, p.Tenant, roles)
	return dbError(err)
}
