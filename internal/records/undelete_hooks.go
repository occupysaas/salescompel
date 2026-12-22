package records

import (
	"context"
	"errors"
	"slices"
	"sort"

	"github.com/jackc/pgx/v5"
)

// Undelete hooks (D30-34). Every object with a delete hook (hooks.go) or a
// CascadeDelete (bin_cascade.go) declares here what its restored rows must
// redo once they are live again. Like cascadeDeletes this is a package
// variable rather than a Hook field, so it never depends on init file order,
// and TestEveryDeleteHookHasUndelete fails when a declaration is missing.

// restoreState is one restore: the rows back live, the cleared lookups set
// back, and the work the hooks leave for the end.
type restoreState struct {
	set                              binSet
	links                            []Link
	opportunities, quotes, campaigns []string
}

// linked returns the ids of object's rows whose lookup was set back.
func (s *restoreState) linked(object string) []string {
	var out []string
	for _, l := range s.links {
		if l.Object == object {
			out = append(out, l.ID)
		}
	}
	return out
}

type undeleteFunc func(context.Context, database, Principal, *restoreState) error

var undeletes = map[string]undeleteFunc{
	// The Account's blocker check has nothing to redo; its Contacts and
	// Opportunities run their own entries. Its hierarchy is checked again.
	"Account": accountTree.restored,
	// Contacts and leads come back with their memberships, which recount
	// their campaigns (CampaignMember); a lead's LeadId on memberships that
	// kept their contact is a restore link, recounted there too.
	"Contact": restoredInside,
	"Lead":    restoredInside,
	"Note":    restoredInside,
	// An email comes back with its relations and the Task it took along.
	"EmailMessage":         restoredInside,
	"EmailMessageRelation": restoredInside,
	"Task":                 restoredTasks,
	"Event":                restoredActivities("Event"),
	"CampaignMember": func(ctx context.Context, db database, p Principal, s *restoreState) error {
		ids := append(slices.Clone(s.set["CampaignMember"]), s.linked("CampaignMember")...)
		return s.collect(ctx, db, p, &s.campaigns, "SELECT DISTINCT campaign_id FROM public.campaign_members WHERE tenant_id=$1 AND id=ANY($2)", ids)
	},
	"Opportunity": func(ctx context.Context, db database, p Principal, s *restoreState) error {
		ids := append(slices.Clone(s.set["Opportunity"]), s.linked("Opportunity")...)
		return s.collect(ctx, db, p, &s.campaigns, "SELECT DISTINCT campaign_id FROM public.opportunities WHERE tenant_id=$1 AND id=ANY($2) AND campaign_id IS NOT NULL", ids)
	},
	"OpportunityLineItem": opportunityLinesRestored,
	"QuoteLineItem":       quoteLinesRestored,
	// A quote deleted alone stopped syncing first, and its lines and totals
	// come back with it; one deleted with its opportunity keeps the pair.
	"Quote": restoredInside,
	// The refusal checks and locks of these have nothing to redo: statuses,
	// prices and price books come back as they left.
	"CampaignMemberStatus": restoredInside,
	"Product2":             restoredInside,
	"Pricebook2":           restoredInside,
	"PricebookEntry":       entriesRestored,
	// Invariants of the live write path (undelete_invariants.go).
	"Campaign":               campaignTree.restored,
	"OpportunityContactRole": contactRolesRestored,
}

func restoredInside(context.Context, database, Principal, *restoreState) error { return nil }

