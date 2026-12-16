package records

import "context"

type mirroringKey struct{}
type mirrorValues struct{ exact, total, subtotal string }

// A mirrored write uses ordinary entry, access and lookup checks. Its price
// comes from the source's stored result, including any retained exact total.
func applyMirrorPrice(ctx context.Context, data, extra map[string]any, quote bool) bool {
	v, ok := ctx.Value(mirroringKey{}).(mirrorValues)
	if !ok {
		return false
	}
	extra["total_exact"] = v.exact
	data["TotalPrice"] = v.total
	if quote {
		data["Subtotal"] = v.subtotal
	}
	return true
}

func writeLineMirror(ctx context.Context, db database, p Principal, target, parent, paired, source string, row map[string]any) error {
	var v mirrorValues
	sql := "SELECT total_exact::text,total_price::text,subtotal::text FROM public.quote_line_items WHERE tenant_id=$1 AND id=$2"
	parentField := "OpportunityId"
	if target == "QuoteLineItem" {
		parentField = "QuoteId"
		sql = "SELECT total_exact::text,total_price::text,round(quantity*unit_price,2)::text FROM public.opportunity_line_items WHERE tenant_id=$1 AND id=$2"
	}
	if err := db.QueryRow(ctx, sql, p.Tenant, source).Scan(&v.exact, &v.total, &v.subtotal); err != nil {
		return dbError(err)
	}
	ctx = context.WithValue(withoutRules(ctx), mirroringKey{}, v)
	data := map[string]any{}
	for _, field := range []string{"Quantity", "UnitPrice", "Discount", "ServiceDate", "SortOrder"} {
		data[field] = row[field]
	}
	if target == "QuoteLineItem" {
		qty, err := sentNumber(data, "Quantity", 12)
		if err != nil {
			return err
		}
		if qty != nil && qty.Sign() < 0 {
			return lineProblem("Quantity must be positive", "Quantity")
		}
	}
	if paired != "" {
		return updateWithMask(ctx, db, p, maskQuoteSync, target, paired, data)
	}
	data[parentField] = parent
	data["PricebookEntryId"] = row["PricebookEntryId"]
	id, err := createWithMask(ctx, db, p, maskQuoteSync, target, data)
	if err != nil {
		return err
	}
	q, o := source, id
	if target == "QuoteLineItem" {
		q, o = id, source
	}
	_, err = db.Exec(ctx, "UPDATE public.quote_line_items SET opportunity_line_item_id=$3,system_modstamp=now() WHERE tenant_id=$1 AND id=$2", p.Tenant, q, o)
	return dbError(err)
}

func mirrorQuoteLine(ctx context.Context, db database, p Principal, id string, row map[string]any, deleting bool) error {
	var opportunity string
	var active bool
	if err := db.QueryRow(ctx, "SELECT opportunity_id,is_syncing FROM public.quotes WHERE tenant_id=$1 AND id=$2", p.Tenant, row["QuoteId"]).Scan(&opportunity, &active); err != nil {
		return dbError(err)
	}
	if !active {
		return nil
	}
	paired, _ := row["OpportunityLineItemId"].(string)
	if deleting {
		if paired == "" {
			return nil
		}
		if err := deleteRecordWithMask(context.WithValue(ctx, mirroringKey{}, mirrorValues{}), db, p, maskQuoteSync, "OpportunityLineItem", paired); err != nil {
			return err
		}
	} else if err := writeLineMirror(ctx, db, p, "OpportunityLineItem", opportunity, paired, id, row); err != nil {
		return err
	}
	return rollUpOpportunity(ctx, db, p, opportunity)
}

// Delete the quote line before the FK clears the link to its opportunity line.
func mirrorOpportunityLine(ctx context.Context, db database, p Principal, id, opportunity string, row map[string]any) error {
	var quote, paired string
	if err := db.QueryRow(ctx, `SELECT coalesce(o.synced_quote_id,''),coalesce(q.id,'')
 FROM public.opportunities o LEFT JOIN public.quote_line_items q
 ON q.tenant_id=o.tenant_id AND q.quote_id=o.synced_quote_id AND q.opportunity_line_item_id=$3
 WHERE o.tenant_id=$1 AND o.id=$2`, p.Tenant, opportunity, id).Scan(&quote, &paired); err != nil {
		return dbError(err)
	}
	if quote == "" {
		return nil
	}
	if row == nil {
		if paired == "" {
			return nil
		}
		if err := deleteRecordWithMask(context.WithValue(ctx, mirroringKey{}, mirrorValues{}), db, p, maskQuoteSync, "QuoteLineItem", paired); err != nil {
			return err
		}
	} else if err := writeLineMirror(ctx, db, p, "QuoteLineItem", quote, paired, id, row); err != nil {
		return err
	}
	return recomputeQuote(ctx, db, p, quote)
}
