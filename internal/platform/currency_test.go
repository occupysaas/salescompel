package platform

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"salescompel/internal/metadata"
)

func fieldNames(o Object) []string {
	out := []string{}
	for _, f := range o.Fields {
		out = append(out, f.Name)
	}
	return out
}

// currencyTenant provisions a tenant, gives it an opportunity, and turns on
// multi-currency. The second tenant stays single-currency.
func currencyTenant(t *testing.T) (*Store, Principal, Principal, string) {
	t.Helper()
	s := testStore(t)
	a, b := principals(t, s)
	ctx := context.Background()
	id, e := s.Create(ctx, a, "Opportunity", map[string]any{"Name": "Before", "StageName": "Prospecting", "CloseDate": "2026-12-31", "Amount": json.Number("100")})
	if e != nil {
		t.Fatal(e)
	}
	if e = s.EnableMultiCurrency(ctx, a.Tenant); e != nil {
		t.Fatal(e)
	}
	return s, a, b, id
}

func TestMultiCurrencyEnable(t *testing.T) {
	s, a, b, id := currencyTenant(t)
	ctx := context.Background()
	if e := s.EnableMultiCurrency(ctx, a.Tenant); e != nil {
		t.Fatal("second enable:", e)
	}
	o, e := s.Describe(ctx, a, "Opportunity")
	if e != nil {
		t.Fatal(e)
	}
	if !slices.Contains(fieldNames(o), "CurrencyIsoCode") {
		t.Fatal("no CurrencyIsoCode after enabling", fieldNames(o))
	}
	single, e := s.Describe(ctx, b, "Opportunity")
	if e != nil {
		t.Fatal(e)
	}
	if slices.Contains(fieldNames(single), "CurrencyIsoCode") {
		t.Fatal("single-currency tenant shows CurrencyIsoCode")
	}
	if _, e = s.Describe(ctx, b, "CurrencyType"); e == nil {
		t.Fatal("single-currency tenant describes CurrencyType")
	}
	row, e := s.Read(ctx, a, "Opportunity", id, "CurrencyIsoCode", "Amount")
	if e != nil {
		t.Fatal(e)
	}
	if row["CurrencyIsoCode"] != "USD" {
		t.Fatalf("existing record not stamped: %v", row)
	}
	res, e := s.Query(ctx, a, "SELECT IsoCode, ConversionRate, DecimalPlaces, IsActive, IsCorporate FROM CurrencyType", 0)
	if e != nil {
		t.Fatal(e)
	}
	if res.TotalSize != 1 || res.Records[0]["IsoCode"] != "USD" || res.Records[0]["IsCorporate"] != true {
		t.Fatalf("corporate currency: %+v", res.Records)
	}
	if e = s.SetCurrency(ctx, a.Tenant, "EUR"); e == nil {
		t.Fatal("corporate currency changed after enabling")
	}
	user, e := s.Describe(ctx, a, "User")
	if e != nil {
		t.Fatal(e)
	}
	if !slices.Contains(fieldNames(user), "DefaultCurrencyIsoCode") {
		t.Fatal("no User.DefaultCurrencyIsoCode")
	}
	_ = metadata.CurrencyField
}
