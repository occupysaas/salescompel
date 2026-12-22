package records

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/soql"
)

// Line item rules (Plan 39). A write holds the opportunity's lock until the
// transaction ends, so its lines and Amount change together. The synced
// quote is locked immediately after the opportunity, before catalog or line locks.

func init() {
	registerHook("OpportunityLineItem", Hook{
		ValidationError: lineValidationError,
		Before:          lineItemBefore,
		After:           lineItemAfter,
		BeforeDelete:    lineItemBeforeDelete,
		AfterDelete:     lineItemAfterDelete,
		Load:            LoadDefer,
	})
}

// lineOpportunityAccess needs Edit on the opportunity's record. A hidden one
// answers like an unknown one: a bad lookup on create, else an unknown line.
func lineOpportunityAccess(ctx context.Context, db database, p Principal, opportunity string, create bool) error {
	o, err := p.Catalog.Object("Opportunity")
	if err != nil {
		return err
	}
	read, edit, err := recordAccess(ctx, db, p, o, opportunity, soql.LevelEdit)
	switch {
	case err != nil:
		return err
	case !read && create:
		return unavailableTarget("OpportunityId")
	case !read:
		return dbError(pgx.ErrNoRows)
	case !edit:
		return errInsufficientAccess
	}
	return nil
}

// lockOpportunity serializes writes to the opportunity's lines and Amount.
// Only a delete takes the lock that also holds up new lookups to the row;
// other writes take the lock an UPDATE takes itself (see #51).
func lockOpportunity(ctx context.Context, db database, p Principal, id string, deleting bool) error {
	lock := " FOR NO KEY UPDATE"
	if deleting {
		lock = " FOR UPDATE"
	}
	var locked string
	return dbError(db.QueryRow(ctx, "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2"+lock, p.Tenant, id).Scan(&locked))
}

func lockOpportunityLines(ctx context.Context, db database, p Principal, opportunity string) error {
	_, err := db.Exec(ctx, "SELECT id FROM public.opportunity_line_items WHERE tenant_id=$1 AND opportunity_id=$2 ORDER BY id FOR UPDATE", p.Tenant, opportunity)
	return dbError(err)
}

