package records

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Lock the opportunity and check sharing before inspecting the
// quote's parent so that a hidden quote has the same response as a missing one.
func validateSyncedQuote(ctx context.Context, db database, p Principal, opportunity string, data map[string]any) error {
	value, sent := data["SyncedQuoteId"]
	if !sent {
		return nil
	}
	if err := lockOpportunity(ctx, db, p, opportunity, false); err != nil {
		return err
	}
	quote, _ := value.(string)
	if quote == "" {
		return nil
	}
	if err := checkLookups(ctx, db, p, "Opportunity", map[string]any{"SyncedQuoteId": quote}); err != nil {
		return err
	}
	var parent string
	var book *string
	err := db.QueryRow(ctx, "SELECT opportunity_id,pricebook2_id FROM public.quotes WHERE tenant_id=$1 AND id=$2", p.Tenant, quote).Scan(&parent, &book)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid("INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
	}
	if err != nil {
		return dbError(err)
	}
	if parent != opportunity {
		return lineProblem("The synced quote must belong to this opportunity", "SyncedQuoteId")
	}
	if book == nil {
		return lineProblem("Choose a price book for the quote before syncing", "SyncedQuoteId")
	}
	return nil
}

func lockSyncedQuote(ctx context.Context, db database, p Principal, opportunity string) error {
	_, err := db.Exec(ctx, `SELECT q.id FROM public.quotes q
 JOIN public.opportunities o ON o.synced_quote_id=q.id AND o.tenant_id=q.tenant_id
 WHERE o.tenant_id=$1 AND o.id=$2 FOR NO KEY UPDATE OF q`, p.Tenant, opportunity)
	return dbError(err)
}

func stopQuoteSync(ctx context.Context, db database, p Principal, opportunityID string) error {
	if err := lockOpportunity(ctx, db, p, opportunityID, false); err != nil {
		return err
	}
	var old string
	err := db.QueryRow(ctx, `UPDATE public.quotes SET is_syncing=false,system_modstamp=now() WHERE tenant_id=$1 AND opportunity_id=$2 AND is_syncing RETURNING id`, p.Tenant, opportunityID).Scan(&old)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return dbError(err)
	}
	if _, err = db.Exec(ctx, "UPDATE public.quote_line_items SET opportunity_line_item_id=NULL,system_modstamp=now() WHERE tenant_id=$1 AND quote_id=$2", p.Tenant, old); err != nil {
		return dbError(err)
	}
	_, err = db.Exec(ctx, "UPDATE public.opportunities SET synced_quote_id=NULL,system_modstamp=now() WHERE tenant_id=$1 AND id=$2 AND synced_quote_id=$3", p.Tenant, opportunityID, old)
	return dbError(err)
}

func startQuoteSync(ctx context.Context, db database, p Principal, opportunityID, quoteID string) error {
	if err := lockSyncedQuote(ctx, db, p, opportunityID); err != nil {
		return err
	}
	var previous, lines []string
	err := db.QueryRow(ctx, `SELECT ARRAY(SELECT id FROM public.opportunity_line_items WHERE tenant_id=$1 AND opportunity_id=$2 ORDER BY id),
 ARRAY(SELECT id FROM public.quote_line_items WHERE tenant_id=$1 AND quote_id=$3 ORDER BY id)`, p.Tenant, opportunityID, quoteID).Scan(&previous, &lines)
	if err != nil {
		return dbError(err)
	}
	guarded := context.WithValue(withoutRules(ctx), mirroringKey{}, mirrorValues{})
	// The opportunity row lock serializes writers of both sets of lines during replacement.
	for _, id := range previous {
		if err := deleteRecordWithMask(guarded, db, p, maskQuoteSync, "OpportunityLineItem", id); err != nil {
			return err
		}
	}
	_, err = db.Exec(ctx, `UPDATE public.opportunities o SET pricebook2_id=q.pricebook2_id,system_modstamp=now() FROM public.quotes q
 WHERE o.tenant_id=$1 AND o.id=$2 AND q.tenant_id=o.tenant_id AND q.id=$3`, p.Tenant, opportunityID, quoteID)
	if err != nil {
		return dbError(err)
	}
	if _, err = db.Exec(ctx, "UPDATE public.quotes SET is_syncing=true,system_modstamp=now() WHERE tenant_id=$1 AND id=$2", p.Tenant, quoteID); err != nil {
		return dbError(err)
	}
	obj, err := p.Catalog.Object("QuoteLineItem")
	if err != nil {
		return err
	}
	for _, id := range lines {
		row, err := hookRow(ctx, db, p, obj, id, false)
		if err != nil {
			return err
		}
		if err := writeLineMirror(ctx, db, p, "OpportunityLineItem", opportunityID, "", id, row); err != nil {
			return err
		}
	}
	return rollUpOpportunity(ctx, db, p, opportunityID)
}

// loadQuoteSyncLink records a load's SyncedQuoteId on the quotes: the named
// quote is syncing and no other quote of the opportunity is. Lines are not
// touched; both sides load as data.
func loadQuoteSyncLink(ctx context.Context, db database, p Principal, opportunityID string, quote any) error {
	_, err := db.Exec(ctx, `UPDATE public.quotes SET is_syncing=coalesce(id=$3::varchar,false),system_modstamp=now()
 WHERE tenant_id=$1 AND opportunity_id=$2 AND (is_syncing OR id=$3::varchar)`, p.Tenant, opportunityID, quote)
	return dbError(err)
}
