package records

import (
	"context"
	"errors"
	"maps"
	"math/big"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// Record currency rules for multi-currency tenants (Plan 54, docs/compat
// D54-10 to D54-14). A single-currency tenant's catalog has no
// CurrencyIsoCode field, so every function here returns at once there.

// currencyParents names, for each object whose currency comes from a
// parent, the parent's reference field and table (D54-13).
var currencyParents = map[string]struct{ field, table string }{
	"OpportunityLineItem": {"OpportunityId", "public.opportunities"},
	"QuoteLineItem":       {"QuoteId", "public.quotes"},
	"Quote":               {"OpportunityId", "public.opportunities"},
	"OpportunityHistory":  {"OpportunityId", "public.opportunities"},
}

func multiCurrency(p Principal, o Object) bool {
	return p.Catalog != nil && p.Catalog.MultiCurrency && metadata.HasCurrency(o)
}

// UserCurrency is the running user's currency: their DefaultCurrencyIsoCode
// while it is active, else the corporate currency (D54-11, D54-16).
func UserCurrency(p Principal) metadata.Currency {
	if p.Catalog == nil {
		return metadata.Currency{}
	}
	if c, ok := p.Catalog.CurrencyByCode(p.Currency); ok && c.Active {
		return c
	}
	c, _ := p.Catalog.Corporate()
	return c
}

// defaultCurrency gives a new record the running user's currency when the
// caller sent none and the object doesn't take its parent's. Both create
// paths call it before validating, since the field is required.
func defaultCurrency(p Principal, o Object, data map[string]any) {
	if !multiCurrency(p, o) {
		return
	}
	if _, fromParent := currencyParents[o.Name]; fromParent {
		return
	}
	if _, sent := data[metadata.CurrencyField]; !sent {
		data[metadata.CurrencyField] = UserCurrency(p).Code
	}
}

// createCurrency sets a new record's currency: the parent's for line items,
// quotes and history (written to extra, by column), else the user's when
// the caller sent none. Validate then checks a sent code is active.
func createCurrency(ctx context.Context, db database, p Principal, o Object, data, extra map[string]any) (map[string]any, error) {
	if !multiCurrency(p, o) {
		return extra, nil
	}
	parent, ok := currencyParents[o.Name]
	if !ok {
		defaultCurrency(p, o, data)
		return extra, nil
	}
	id, _ := data[parent.field].(string)
	var code *string
	if err := db.QueryRow(ctx, "SELECT currency_iso_code FROM "+parent.table+" WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&code); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return extra, nil // the reference checks report the missing parent
		}
		return nil, dbError(err)
	}
	extra = maps.Clone(extra)
	if extra == nil {
		extra = map[string]any{}
	}
	if code != nil {
		extra["currency_iso_code"] = *code
	}
	return extra, nil
}

// sameCurrency refuses a price book entry whose currency differs from the
// opportunity's or quote's (S4).
func sameCurrency(ctx context.Context, db database, p Principal, parentTable, parent, entry, field string) error {
	if p.Catalog == nil || !p.Catalog.MultiCurrency {
		return nil
	}
	var same bool
	if err := db.QueryRow(ctx, `SELECT coalesce(o.currency_iso_code,'')=coalesce(e.currency_iso_code,'') FROM `+parentTable+` o, public.pricebook_entries e
		WHERE o.tenant_id=$1 AND o.id=$2 AND e.tenant_id=$1 AND e.id=$3`, p.Tenant, parent, entry).Scan(&same); err != nil {
		return dbError(err)
	}
	if !same {
		return lineProblem("The price book entry's currency doesn't match", field)
	}
	return nil
}

// updateCurrency applies a change of CurrencyIsoCode (D54-12 to D54-14):
// refused where the currency is fixed, otherwise the record's other
// writable currency fields are converted unless the same update sets them.
func updateCurrency(ctx context.Context, db database, p Principal, o Object, id string, data map[string]any) error {
	next, sent := data[metadata.CurrencyField].(string)
	if !sent || !multiCurrency(p, o) {
		return nil
	}
	var current *string
	if err := db.QueryRow(ctx, "SELECT currency_iso_code FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&current); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // the update reports the missing record
		}
		return dbError(err)
	}
	if current != nil && *current == next {
		return nil
	}
	switch o.Name {
	case "PricebookEntry":
		return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "A price book entry's currency can't be changed", metadata.CurrencyField)
	case "Opportunity":
		var busy bool
		if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM public.opportunity_line_items WHERE tenant_id=$1 AND opportunity_id=$2)
			OR EXISTS(SELECT FROM public.quotes WHERE tenant_id=$1 AND opportunity_id=$2)`, p.Tenant, id).Scan(&busy); err != nil {
			return dbError(err)
		}
		if busy {
			return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "The currency of an opportunity with products or quotes can't be changed", metadata.CurrencyField)
		}
	}
	from, okFrom := p.Catalog.Corporate()
	if current != nil {
		from, okFrom = p.Catalog.CurrencyByCode(*current)
	}
	to, okTo := p.Catalog.CurrencyByCode(next)
	if !okFrom || !okTo {
		return nil // Validate refuses an unknown code
	}
	for _, f := range o.Fields {
		if f.Kind() != fieldtype.Currency || !f.Updateable {
			continue
		}
		if _, given := data[f.Name]; given {
			continue
		}
		var amount *string
		if err := db.QueryRow(ctx, "SELECT "+pgx.Identifier{f.Column}.Sanitize()+"::text FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&amount); err != nil {
			return dbError(err)
		}
		if amount == nil {
			continue
		}
		converted, ok := Convert(*amount, from, to)
		if ok {
			data[f.Name] = converted
		}
	}
	return nil
}

// Convert changes amount from one currency to another through the corporate
// currency, rounded half away from zero to to's decimal places (S8).
func Convert(amount string, from, to metadata.Currency) (string, bool) {
	a, ok1 := new(big.Rat).SetString(amount)
	f, ok2 := new(big.Rat).SetString(from.Rate)
	t, ok3 := new(big.Rat).SetString(to.Rate)
	if !ok1 || !ok2 || !ok3 || f.Sign() == 0 {
		return "", false
	}
	a.Mul(a, t)
	a.Quo(a, f)
	return RoundRat(a, to.Decimals), true
}

// RoundRat formats r with places decimals, rounding half away from zero.
func RoundRat(r *big.Rat, places int) string {
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(places)), nil)
	n := new(big.Rat).Mul(r, new(big.Rat).SetInt(scale))
	q, m := new(big.Int).QuoRem(n.Num(), n.Denom(), new(big.Int))
	if new(big.Int).Mul(new(big.Int).Abs(m), big.NewInt(2)).Cmp(n.Denom()) >= 0 {
		if n.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		} else {
			q.Add(q, big.NewInt(1))
		}
	}
	return new(big.Rat).SetFrac(q, scale).FloatString(places)
}
