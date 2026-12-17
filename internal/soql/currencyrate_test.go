package soql

import (
	"context"
	"fmt"
	"math/big"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/fieldtype"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/policy"
	"salescompel/internal/recordid"
)

// TestCurrencyRateMatchesSOQL checks that the formula CURRENCYRATE reads the
// rate convertCurrency applies. The formula package writes its own copy of
// the rate subquery because soql imports formula, so this test lives here.
func TestCurrencyRateMatchesSOQL(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = migration.Up(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	tenant := fmt.Sprintf("rate-%d", time.Now().UnixNano())
	exec("INSERT INTO tenants(id) VALUES($1)", tenant)
	exec("SELECT set_config('salescompel.tenant_id',$1,true)", tenant)
	if _, err = metadata.SeedTenant(ctx, tx, tenant); err != nil {
		t.Fatal(err)
	}
	if err = metadata.EnableMultiCurrencyTx(ctx, tx, tenant); err != nil {
		t.Fatal(err)
	}
	id, err := recordid.New("01L")
	if err != nil {
		t.Fatal(err)
	}
	// Six decimal places, so convertCurrency's rounding keeps the whole rate.
	exec(`INSERT INTO sc_setup.currency_types(id,tenant_id,iso_code,conversion_rate,decimal_places,is_active) VALUES($1,$2,'EUR',0.123456,6,true)`, id, tenant)
	snap, err := metadata.Load(ctx, tx, tenant)
	if err != nil || !snap.MultiCurrency {
		t.Fatal(snap.MultiCurrency, err)
	}
	corporate, ok := snap.Corporate()
	if !ok {
		t.Fatal("no corporate currency")
	}
	// One amount of 1 in the corporate currency converts to exactly the rate.
	exec("CREATE TEMP TABLE rate_items(tenant_id text, id text, amount numeric(18,2), currency_iso_code varchar(3)) ON COMMIT DROP")
	exec("INSERT INTO rate_items VALUES($1,'a16000000000001AAA',1,$2)", tenant, corporate.Code)
	idField := bField("Id", fieldtype.Id)
	idField.Column = "id"
	amount := bField("Amount__c", fieldtype.Currency)
	amount.Column = "amount"
	snap.Objects = append(snap.Objects, metadata.Object{Name: "Rate_Item__c", Label: "Rate Item", PluralLabel: "Rate Items", Prefix: "a16",
		Schema: "pg_temp", Table: "rate_items", Tenant: tenant, Fields: []metadata.Field{idField, amount}})

	q, err := Parse("SELECT convertCurrency(Amount__c) converted FROM Rate_Item__c")
	if err != nil {
		t.Fatal(err)
	}
	p := policy.Principal{Tenant: tenant, Role: "admin", Perms: adminPerms(), Currency: "EUR"}
	bound, err := Bind(q, snap, p, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := RunBound(ctx, tx, bound, Options{User: "005000000000001AAA"})
	if err != nil || len(res.Records) != 1 {
		t.Fatal(res, err)
	}
	soqlRate := fmt.Sprint(res.Records[0]["converted"])

	c, problems := formula.Compile(&snap, "Rate_Item__c", "CURRENCYRATE('EUR')", formula.Options{Type: formula.TNumber})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	r := formula.NewTableResolver(&snap, "r", time.Time{}, time.UTC, 1)
	sql, err := c.SQL(r)
	if err != nil {
		t.Fatal(err)
	}
	var formulaRate string
	if err = tx.QueryRow(ctx, "SELECT (x).v::text FROM (SELECT "+sql+" AS x) q", r.Args()...).Scan(&formulaRate); err != nil {
		t.Fatal(err)
	}
	a, okA := new(big.Rat).SetString(soqlRate)
	b, okB := new(big.Rat).SetString(formulaRate)
	want := big.NewRat(123456, 1000000)
	if !okA || !okB || a.Cmp(b) != 0 || b.Cmp(want) != 0 {
		t.Fatalf("convertCurrency applies %s, CURRENCYRATE reads %s, want 0.123456", soqlRate, formulaRate)
	}
}
