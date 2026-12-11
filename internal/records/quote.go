package records

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

func init() {
	registerHook("Quote", Hook{Before: withoutExtra(quoteBefore), After: quoteAfter, BeforeDelete: quoteBeforeDelete, Load: LoadDefer})
}

// The opportunity lookup is immutable, so we can discover it before taking
// the opportunity lock. Re-read the quote under lock in case it was deleted.
func lockQuote(ctx context.Context, db database, p Principal, quoteID string) (string, error) {
	var opportunity string
	if err := db.QueryRow(ctx, "SELECT opportunity_id FROM public.quotes WHERE tenant_id=$1 AND id=$2", p.Tenant, quoteID).Scan(&opportunity); err != nil {
		return "", dbError(err)
	}
	if err := lockOpportunity(ctx, db, p, opportunity, false); err != nil {
		return "", err
	}
	err := db.QueryRow(ctx, "SELECT opportunity_id FROM public.quotes WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", p.Tenant, quoteID).Scan(&opportunity)
	return opportunity, dbError(err)
}

func lockEditableQuote(ctx context.Context, db database, p Principal, id string) error {
	opportunity, err := lockQuote(ctx, db, p, id)
	if err != nil {
		return err
	}
	return lineOpportunityAccess(ctx, db, p, opportunity, false)
}

func quoteBefore(ctx context.Context, db database, p Principal, op, id string, data map[string]any) error {
	book, sent := data["Pricebook2Id"]
	if op == "update" {
		if err := lockEditableQuote(ctx, db, p, id); err != nil {
			return err
		}
		if !sent {
			return nil
		}
		var old string
		var lines, parentLines, syncing bool
		var parentBook *string
		err := db.QueryRow(ctx, `SELECT coalesce(q.pricebook2_id,''),o.pricebook2_id,o.has_opportunity_line_item,q.is_syncing,EXISTS(SELECT FROM public.quote_line_items WHERE tenant_id=$1 AND quote_id=$2)
 FROM public.quotes q JOIN public.opportunities o ON o.tenant_id=q.tenant_id AND o.id=q.opportunity_id
 WHERE q.tenant_id=$1 AND q.id=$2`, p.Tenant, id).Scan(&old, &parentBook, &parentLines, &syncing, &lines)
		if err != nil {
			return dbError(err)
		}
		next, _ := book.(string)
		if syncing && next == "" {
			return lineProblem("The price book cannot change while the quote is syncing", "Pricebook2Id")
		}
		if old != next && lines {
			return lineProblem("The price book cannot change while the quote has products", "Pricebook2Id")
		}
		if next != "" {
			if err := checkPricebook(ctx, db, p, next, old != next); err != nil {
				return err
			}
		}
		return quoteBookMatchesOpportunity(book, parentBook, parentLines)
	}
	opportunity := data["OpportunityId"].(string)
	if err := lineOpportunityAccess(ctx, db, p, opportunity, true); err != nil {
		return err
	}
	var account, parentBook *string
	var lines bool
	err := db.QueryRow(ctx, `SELECT account_id,pricebook2_id,has_opportunity_line_item FROM public.opportunities
 WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE`, p.Tenant, opportunity).Scan(&account, &parentBook, &lines)
	if errors.Is(err, pgx.ErrNoRows) {
		return unavailableTarget("OpportunityId")
	}
	if err != nil {
		return dbError(err)
	}
	if err := lineOpportunityAccess(ctx, db, p, opportunity, true); err != nil {
		return err
	}
	if account != nil {
		data["AccountId"] = *account
	}
	if (book == nil || book == "") && parentBook != nil {
		book = *parentBook
		data["Pricebook2Id"] = book
	}
	if next, _ := book.(string); next != "" {
		if err := checkPricebook(ctx, db, p, next, true); err != nil {
			return err
		}
	}
	return quoteBookMatchesOpportunity(book, parentBook, lines)
}

func quoteBookMatchesOpportunity(book any, parentBook *string, lines bool) error {
	if lines && parentBook != nil && book != *parentBook {
		return lineProblem("The quote's price book must match the opportunity's price book", "Pricebook2Id")
	}
	return nil
}

func quoteAfter(ctx context.Context, db database, p Principal, op, id string, before, after map[string]any) error {
	if after["IsSyncing"] == true && before["Pricebook2Id"] != after["Pricebook2Id"] && !p.Load {
		if _, err := db.Exec(ctx, "UPDATE public.opportunities SET pricebook2_id=$3,system_modstamp=now() WHERE tenant_id=$1 AND id=$2", p.Tenant, after["OpportunityId"], after["Pricebook2Id"]); err != nil {
			return dbError(err)
		}
	}
	if op == "create" || before["Tax"] != after["Tax"] || before["ShippingHandling"] != after["ShippingHandling"] {
		if deferDerived(ctx, p, "Quote", id) {
			return nil
		}
		return recomputeQuote(ctx, db, p, id)
	}
	return nil
}

func quoteBeforeDelete(ctx context.Context, db database, p Principal, id string) error {
	if err := lockEditableQuote(ctx, db, p, id); err != nil {
		return err
	}
	var opportunity string
	var synced bool
	if err := db.QueryRow(ctx, "SELECT opportunity_id,is_syncing FROM public.quotes WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&opportunity, &synced); err != nil {
		return dbError(err)
	}
	if synced {
		return stopQuoteSync(ctx, db, p, opportunity)
	}
	return nil
}
