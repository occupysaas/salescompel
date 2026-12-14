package reports

import (
	"math/big"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// convertTotals restates the currency measures of a multi-currency tenant's
// report in the running user's currency (docs/compat D54-22, S15). The
// aggregate query already returns them in the corporate currency (D54-20),
// and every measure is linear in the rate, so converting the finished
// totals equals converting each row. Detail rows keep each record's own
// currency.
func convertTotals(s metadata.Snapshot, d Definition, p policy.Principal, out *Result) {
	if !s.MultiCurrency {
		return
	}
	to, ok := s.CurrencyByCode(p.Currency)
	if !ok || !to.Active {
		to, _ = s.Corporate()
	}
	rate, ok := new(big.Rat).SetString(to.Rate)
	if !ok {
		return
	}
	var money []int
	for i, m := range d.Measures {
		if resolved(s, d, m.Path).Field.Kind() == fieldtype.Currency {
			money = append(money, i)
		}
	}
	if len(money) == 0 {
		return
	}
	out.CurrencyIsoCode = to.Code
	convert := func(t *Totals) {
		for _, i := range money {
			if i >= len(t.Measures) || t.Measures[i] == nil {
				continue
			}
			v, ok := new(big.Rat).SetString(*t.Measures[i])
			if !ok {
				continue
			}
			text := roundHalfAway(v.Mul(v, rate), to.Decimals)
			t.Measures[i] = &text
		}
	}
	convert(&out.Total)
	var walk func([]Group)
	walk = func(groups []Group) {
		for i := range groups {
			convert(&groups[i].Totals)
			walk(groups[i].Groups)
		}
	}
	walk(out.Groups)
}

// roundHalfAway formats r with places decimals, rounding half away from zero.
func roundHalfAway(r *big.Rat, places int) string {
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
	return decimalString(new(big.Rat).SetFrac(q, scale))
}
