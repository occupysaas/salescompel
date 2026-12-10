package soql

import (
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

func currencyFixture(multi bool) bindFixture {
	f := newBindFixture()
	if multi {
		f.snap.MultiCurrency = true
		f.snap.Currencies = []metadata.Currency{{Code: "USD", Rate: "1", Decimals: 2, Active: true, Corporate: true},
			{Code: "EUR", Rate: "0.5", Decimals: 2, Active: true}, {Code: "GBP", Rate: "0.8", Decimals: 2}}
	}
	return f
}

func compiled(t *testing.T, f bindFixture, text string) (*Bound, *Plan) {
	t.Helper()
	b, err := f.bind(text, f.admin)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	p, err := Compile(b)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return b, p
}

func TestCurrencyLiteralParse(t *testing.T) {
	q, e := Parse("SELECT Id FROM Account WHERE AnnualRevenue > USD5000.5")
	if e != nil {
		t.Fatal(e)
	}
	c := q.Where.(*Compare)
	if c.Right.Kind != LitCurrency || c.Right.Currency != "USD" || c.Right.Text != "5000.5" {
		t.Fatalf("%+v", c.Right)
	}
	if got := CanonicalQuery(q); !strings.Contains(got, "USD5000.5") {
		t.Fatal(got)
	}
}

func TestConvertCurrencyBinding(t *testing.T) {
	single := currencyFixture(false)
	wantCode(t, mustBind(t, single, "select convertCurrency(Amount__c) from Item__c", single.admin), "MALFORMED_QUERY")
	wantCode(t, mustBind(t, single, "select Id from Item__c where Amount__c > USD5", single.admin), "MALFORMED_QUERY")
	f := currencyFixture(true)
	b, p := compiled(t, f, "select convertCurrency(Amount__c) from Item__c")
	if b.Columns[0].Key != "Amount__c" || b.Columns[0].To != "USD" {
		t.Fatalf("%+v", b.Columns[0])
	}
	if !strings.Contains(p.Stmt.SQL, "round(") || !strings.Contains(p.Stmt.SQL, "sc_setup.currency_types") {
		t.Fatal(p.Stmt.SQL)
	}
	if _, err := f.bind("select Amount__c, convertCurrency(Amount__c) converted from Item__c", f.admin); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		"select Amount__c, convertCurrency(Amount__c) from Item__c",
		"select convertCurrency(Amount__c), Amount__c from Item__c",
		"select convertCurrency(Txt__c) from Item__c",
		"select Id from Item__c where convertCurrency(Amount__c) > 5",
		"select Id from Item__c order by convertCurrency(Amount__c)",
		"select convertCurrency(Amount__c) c from Item__c order by c",
		"select Id from Item__c where Amount__c > GBP5",
		"select Id from Item__c where Amount__c in (USD5, 6)",
		"select SUM(Amount__c) from Item__c having SUM(Amount__c) > USD5",
	} {
		wantCode(t, mustBind(t, f, text, f.admin), "MALFORMED_QUERY")
	}
	if mustBind(t, f, "select Id from Item__c where Txt__c = USD5", f.admin) == nil {
		t.Fatal("prefixed value on a text field")
	}
}

func TestCurrencyLiteralAndAggregates(t *testing.T) {
	f := currencyFixture(true)
	b, p := compiled(t, f, "select Id from Item__c where Amount__c > EUR100")
	cmp := b.Where.(*BoundCmp)
	if !cmp.Left.Corporate || cmp.Right.Value != "200.000000000000" {
		t.Fatalf("%+v", cmp)
	}
	if !strings.Contains(p.Stmt.SQL, "sc_setup.currency_types") {
		t.Fatal(p.Stmt.SQL)
	}
	if _, p = compiled(t, f, "select Id from Item__c where Amount__c > 5"); strings.Contains(p.Stmt.SQL, "currency_types") {
		t.Fatal("plain literal converted:", p.Stmt.SQL)
	}
	if _, p = compiled(t, f, "select Id from Item__c where Amount__c in (USD5, EUR6)"); !strings.Contains(p.Stmt.SQL, "currency_types") {
		t.Fatal(p.Stmt.SQL)
	}
	if _, p = compiled(t, f, "select SUM(Amount__c) from Item__c"); !strings.Contains(p.Stmt.SQL, "currency_types") {
		t.Fatal("aggregate not in corporate currency:", p.Stmt.SQL)
	}
	single := currencyFixture(false)
	if _, p = compiled(t, single, "select SUM(Amount__c) from Item__c"); strings.Contains(p.Stmt.SQL, "currency_types") {
		t.Fatal("single-currency aggregate converted:", p.Stmt.SQL)
	}
}
