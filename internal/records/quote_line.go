package records

import (
	"context"
	"errors"
	"maps"
	"math/big"

	"github.com/jackc/pgx/v5"
)

func init() {
	registerHook("QuoteLineItem", Hook{Before: quoteLineBefore, After: quoteLineAfter, BeforeDelete: quoteLineBeforeDelete, AfterDelete: quoteLineAfterDelete, ValidationError: lineValidationError, Load: LoadDefer})
}

func quoteLinePrice(stored *lineValues, sent map[string]any) (*linePrice, error) {
	if _, unitSent := sent["UnitPrice"]; stored != nil && !unitSent {
		_, quantitySent := sent["Quantity"]
		_, discountSent := sent["Discount"]
		if !quantitySent && !discountSent {
			return nil, nil
		}
		// Quote line totals are derived only from the sales price.
		sent = maps.Clone(sent)
		sent["UnitPrice"] = stored.unitPrice
	}
	price, err := linePrices(stored, sent)
	if err != nil || price == nil {
		return price, err
	}
	quantity, err := sentNumber(sent, "Quantity", 12)
	if err != nil {
		return nil, err
	}
	if quantity == nil {
		quantity, err = storedNumber(stored.quantity)
		if err != nil {
			return nil, err
		}
	}
	if quantity.Sign() < 0 {
		return nil, lineProblem("Quantity must be positive", "Quantity")
	}
	unit, err := storedNumber(price.unit)
	if err != nil {
		return nil, err
	}
	price.subtotal = decimalText(new(big.Rat).Mul(quantity, unit), 2)
	return price, nil
}

func lockQuoteLine(ctx context.Context, db database, p Principal, id string) (*lineValues, error) {
	var quote string
	if err := db.QueryRow(ctx, "SELECT quote_id FROM public.quote_line_items WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&quote); err != nil {
		return nil, dbError(err)
	}
	if err := lockEditableQuote(ctx, db, p, quote); err != nil {
		return nil, err
	}
	// Leave totalExact empty because quote lines always reprice from the stored UnitPrice.
	var line lineValues
	err := db.QueryRow(ctx, `SELECT quantity::text,coalesce(discount,0)::text,unit_price::text
 FROM public.quote_line_items WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE`, p.Tenant, id).Scan(&line.quantity, &line.discount, &line.unitPrice)
	return &line, dbError(err)
}

func quoteLineBefore(ctx context.Context, db database, p Principal, op, id string, data, extra map[string]any) error {
	var stored *lineValues
	var err error
	if op == "create" {
		err = quoteLineReferences(ctx, db, p, data)
	} else {
		stored, err = lockQuoteLine(ctx, db, p, id)
	}
	if err != nil {
		return err
	}
	if applyMirrorPrice(ctx, data, extra, true) {
		return nil
	}
	price, err := quoteLinePrice(stored, data)
	if err != nil || price == nil {
		return err
	}
	data["UnitPrice"], data["Subtotal"], data["TotalPrice"], extra["total_exact"] = price.unit, price.subtotal, price.total, price.exact
	return nil
}

func quoteLineReferences(ctx context.Context, db database, p Principal, data map[string]any) error {
	const field = "PricebookEntryId"
	for _, obj := range []string{"PricebookEntry", "Pricebook2", "Product2"} {
		if err := readableTarget(p, obj, field); err != nil {
			return err
		}
	}
	// Check access before locking, then recheck because sharing can change while we wait.
	if err := checkLookups(ctx, db, p, "QuoteLineItem", data); err != nil {
		return err
	}
	quote := data["QuoteId"].(string)
	if _, err := lockQuote(ctx, db, p, quote); err != nil {
		var api *APIError
		if errors.As(err, &api) && api.Code == "NOT_FOUND" {
			return unavailableTarget("QuoteId")
		}
		return err
	}
	var book *string
	if err := db.QueryRow(ctx, "SELECT pricebook2_id FROM public.quotes WHERE tenant_id=$1 AND id=$2", p.Tenant, quote).Scan(&book); err != nil {
		return dbError(err)
	}
	if err := checkLookups(ctx, db, p, "QuoteLineItem", data); err != nil {
		return err
	}
	if book == nil {
		return lineProblem("Choose a price book for the quote before adding products", field)
	}
	// Entry parents are immutable. Lock the book, product and entry in the
	// same order as the product catalog writers.
	entry := data[field]
	var entryBook, product string
	err := db.QueryRow(ctx, "SELECT pricebook2_id,product2_id FROM public.pricebook_entries WHERE tenant_id=$1 AND id=$2", p.Tenant, entry).Scan(&entryBook, &product)
	if err != nil {
		return quoteEntryError(err)
	}
	var bookActive, entryActive bool
	var price string
	if err := db.QueryRow(ctx, "SELECT is_active FROM public.pricebooks WHERE tenant_id=$1 AND id=$2 FOR SHARE", p.Tenant, entryBook).Scan(&bookActive); err != nil {
		return quoteEntryError(err)
	}
	if err := db.QueryRow(ctx, "SELECT id FROM public.products WHERE tenant_id=$1 AND id=$2 FOR SHARE", p.Tenant, product).Scan(&product); err != nil {
		return quoteEntryError(err)
	}
	if err := db.QueryRow(ctx, "SELECT unit_price::text,is_active FROM public.pricebook_entries WHERE tenant_id=$1 AND id=$2 FOR SHARE", p.Tenant, entry).Scan(&price, &entryActive); err != nil {
		return quoteEntryError(err)
	}
	if !bookActive || !entryActive {
		return lineProblem("The price book entry is not active", field)
	}
	if entryBook != *book {
		return lineProblem("The price book entry is not in the quote's price book", field)
	}
	if err := sameCurrency(ctx, db, p, "public.quotes", quote, entry.(string), field); err != nil {
		return err
	}
	data["ListPrice"], data["Product2Id"] = price, product
	if _, ok := data["UnitPrice"]; !ok {
		data["UnitPrice"] = price
	}
	return nil
}

func quoteEntryError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return unavailableTarget("PricebookEntryId")
	}
	return dbError(err)
}

func quoteLineAfter(ctx context.Context, db database, p Principal, _, id string, _, data map[string]any) error {
	return quoteLineChanged(ctx, db, p, id, data, false)
}

func quoteLineBeforeDelete(ctx context.Context, db database, p Principal, id string) error {
	_, err := lockQuoteLine(ctx, db, p, id)
	return err
}

func quoteLineAfterDelete(ctx context.Context, db database, p Principal, id string, before map[string]any) error {
	return quoteLineChanged(ctx, db, p, id, before, true)
}

func quoteLineChanged(ctx context.Context, db database, p Principal, id string, data map[string]any, deleting bool) error {
	if ctx.Value(mirroringKey{}) != nil {
		return nil
	}
	if !p.Load { // a load brings the opportunity's lines as data
		if err := mirrorQuoteLine(ctx, db, p, id, data, deleting); err != nil {
			return err
		}
	}
	quote := data["QuoteId"].(string)
	if deferDerived(ctx, p, "Quote", quote) {
		return nil
	}
	return recomputeQuote(ctx, db, p, quote)
}
