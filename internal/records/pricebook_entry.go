package records

import (
	"context"
	"errors"
	"salescompel/internal/metadata"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
)

func init() {
	registerHook("PricebookEntry", Hook{Before: entryBefore, After: entryAfter, BeforeDelete: entryBeforeDelete, Load: LoadKeep})
}

// entryParents holds what an entry takes from its locked price book and product.
type entryParents struct {
	standard bool
	name     string
	code     *string
}

// lockEntryParents locks the price book and then the product. The product's
// lock makes the writes to its entries run one at a time, so that a statement
// after it sees every committed entry of the product.
func lockEntryParents(ctx context.Context, db database, p Principal, op, book, product string) (entryParents, error) {
	var out entryParents
	missing := func(err error, field string) error {
		if op == "create" && errors.Is(err, pgx.ErrNoRows) {
			return unavailableTarget(field)
		}
		return dbError(err)
	}
	if err := db.QueryRow(ctx, "SELECT is_standard FROM public.pricebooks WHERE tenant_id=$1 AND id=$2 FOR SHARE", p.Tenant, book).Scan(&out.standard); err != nil {
		return out, missing(err, "Pricebook2Id")
	}
	if err := db.QueryRow(ctx, "SELECT name,product_code FROM public.products WHERE tenant_id=$1 AND id=$2 FOR UPDATE", p.Tenant, product).Scan(&out.name, &out.code); err != nil {
		return out, missing(err, "Product2Id")
	}
	return out, nil
}

// standardPrice reads the product's price in the standard price book. The
// caller holds the product's lock.
// In a multi-currency tenant it is the standard price in currency (S16).
func standardPrice(ctx context.Context, db database, p Principal, product, currency string, needActive bool) (string, error) {
	var price string
	var active bool
	err := db.QueryRow(ctx, `SELECT e.unit_price::text,e.is_active FROM public.pricebook_entries e
		JOIN public.pricebooks b ON b.tenant_id=e.tenant_id AND b.id=e.pricebook2_id
		WHERE e.tenant_id=$1 AND e.product2_id=$2 AND b.is_standard AND e.unit_price IS NOT NULL
		AND coalesce(e.currency_iso_code,'')=$3`, p.Tenant, product, currency).Scan(&price, &active)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", dbError(err)
	}
	if err != nil || needActive && !active {
		return "", invalid("STANDARD_PRICE_NOT_DEFINED", "The product needs an active standard price first")
	}
	return price, nil
}

func emptyPrice(v any) bool { return v == nil || v == "" }

// checkEntryPrice refuses a price that is negative once it has its two decimals.
func checkEntryPrice(v any) error {
	if emptyPrice(v) {
		return nil
	}
	text, err := fieldtype.Decimal(v, 18, 2)
	if err != nil {
		return fieldProblem("NUMBER_OUTSIDE_VALID_RANGE", "Number is outside the field's valid range", "UnitPrice")
	}
	if strings.HasPrefix(text, "-") {
		return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Price cannot be negative", "UnitPrice")
	}
	return nil
}

func entryBefore(ctx context.Context, db database, p Principal, op, id string, data, _ map[string]any) error {
	if op == "create" {
		return entryBeforeCreate(ctx, db, p, data)
	}
	return entryBeforeUpdate(ctx, db, p, id, data)
}

func entryBeforeCreate(ctx context.Context, db database, p Principal, data map[string]any) error {
	if err := readableTarget(p, "Pricebook2", "Pricebook2Id"); err != nil {
		return err
	}
	if err := readableTarget(p, "Product2", "Product2Id"); err != nil {
		return err
	}
	book, _ := data["Pricebook2Id"].(string)
	product, _ := data["Product2Id"].(string)
	parents, err := lockEntryParents(ctx, db, p, "create", book, product)
	if err != nil {
		return err
	}
	data["Name"], data["ProductCode"] = parents.name, nil
	if parents.code != nil {
		data["ProductCode"] = *parents.code
	}
	var standard string
	if parents.standard {
		data["UseStandardPrice"] = false
	} else if standard, err = standardPrice(ctx, db, p, product, entryCurrency(p, data), true); err != nil {
		return err
	}
	if err = checkEntryPrice(data["UnitPrice"]); err != nil {
		return err
	}
	if data["UseStandardPrice"] == true {
		data["UnitPrice"] = standard
	} else if emptyPrice(data["UnitPrice"]) {
		return fieldProblem("REQUIRED_FIELD_MISSING", "Required value is missing", "UnitPrice")
	}
	return nil
}