// collect appends the ids sql returns for ids ($2) to into.
func (s *restoreState) collect(ctx context.Context, db database, p Principal, into *[]string, sql string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := db.Query(ctx, sql, p.Tenant, ids)
	if err != nil {
		return dbError(err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	*into = append(*into, found...)
	return dbError(err)
}

// runUndeleteHooks runs the entries of the restored objects and of the objects
// whose lookups were set back, then finishUndeleteRollups performs the collected work: opportunity
// roll-ups, quote totals, the roll-up summary fields of the restored rows
// and of their live masters (rollupsRestored), and the campaigns last, in id
// order, as recountCampaigns locks them everywhere else.
func runUndeleteHooks(ctx context.Context, db database, p Principal, s *restoreState) error {
	names := s.set.objects()
	for _, l := range s.links {
		if !slices.Contains(names, l.Object) {
			names = append(names, l.Object)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		if fn := undeletes[name]; fn != nil {
			if err := fn(ctx, db, p, s); err != nil {
				return err
			}
		}
	}
	return nil
}

func finishUndeleteRollups(ctx context.Context, db database, p Principal, s *restoreState) error {
	// A load's restore leaves the totals to its derived phase.
	if deferDerived(ctx, p, "Opportunity", sortedUnique(s.opportunities)...) {
		s.opportunities = nil
	}
	if deferDerived(ctx, p, "Quote", sortedUnique(s.quotes)...) {
		s.quotes = nil
	}
	for _, id := range sortedUnique(s.opportunities) {
		if err := rollUpOpportunity(ctx, db, p, id); err != nil {
			return err
		}
	}
	for _, id := range sortedUnique(s.quotes) {
		if err := recomputeQuote(ctx, db, p, id); err != nil {
			return err
		}
	}
	if err := rollupsRestored(ctx, db, p, s); err != nil {
		return err
	}
	return recountCampaigns(ctx, db, p, sortedUnique(s.campaigns)...)
}

func sortedUnique(ids []string) []string {
	out := slices.Clone(ids)
	sort.Strings(out)
	return slices.Compact(out)
}

// opportunityLinesRestored rolls up the opportunities, outside the set, of
// restored line items. A line of a synced opportunity whose quote line did
// not come back with it (pairedRoot) gets a new mirror, so the pair stays
// equal (Plan 53).
func opportunityLinesRestored(ctx context.Context, db database, p Principal, s *restoreState) error {
	rows, err := db.Query(ctx, `SELECT l.id,l.opportunity_id,coalesce(o.synced_quote_id,''),EXISTS(SELECT FROM public.quote_line_items q
 WHERE q.tenant_id=l.tenant_id AND q.quote_id=o.synced_quote_id AND q.opportunity_line_item_id=l.id)
 FROM public.opportunity_line_items l JOIN public.opportunities o ON o.tenant_id=l.tenant_id AND o.id=l.opportunity_id
 WHERE l.tenant_id=$1 AND l.id=ANY($2) AND l.opportunity_id<>ALL($3) ORDER BY l.id`, p.Tenant, s.set["OpportunityLineItem"], s.set.of("Opportunity"))
	if err != nil {
		return dbError(err)
	}
	type line struct {
		ID, Opportunity, Quote string
		Paired                 bool
	}
	lines, err := pgx.CollectRows(rows, pgx.RowToStructByPos[line])
	if err != nil {
		return dbError(err)
	}
	o, err := p.Catalog.Object("OpportunityLineItem")
	if err != nil {
		return err
	}
	for _, l := range lines {
		s.opportunities = append(s.opportunities, l.Opportunity)
		if l.Quote == "" || l.Paired {
			if l.Quote != "" {
				s.quotes = append(s.quotes, l.Quote)
			}
			continue
		}
		row, err := hookRow(ctx, db, p, o, l.ID, false)
		if err != nil {
			return err
		}
		if err = writeLineMirror(ctx, db, p, "QuoteLineItem", l.Quote, "", l.ID, row); err != nil {
			return err
		}
		s.quotes = append(s.quotes, l.Quote)
	}
	return nil
}

// quoteLinesRestored recomputes the quotes, outside the set, of restored
// quote lines. A line of a syncing quote without its opportunity line gets a
// new mirror.
func quoteLinesRestored(ctx context.Context, db database, p Principal, s *restoreState) error {
	rows, err := db.Query(ctx, `SELECT l.id,l.quote_id,CASE WHEN q.is_syncing THEN q.opportunity_id ELSE '' END,l.opportunity_line_item_id IS NOT NULL
 FROM public.quote_line_items l JOIN public.quotes q ON q.tenant_id=l.tenant_id AND q.id=l.quote_id
 WHERE l.tenant_id=$1 AND l.id=ANY($2) AND l.quote_id<>ALL($3) ORDER BY l.id`, p.Tenant, s.set["QuoteLineItem"], s.set.of("Quote"))
	if err != nil {
		return dbError(err)
	}
	type line struct {
		ID, Quote, Opportunity string
		Paired                 bool
	}
	lines, err := pgx.CollectRows(rows, pgx.RowToStructByPos[line])
	if err != nil {
		return dbError(err)
	}
	o, err := p.Catalog.Object("QuoteLineItem")
	if err != nil {
		return err
	}
	for _, l := range lines {
		s.quotes = append(s.quotes, l.Quote)
		if l.Opportunity == "" {
			continue
		}
		s.opportunities = append(s.opportunities, l.Opportunity)
		if l.Paired {
			continue
		}
		row, err := hookRow(ctx, db, p, o, l.ID, false)
		if err != nil {
			return err
		}
		if err = writeLineMirror(ctx, db, p, "OpportunityLineItem", l.Opportunity, "", l.ID, row); err != nil {
			return err
		}
	}
	return nil
}

// entriesRestored refuses a custom price whose product has no live standard
// price: the standard price's delete took the custom ones with it, so this
// one left alone before and its standard price has gone since.
func entriesRestored(ctx context.Context, db database, p Principal, s *restoreState) error {
	var orphan bool
	err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM public.pricebook_entries e JOIN public.pricebooks b ON b.tenant_id=e.tenant_id AND b.id=e.pricebook2_id
 WHERE e.tenant_id=$1 AND e.id=ANY($2) AND NOT b.is_standard AND NOT EXISTS(SELECT FROM public.pricebook_entries se
 JOIN public.pricebooks sb ON sb.tenant_id=se.tenant_id AND sb.id=se.pricebook2_id AND sb.is_standard
 WHERE se.tenant_id=e.tenant_id AND se.product2_id=e.product2_id))`, p.Tenant, s.set["PricebookEntry"]).Scan(&orphan)
	if err != nil {
		return dbError(err)
	}
	if orphan {
		return errParentDeleted
	}
	return nil
}

// pairedRoot finds the bin root of a restored line's sync mirror: deleting
// one side of a synced line pair deletes the other as its own root. It comes
// back with the line while the pair is still syncing.
func pairedRoot(ctx context.Context, db database, p Principal, object, root string) (string, []Link, error) {
	var sql string
	switch object {
	case "OpportunityLineItem":
		sql = `SELECT q.id,q.restore_links::text FROM sc_bin.quote_line_items q
 JOIN sc_bin.opportunity_line_items l ON l.tenant_id=q.tenant_id AND l.id=$2
 JOIN public.opportunities o ON o.tenant_id=l.tenant_id AND o.id=l.opportunity_id AND o.synced_quote_id=q.quote_id
 WHERE q.tenant_id=$1 AND q.id=q.delete_root AND q.opportunity_line_item_id=$2 AND q.deleted_date>=now()-interval '` + binRetention + `'
 ORDER BY q.id LIMIT 1 FOR UPDATE OF q`
	case "QuoteLineItem":
		sql = `SELECT l.id,l.restore_links::text FROM sc_bin.opportunity_line_items l
 JOIN sc_bin.quote_line_items q ON q.tenant_id=l.tenant_id AND q.id=$2 AND q.opportunity_line_item_id=l.id
 JOIN public.quotes s ON s.tenant_id=q.tenant_id AND s.id=q.quote_id AND s.is_syncing
 WHERE l.tenant_id=$1 AND l.id=l.delete_root AND l.deleted_date>=now()-interval '` + binRetention + `'
 ORDER BY l.id LIMIT 1 FOR UPDATE OF l`
	default:
		return "", nil, nil
	}
	var pair string
	var raw *string
	err := db.QueryRow(ctx, sql, p.Tenant, root).Scan(&pair, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, dbError(err)
	}
	links, err := parseLinks(raw)
	return pair, links, err
}
