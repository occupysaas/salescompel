package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/reports"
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

// codeOf is the API error code of e, or its text.
func codeOf(e error) string {
	if c, _ := apiCode(e); c != "" {
		return c
	}
	if e != nil {
		return e.Error()
	}
	return ""
}

func addCurrency(t *testing.T, s *Store, p Principal, code, rate string) string {
	t.Helper()
	id, e := s.Create(context.Background(), p, "CurrencyType", map[string]any{"IsoCode": code, "ConversionRate": json.Number(rate), "DecimalPlaces": json.Number("2"), "IsActive": true})
	if e != nil {
		t.Fatal(code, e)
	}
	return id
}

func TestCurrencyTypeWrites(t *testing.T) {
	s, a, _, _ := currencyTenant(t)
	ctx := context.Background()
	eur := addCurrency(t, s, a, "EUR", "0.5")
	for _, c := range []struct {
		data map[string]any
		want string
	}{
		{map[string]any{"IsoCode": "XYZ", "ConversionRate": json.Number("1"), "DecimalPlaces": json.Number("2")}, "INVALID_CURRENCY_ISO"},
		{map[string]any{"IsoCode": "GBP", "ConversionRate": json.Number("0"), "DecimalPlaces": json.Number("2")}, "INVALID_CURRENCY_CONV_RATE"},
		{map[string]any{"IsoCode": "EUR", "ConversionRate": json.Number("2"), "DecimalPlaces": json.Number("2")}, "DUPLICATE_VALUE"},
		{map[string]any{"IsoCode": "GBP", "ConversionRate": json.Number("2"), "DecimalPlaces": json.Number("2"), "IsCorporate": true}, "INVALID_OPERATION"},
	} {
		if _, e := s.Create(ctx, a, "CurrencyType", c.data); codeOf(e) != c.want {
			t.Fatalf("%v: got %v, want %s", c.data, e, c.want)
		}
	}
	res, e := s.Query(ctx, a, "SELECT Id FROM CurrencyType WHERE IsCorporate = true", 0)
	if e != nil || res.TotalSize != 1 {
		t.Fatal(res, e)
	}
	usd := res.Records[0]["Id"].(string)
	if e = s.Update(ctx, a, "CurrencyType", usd, map[string]any{"ConversionRate": json.Number("2"), "IsActive": true}); codeOf(e) != "INVALID_CURRENCY_CORP_RATE" {
		t.Fatal("corporate rate:", e)
	}
	if e = s.Delete(ctx, a, "CurrencyType", eur); e == nil {
		t.Fatal("deleted a currency")
	}
	// An update without IsActive deactivates the currency (S1).
	if e = s.Update(ctx, a, "CurrencyType", eur, map[string]any{"ConversionRate": json.Number("0.8")}); e != nil {
		t.Fatal(e)
	}
	row, e := s.Read(ctx, a, "CurrencyType", eur, "IsActive", "ConversionRate", "DecimalPlaces")
	if e != nil || row["IsActive"] != false {
		t.Fatal(row, e)
	}
	if _, e = s.Create(ctx, a, "Opportunity", map[string]any{"Name": "Inactive", "StageName": "Prospecting", "CloseDate": "2026-12-31", "CurrencyIsoCode": "EUR"}); codeOf(e) != "INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST" {
		t.Fatal("inactive currency accepted:", e)
	}
}