func entryBeforeUpdate(ctx context.Context, db database, p Principal, id string, data map[string]any) error {
	// The parents never change, so they can be read before they are locked.
	var book, product string
	if err := db.QueryRow(ctx, "SELECT pricebook2_id,product2_id FROM public.pricebook_entries WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&book, &product); err != nil {
		return dbError(err)
	}
	parents, err := lockEntryParents(ctx, db, p, "update", book, product)
	if err != nil {
		return err
	}
	var wasActive, useStandard bool
	var currency string
	if err = db.QueryRow(ctx, "SELECT is_active,use_standard_price,coalesce(currency_iso_code,'') FROM public.pricebook_entries WHERE tenant_id=$1 AND id=$2 FOR UPDATE", p.Tenant, id).Scan(&wasActive, &useStandard, &currency); err != nil {
		return dbError(err)
	}
	if v, sent := data["UseStandardPrice"]; sent {
		if parents.standard {
			data["UseStandardPrice"] = false
		}
		useStandard = v == true
	}
	if !parents.standard {
		activated := data["IsActive"] == true && !wasActive
		if activated || useStandard {
			standard, e := standardPrice(ctx, db, p, product, currency, activated)
			if e != nil {
				return e
			}
			if useStandard {
				if e = checkEntryPrice(data["UnitPrice"]); e != nil {
					return e
				}
				data["UnitPrice"] = standard
				return nil
			}
		}
	}
	price, sent := data["UnitPrice"]
	if sent && emptyPrice(price) {
		return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Price cannot be empty", "UnitPrice")
	}
	return checkEntryPrice(price)
}

// entryAfter carries a changed price to the custom entries that use the
// standard price and to ListPrice on the line items of every changed entry.
func entryAfter(ctx context.Context, db database, p Principal, op, id string, before, data map[string]any) error {
	if op != "update" || before["UnitPrice"] == data["UnitPrice"] {
		return nil
	}
	changed := []string{id}
	var standard bool
	if err := db.QueryRow(ctx, "SELECT is_standard FROM public.pricebooks WHERE tenant_id=$1 AND id=$2", p.Tenant, data["Pricebook2Id"]).Scan(&standard); err != nil {
		return dbError(err)
	}
	if standard {
		product, _ := data["Product2Id"].(string)
		if err := lockProductEntries(ctx, db, p, product); err != nil {
			return err
		}
		if err := noteStamps(ctx, db, p, "public.pricebook_entries", "product2_id=$2 AND use_standard_price AND id<>$3", product, id); err != nil {
			return err
		}
		rows, err := db.Query(ctx, `UPDATE public.pricebook_entries e SET unit_price=s.unit_price,system_modstamp=now() FROM public.pricebook_entries s
			WHERE e.tenant_id=$1 AND e.product2_id=$2 AND e.use_standard_price AND e.id<>$3 AND s.tenant_id=e.tenant_id AND s.id=$3
			AND coalesce(e.currency_iso_code,'')=coalesce(s.currency_iso_code,'')
			RETURNING e.id`, p.Tenant, product, id)
		if err != nil {
			return dbError(err)
		}
		followers, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return dbError(err)
		}
		changed = append(changed, followers...)
	}
	if _, err := db.Exec(ctx, "SELECT id FROM public.opportunity_line_items WHERE tenant_id=$1 AND pricebook_entry_id=ANY($2::text[]) ORDER BY id FOR UPDATE", p.Tenant, changed); err != nil {
		return dbError(err)
	}
	if err := noteStamps(ctx, db, p, "public.opportunity_line_items", "pricebook_entry_id=ANY($2::text[])", changed); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `UPDATE public.opportunity_line_items l SET list_price=e.unit_price,system_modstamp=now() FROM public.pricebook_entries e
		WHERE l.tenant_id=$1 AND l.pricebook_entry_id=ANY($2::text[]) AND e.tenant_id=l.tenant_id AND e.id=l.pricebook_entry_id`, p.Tenant, changed)
	return dbError(err)
}

// entryBeforeDelete removes the custom entries together with the standard one.
func entryBeforeDelete(ctx context.Context, db database, p Principal, id string) error {
	var product string
	if err := db.QueryRow(ctx, "SELECT product2_id FROM public.pricebook_entries WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&product); err != nil {
		return dbError(err)
	}
	if err := lockProduct(ctx, db, p, product); err != nil {
		return err
	}
	var standard bool
	if err := db.QueryRow(ctx, `SELECT b.is_standard FROM public.pricebook_entries e JOIN public.pricebooks b ON b.tenant_id=e.tenant_id AND b.id=e.pricebook2_id
		WHERE e.tenant_id=$1 AND e.id=$2`, p.Tenant, id).Scan(&standard); err != nil {
		return dbError(err)
	}
	if !standard {
		return nil
	}
	if err := lockProductEntries(ctx, db, p, product); err != nil {
		return err
	}
	// The product's other prices go with its standard price, into the bin
	// under the deleted entry.
	// In a multi-currency tenant, only the prices in the same currency.
	rows, err := db.Query(ctx, `SELECT o.id FROM public.pricebook_entries o JOIN public.pricebook_entries d ON d.tenant_id=o.tenant_id AND d.id=$3
		WHERE o.tenant_id=$1 AND o.product2_id=$2 AND o.id<>$3 AND coalesce(o.currency_iso_code,'')=coalesce(d.currency_iso_code,'') ORDER BY o.id`, p.Tenant, product, id)
	if err != nil {
		return dbError(err)
	}
	others, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return dbError(err)
	}
	return binAlong(ctx, db, p, id, "PricebookEntry", others)
}

// entryCurrency is the currency a new entry will get: the one sent, else
// the user's (D54-11). Empty in a single-currency tenant.
func entryCurrency(p Principal, data map[string]any) string {
	if p.Catalog == nil || !p.Catalog.MultiCurrency {
		return ""
	}
	if code, ok := data[metadata.CurrencyField].(string); ok {
		return code
	}
	return UserCurrency(p).Code
}
