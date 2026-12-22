package records

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Product and price book rules (Plan 39). Locks are always taken in the order
// price book, product, entries by id, line items by id.

func init() {
	registerHook("Product2", Hook{After: productAfter, BeforeDelete: productBeforeDelete, Load: LoadKeep})
	registerHook("Pricebook2", Hook{BeforeDelete: pricebookBeforeDelete, Load: LoadKeep})
}

// unavailableTarget answers alike for a lookup target that does not exist and
// for one the caller cannot read.
func unavailableTarget(field string) error {
	return fieldProblem("INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced", field)
}

// readableTarget refuses a lookup to an object the caller cannot read, with
// the price book's own field name. checkLookups refuses it too, later.
func readableTarget(p Principal, object, field string) error {
	if Readable(p, object) {
		return nil
	}
	return unavailableTarget(field)
}

// checkPricebook checks an opportunity's price book. A new choice must be
// active, as for a line item's entry; a stored one is kept even when it has
// been deactivated since. It takes no lock: the opportunity is locked before
// its price book.
func checkPricebook(ctx context.Context, db database, p Principal, id string, changing bool) error {
	if err := readableTarget(p, "Pricebook2", "Pricebook2Id"); err != nil {
		return err
	}
	var active bool
	if err := db.QueryRow(ctx, "SELECT is_active FROM public.pricebooks WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&active); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return unavailableTarget("Pricebook2Id")
		}
		return dbError(err)
	}
	if changing && !active {
		return lineProblem("The price book is not active", "Pricebook2Id")
	}
	return nil
}

// lockProduct serializes all writes to the product's entries.
func lockProduct(ctx context.Context, db database, p Principal, id string) error {
	var locked string
	return dbError(db.QueryRow(ctx, "SELECT id FROM public.products WHERE tenant_id=$1 AND id=$2 FOR UPDATE", p.Tenant, id).Scan(&locked))
}

func lockProductEntries(ctx context.Context, db database, p Principal, product string) error {
	_, err := db.Exec(ctx, "SELECT id FROM public.pricebook_entries WHERE tenant_id=$1 AND product2_id=$2 ORDER BY id FOR UPDATE", p.Tenant, product)
	return dbError(err)
}

// productAfter copies a changed name or code to the entries and line items.
func productAfter(ctx context.Context, db database, p Principal, op, id string, before, data map[string]any) error {
	if op != "update" || before["Name"] == data["Name"] && before["ProductCode"] == data["ProductCode"] {
		return nil
	}
	if err := lockProductEntries(ctx, db, p, id); err != nil {
		return err
	}
	if err := noteStamps(ctx, db, p, "public.pricebook_entries", "product2_id=$2", id); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `UPDATE public.pricebook_entries e SET name=pr.name,product_code=pr.product_code,system_modstamp=now()
		FROM public.products pr WHERE e.tenant_id=$1 AND e.product2_id=$2 AND pr.tenant_id=e.tenant_id AND pr.id=e.product2_id`, p.Tenant, id); err != nil {
		return dbError(err)
	}
	if _, err := db.Exec(ctx, "SELECT id FROM public.opportunity_line_items WHERE tenant_id=$1 AND product2_id=$2 ORDER BY id FOR UPDATE", p.Tenant, id); err != nil {
		return dbError(err)
	}
	if err := noteStamps(ctx, db, p, "public.opportunity_line_items", "product2_id=$2", id); err != nil {
		return err
	}
	// A statement of its own: one that also waits for the locks would use an
	// opportunity name it read before waiting.
	_, err := db.Exec(ctx, `UPDATE public.opportunity_line_items l SET product_code=pr.product_code,name=o.name||' '||pr.name,system_modstamp=now()
		FROM public.products pr,public.opportunities o WHERE l.tenant_id=$1 AND l.product2_id=$2
		AND pr.tenant_id=l.tenant_id AND pr.id=l.product2_id AND o.tenant_id=l.tenant_id AND o.id=l.opportunity_id`, p.Tenant, id)
	return dbError(err)
}

// productBeforeDelete takes the locks of the entries that the cascade removes.
func productBeforeDelete(ctx context.Context, db database, p Principal, id string) error {
	if err := lockProduct(ctx, db, p, id); err != nil {
		return err
	}
	return lockProductEntries(ctx, db, p, id)
}

func pricebookBeforeDelete(ctx context.Context, db database, p Principal, id string) error {
	var standard, used bool
	if err := db.QueryRow(ctx, "SELECT is_standard FROM public.pricebooks WHERE tenant_id=$1 AND id=$2 FOR UPDATE", p.Tenant, id).Scan(&standard); err != nil {
		return dbError(err)
	}
	if standard {
		return invalid("DELETE_FAILED", "The standard price book cannot be deleted")
	}
	// The foreign key check would wait for an opportunity that another write
	// holds while that write waits for this price book. A plain read does not.
	if err := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM public.opportunities WHERE tenant_id=$1 AND pricebook2_id=$2)", p.Tenant, id).Scan(&used); err != nil {
		return dbError(err)
	}
	if used {
		return invalid("DELETE_FAILED", "Record is referenced by another record")
	}
	_, err := db.Exec(ctx, "SELECT id FROM public.pricebook_entries WHERE tenant_id=$1 AND pricebook2_id=$2 ORDER BY id FOR UPDATE", p.Tenant, id)
	return dbError(err)
}