// lockLineItem checks access to a stored line and locks its opportunity and
// then the line. Ownership may change while it waits, so it checks twice.
func lockLineItem(ctx context.Context, db database, p Principal, id string) (lineValues, error) {
	var out lineValues
	// The opportunity never changes, so it can be read before it is locked.
	var opportunity string
	if err := db.QueryRow(ctx, "SELECT opportunity_id FROM public.opportunity_line_items WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&opportunity); err != nil {
		return out, dbError(err)
	}
	if err := lineOpportunityAccess(ctx, db, p, opportunity, false); err != nil {
		return out, err
	}
	if err := lockOpportunity(ctx, db, p, opportunity, false); err != nil {
		return out, err
	}
	if err := lockSyncedQuote(ctx, db, p, opportunity); err != nil {
		return out, err
	}
	// The opportunity serializes both directions. Take the existing quote
	// line lock first as well, in the same order as a quote-originating edit.
	if _, err := db.Exec(ctx, `SELECT id FROM public.quote_line_items
 WHERE tenant_id=$1 AND opportunity_line_item_id=$2 FOR NO KEY UPDATE`, p.Tenant, id); err != nil {
		return out, dbError(err)
	}
	if err := db.QueryRow(ctx, `SELECT quantity::text,coalesce(discount,0)::text,unit_price::text,total_exact::text
		FROM public.opportunity_line_items WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, p.Tenant, id).Scan(&out.quantity, &out.discount, &out.unitPrice, &out.totalExact); err != nil {
		return out, dbError(err)
	}
	return out, lineOpportunityAccess(ctx, db, p, opportunity, false)
}

func lineItemBefore(ctx context.Context, db database, p Principal, op, id string, data, extra map[string]any) error {
	var stored *lineValues
	if op == "create" {
		if err := lineItemReferences(ctx, db, p, data); err != nil {
			return err
		}
	} else {
		line, err := lockLineItem(ctx, db, p, id)
		if err != nil {
			return err
		}
		stored = &line
	}
	if applyMirrorPrice(ctx, data, extra, false) {
		return nil
	}
	price, err := linePrices(stored, data)
	if err != nil || price == nil {
		return err
	}
	data["UnitPrice"], data["TotalPrice"], extra["total_exact"] = price.unit, price.total, price.exact
	return nil
}

// lineItemReferences checks and locks what a new line refers to, and sets the
// values that the line copies.
func lineItemReferences(ctx context.Context, db database, p Principal, data map[string]any) error {
	const entryField = "PricebookEntryId"
	for _, object := range []string{"PricebookEntry", "Product2", "Pricebook2"} {
		if err := readableTarget(p, object, entryField); err != nil {
			return err
		}
	}
	opportunity, _ := data["OpportunityId"].(string)
	entry, _ := data[entryField].(string)
	if err := lineOpportunityAccess(ctx, db, p, opportunity, true); err != nil {
		return err
	}
	missing := func(err error, field string) error {
		if errors.Is(err, pgx.ErrNoRows) {
			return unavailableTarget(field)
		}
		return dbError(err)
	}
	var opportunityName string
	var opportunityBook *string
	if err := db.QueryRow(ctx, "SELECT name,pricebook2_id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", p.Tenant, opportunity).Scan(&opportunityName, &opportunityBook); err != nil {
		return missing(err, "OpportunityId")
	}
	if err := lineOpportunityAccess(ctx, db, p, opportunity, true); err != nil {
		return err
	}

	if err := lockSyncedQuote(ctx, db, p, opportunity); err != nil {
		return err
	}
	// The parents of an entry never change, so they can be read before the locks.
	var book, product string
	if err := db.QueryRow(ctx, "SELECT pricebook2_id,product2_id FROM public.pricebook_entries WHERE tenant_id=$1 AND id=$2", p.Tenant, entry).Scan(&book, &product); err != nil {
		return missing(err, entryField)
	}
	var bookActive, entryActive bool
	var productName string
	var productCode, listPrice *string
	if err := db.QueryRow(ctx, "SELECT is_active FROM public.pricebooks WHERE tenant_id=$1 AND id=$2 FOR SHARE", p.Tenant, book).Scan(&bookActive); err != nil {
		return missing(err, entryField)
	}
	if err := db.QueryRow(ctx, "SELECT name,product_code FROM public.products WHERE tenant_id=$1 AND id=$2 FOR SHARE", p.Tenant, product).Scan(&productName, &productCode); err != nil {
		return missing(err, entryField)
	}
	if err := db.QueryRow(ctx, "SELECT is_active,unit_price::text FROM public.pricebook_entries WHERE tenant_id=$1 AND id=$2 FOR SHARE", p.Tenant, entry).Scan(&entryActive, &listPrice); err != nil {
		return missing(err, entryField)
	}
	if !entryActive || !bookActive {
		return lineProblem("The price book entry is not active", entryField)
	}
	if opportunityBook != nil && *opportunityBook != book {
		return lineProblem("The price book entry is not in the opportunity's price book", entryField)
	}
	if err := sameCurrency(ctx, db, p, "public.opportunities", opportunity, entry, entryField); err != nil {
		return err
	}
	data["Name"], data["Product2Id"] = opportunityName+" "+productName, product
	data["ProductCode"], data["ListPrice"] = nil, nil
	if productCode != nil {
		data["ProductCode"] = *productCode
	}
	if listPrice != nil {
		data["ListPrice"] = *listPrice
	}
	return nil
}

func lineItemAfter(ctx context.Context, db database, p Principal, _, id string, _, data map[string]any) error {
	opportunity, _ := data["OpportunityId"].(string)
	if ctx.Value(mirroringKey{}) != nil {
		return nil
	}
	if !p.Load { // a load brings the synced quote's lines as data
		if err := mirrorOpportunityLine(ctx, db, p, id, opportunity, data); err != nil {
			return err
		}
	}
	return updateOpportunityTotals(ctx, db, p, opportunity)
}

func updateOpportunityTotals(ctx context.Context, db database, p Principal, opportunity string) error {
	if deferDerived(ctx, p, "Opportunity", opportunity) {
		return nil
	}
	return rollUpOpportunity(ctx, db, p, opportunity)
}

func lineItemBeforeDelete(ctx context.Context, db database, p Principal, id string) error {
	if _, err := lockLineItem(ctx, db, p, id); err != nil {
		return err
	}
	if p.Load || ctx.Value(mirroringKey{}) != nil {
		return nil
	}
	var opportunity string
	if err := db.QueryRow(ctx, "SELECT opportunity_id FROM public.opportunity_line_items WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&opportunity); err != nil {
		return dbError(err)
	}
	return mirrorOpportunityLine(ctx, db, p, id, opportunity, nil)
}

func lineItemAfterDelete(ctx context.Context, db database, p Principal, _ string, before map[string]any) error {
	if ctx.Value(mirroringKey{}) != nil {
		return nil
	}
	opportunity, _ := before["OpportunityId"].(string)
	return updateOpportunityTotals(ctx, db, p, opportunity)
}

// rollUpOpportunity writes what an opportunity takes from its line items. The
// caller holds the opportunity's lock. It is a direct write because an ordinary
// update would refuse the flag and ignore the Amount.
func rollUpOpportunity(ctx context.Context, db database, p Principal, id string) error {
	o, err := p.Catalog.Object("Opportunity")
	if err != nil {
		return err
	}
	before, err := hookRow(ctx, db, p, o, id, true)
	if err != nil {
		return err
	}
	var lines int
	var amount *string
	if err = db.QueryRow(ctx, "SELECT count(*),round(sum(total_exact),2)::text FROM public.opportunity_line_items WHERE tenant_id=$1 AND opportunity_id=$2", p.Tenant, id).Scan(&lines, &amount); err != nil {
		return dbError(err)
	}
	if lines == 0 {
		_, err = db.Exec(ctx, "UPDATE public.opportunities SET has_opportunity_line_item=false,system_modstamp=now() WHERE tenant_id=$1 AND id=$2", p.Tenant, id)
	} else {
		_, err = db.Exec(ctx, `UPDATE public.opportunities SET has_opportunity_line_item=true,amount=$3::numeric,system_modstamp=now(),
			pricebook2_id=coalesce(pricebook2_id,(SELECT e.pricebook2_id FROM public.opportunity_line_items l
				JOIN public.pricebook_entries e ON e.tenant_id=l.tenant_id AND e.id=l.pricebook_entry_id
				WHERE l.tenant_id=$1 AND l.opportunity_id=$2 ORDER BY l.id LIMIT 1))
			WHERE tenant_id=$1 AND id=$2`, p.Tenant, id, amount)
	}
	if err != nil {
		return dbError(err)
	}
	after, err := hookRow(ctx, db, p, o, id, false)
	if err != nil {
		return err
	}
	return opportunityAfter(ctx, db, p, "update", id, before, after)
}
