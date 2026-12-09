package records

import "context"

// Caller holds the quote lock. Sum the displayed line amounts at their stored
// precision so the quote agrees with the lines, including fractional cents.
func recomputeQuote(ctx context.Context, db database, p Principal, quoteID string) error {
	_, err := db.Exec(ctx, `UPDATE public.quotes q SET system_modstamp=now(),line_item_count=t.lines,
 subtotal=t.subtotal,total_price=t.total,discount=greatest(t.subtotal-t.total,0)*100/nullif(t.subtotal,0),
 grand_total=t.total+coalesce(q.tax,0)+coalesce(q.shipping_handling,0)
 FROM (SELECT count(*) AS lines,coalesce(sum(subtotal),0) AS subtotal,coalesce(sum(total_price),0) AS total
 FROM public.quote_line_items WHERE tenant_id=$1 AND quote_id=$2) t
 WHERE q.tenant_id=$1 AND q.id=$2`, p.Tenant, quoteID)
	return dbError(err)
}