func TestRecordCurrencyRules(t *testing.T) {
	s, a, _, _ := currencyTenant(t)
	ctx := context.Background()
	addCurrency(t, s, a, "EUR", "0.5")
	opp, e := s.Create(ctx, a, "Opportunity", map[string]any{"Name": "Euro", "StageName": "Prospecting", "CloseDate": "2026-12-31", "Amount": json.Number("100"), "CurrencyIsoCode": "EUR"})
	if e != nil {
		t.Fatal(e)
	}
	plain, e := s.Create(ctx, a, "Account", map[string]any{"Name": "Default currency"})
	if e != nil {
		t.Fatal(e)
	}
	// Objects with a write hook take the default too.
	for object, data := range map[string]map[string]any{
		"Campaign":    {"Name": "Default currency"},
		"Opportunity": {"Name": "Default currency", "StageName": "Prospecting", "CloseDate": "2026-12-31"},
	} {
		id, e := s.Create(ctx, a, object, data)
		if e != nil {
			t.Fatal(object, e)
		}
		if row, _ := s.Read(ctx, a, object, id, "CurrencyIsoCode"); row["CurrencyIsoCode"] != "USD" {
			t.Fatal(object, "default currency:", row)
		}
	}
	if row, _ := s.Read(ctx, a, "Account", plain, "CurrencyIsoCode"); row["CurrencyIsoCode"] != "USD" {
		t.Fatal("default currency:", row)
	}
	// Changing the currency converts the amount: 100 EUR at 0.5 per USD.
	if e = s.Update(ctx, a, "Opportunity", opp, map[string]any{"CurrencyIsoCode": "USD"}); e != nil {
		t.Fatal(e)
	}
	if row, _ := s.Read(ctx, a, "Opportunity", opp, "Amount", "CurrencyIsoCode"); fmt.Sprint(row["Amount"]) != "200" || row["CurrencyIsoCode"] != "USD" {
		t.Fatal("conversion:", row)
	}
	// An amount sent with the new code is taken as given.
	if e = s.Update(ctx, a, "Opportunity", opp, map[string]any{"CurrencyIsoCode": "EUR", "Amount": json.Number("70")}); e != nil {
		t.Fatal(e)
	}
	if row, _ := s.Read(ctx, a, "Opportunity", opp, "Amount"); fmt.Sprint(row["Amount"]) != "70" {
		t.Fatal("given amount:", row)
	}
	product, e := s.Create(ctx, a, "Product2", map[string]any{"Name": "Widget", "IsActive": true})
	if e != nil {
		t.Fatal(e)
	}
	res, e := s.Query(ctx, a, "SELECT Id FROM Pricebook2 WHERE IsStandard = true", 0)
	if e != nil || res.TotalSize != 1 {
		t.Fatal(res, e)
	}
	book := res.Records[0]["Id"].(string)
	usdEntry, e := s.Create(ctx, a, "PricebookEntry", map[string]any{"Pricebook2Id": book, "Product2Id": product, "UnitPrice": json.Number("10"), "IsActive": true, "CurrencyIsoCode": "USD"})
	if e != nil {
		t.Fatal(e)
	}
	eurEntry, e := s.Create(ctx, a, "PricebookEntry", map[string]any{"Pricebook2Id": book, "Product2Id": product, "UnitPrice": json.Number("8"), "IsActive": true, "CurrencyIsoCode": "EUR"})
	if e != nil {
		t.Fatal("second currency entry:", e)
	}
	if e = s.Update(ctx, a, "PricebookEntry", eurEntry, map[string]any{"CurrencyIsoCode": "USD"}); codeOf(e) != "FIELD_INTEGRITY_EXCEPTION" {
		t.Fatal("entry currency changed:", e)
	}
	if _, e = s.Create(ctx, a, "OpportunityLineItem", map[string]any{"OpportunityId": opp, "PricebookEntryId": usdEntry, "Quantity": json.Number("1"), "UnitPrice": json.Number("10")}); codeOf(e) != "FIELD_INTEGRITY_EXCEPTION" {
		t.Fatal("USD entry on EUR opportunity:", e)
	}
	line, e := s.Create(ctx, a, "OpportunityLineItem", map[string]any{"OpportunityId": opp, "PricebookEntryId": eurEntry, "Quantity": json.Number("1"), "UnitPrice": json.Number("8")})
	if e != nil {
		t.Fatal(e)
	}
	if row, _ := s.Read(ctx, a, "OpportunityLineItem", line, "CurrencyIsoCode"); row["CurrencyIsoCode"] != "EUR" {
		t.Fatal("line currency:", row)
	}
	if e = s.Update(ctx, a, "Opportunity", opp, map[string]any{"CurrencyIsoCode": "USD"}); codeOf(e) != "FIELD_INTEGRITY_EXCEPTION" {
		t.Fatal("opportunity with products changed currency:", e)
	}
}

