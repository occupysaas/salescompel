package soql

import (
	"math/big"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// Multi-currency SOQL (Plan 54, docs/compat D54-17 to D54-21, S11, S12).
//
// convertCurrency(field) converts a row's amount from the row's currency to
// the running user's through the corporate currency. A currency-prefixed
// literal (USD5000) and the aggregates SUM, AVG, MIN and MAX compare and
// total in the corporate currency. Rates are read from
// sc_setup.currency_types in the query's own transaction.

// userCurrency is the code convertCurrency converts to: the user's
// DefaultCurrencyIsoCode while it is active, else the corporate currency.
func (b *binder) userCurrency() string {
	if c, ok := b.snap.CurrencyByCode(b.p.Currency); ok && c.Active {
		return c.Code
	}
	c, _ := b.snap.Corporate()
	return c.Code
}

// corporateAggregate reports whether an aggregate over f totals in the
// corporate currency.
func (b *binder) corporateAggregate(fn string, f metadata.Field) bool {
	if !b.snap.MultiCurrency || f.Kind() != fieldtype.Currency {
		return false
	}
	switch fn {
	case "SUM", "AVG", "MIN", "MAX":
		return true
	}
	return false
}

// currencyParam converts a prefixed literal to the corporate currency. The
// code must be one of the org's active currencies (S11).
func (b *binder) currencyParam(left BoundValue, lit Literal) (Param, error) {
	if !b.snap.MultiCurrency {
		return Param{}, malformed("currency-prefixed values require multiple currencies")
	}
	if left.Agg != "" || left.Func != "" {
		return Param{}, malformed("currency-prefixed values can't be used with functions or aggregates")
	}
	if left.Field.Kind() != fieldtype.Currency {
		return Param{}, wrongType(left.Field)
	}
	c, ok := b.snap.CurrencyByCode(lit.Currency)
	if !ok || !c.Active {
		return Param{}, malformed("invalid or inactive currency code " + lit.Currency)
	}
	v, ok1 := new(big.Rat).SetString(lit.Text)
	r, ok2 := new(big.Rat).SetString(c.Rate)
	if !ok1 || !ok2 || r.Sign() == 0 {
		return Param{}, malformed("invalid numeric literal")
	}
	return Param{Value: v.Quo(v, r).FloatString(12), Cast: "numeric"}, nil
}

// rowRateSQL is the conversion rate of the currency of the row at owner; a
// row with no currency is in the corporate currency, rate 1.
func rowRateSQL(owner string) string {
	return "coalesce((SELECT sc_rr.conversion_rate FROM sc_setup.currency_types sc_rr WHERE sc_rr.tenant_id=" + owner + ".tenant_id AND sc_rr.iso_code=" +
		owner + "." + pgx.Identifier{"currency_iso_code"}.Sanitize() + "),1)"
}

// corporateSQL is a currency column expressed in the corporate currency.
func corporateSQL(owner string, f metadata.Field) string {
	return "(" + owner + "." + pgx.Identifier{f.Column}.Sanitize() + "/" + rowRateSQL(owner) + ")"
}

// convertSQL renders convertCurrency: the corporate amount times the target
// currency's rate, rounded to its decimal places.
func (c *compiler) convertSQL(owner string, v BoundValue) string {
	code := "$" + itoa(c.addArg(v.To))
	target := "(SELECT sc_rt.%s FROM sc_setup.currency_types sc_rt WHERE sc_rt.tenant_id=" + owner + ".tenant_id AND sc_rt.iso_code=" + code + ")"
	rate := sprintf(target, "conversion_rate")
	places := sprintf(target, "decimal_places")
	return "round(" + corporateSQL(owner, v.Field) + "*" + rate + "," + places + ")::text"
}

func sprintf(format, name string) string {
	out := []byte{}
	for i := 0; i < len(format); i++ {
		if format[i] == '%' && i+1 < len(format) && format[i+1] == 's' {
			out = append(out, name...)
			i++
			continue
		}
		out = append(out, format[i])
	}
	return string(out)
}