func TestConvertCurrencyQuery(t *testing.T) {
	s, a, _, _ := currencyTenant(t)
	ctx := context.Background()
	addCurrency(t, s, a, "EUR", "0.5")
	for _, c := range []struct{ name, code string }{{"Euro deal", "EUR"}, {"Dollar deal", "USD"}} {
		if _, e := s.Create(ctx, a, "Opportunity", map[string]any{"Name": c.name, "StageName": "Prospecting", "CloseDate": "2026-12-31", "Amount": json.Number("100"), "CurrencyIsoCode": c.code}); e != nil {
			t.Fatal(e)
		}
	}
	res, e := s.Query(ctx, a, "SELECT Name, Amount, convertCurrency(Amount) converted FROM Opportunity WHERE Name LIKE '% deal' ORDER BY Name", 0)
	if e != nil {
		t.Fatal(e)
	}
	got := fmt.Sprint(res.Records[0]["converted"], " ", res.Records[1]["converted"])
	if got != "100 200" {
		t.Fatalf("converted: %s %+v", got, res.Records)
	}
	res, e = s.Query(ctx, a, "SELECT Name FROM Opportunity WHERE Amount > USD150", 0)
	if e != nil || res.TotalSize != 1 || res.Records[0]["Name"] != "Euro deal" {
		t.Fatalf("prefixed literal: %+v %v", res.Records, e)
	}
	res, e = s.Query(ctx, a, "SELECT SUM(Amount) total FROM Opportunity WHERE Name LIKE '% deal'", 0)
	if e != nil || fmt.Sprint(res.Records[0]["total"]) != "300" {
		t.Fatalf("corporate sum: %+v %v", res.Records, e)
	}
}

func TestReportTotalsInUserCurrency(t *testing.T) {
	s, a, _, _ := currencyTenant(t)
	ctx := context.Background()
	addCurrency(t, s, a, "EUR", "0.5")
	for _, code := range []string{"EUR", "USD"} {
		if _, e := s.Create(ctx, a, "Opportunity", map[string]any{"Name": "Report " + code, "StageName": "Prospecting", "CloseDate": "2026-12-31", "Amount": json.Number("100"), "CurrencyIsoCode": code}); e != nil {
			t.Fatal(e)
		}
	}
	d := reports.Definition{Object: "Opportunity", Format: "Summary", Scope: "Everything", Columns: []string{"Name"},
		Groupings: []reports.Grouping{{Path: "StageName", Order: "ASC"}}, Measures: []reports.Measure{{Function: "SUM", Path: "Amount"}},
		Filters: []listviews.Filter{{Field: "Name", Operation: "startsWith", Value: "Report "}}}
	run := func(p Principal) reports.Result {
		var r reports.Result
		if e := s.within(ctx, p, func(st *Store, p Principal) error {
			snap, e := metadata.Load(ctx, st.tx, p.Tenant)
			if e != nil {
				return e
			}
			exec, e := policy.ForAPI(p, "65.0")
			if e != nil {
				return e
			}
			r, e = reports.Run(ctx, st.tx, exec, snap, d, reports.RunOptions{TotalsOnly: true})
			return e
		}); e != nil {
			t.Fatal(e)
		}
		return r
	}
	r := run(a)
	if r.CurrencyIsoCode != "USD" || *r.Total.Measures[0] != "300" || *r.Groups[0].Measures[0] != "300" {
		t.Fatalf("USD totals: %s %s %+v", r.CurrencyIsoCode, *r.Total.Measures[0], r.Groups)
	}
	euro := a
	euro.Currency = "EUR"
	if r = run(euro); r.CurrencyIsoCode != "EUR" || *r.Total.Measures[0] != "150" {
		t.Fatalf("EUR totals: %s %s", r.CurrencyIsoCode, *r.Total.Measures[0])
	}
}
