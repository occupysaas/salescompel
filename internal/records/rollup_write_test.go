package records

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// rollupWriteFixture is Rm__c over Rd__c, whose Master__c is reparentable and
// whose Ext__c is an External ID, with Count__c, Sum__c of Amount__c and
// CountWon__c, a count of the details whose Stage__c is Won.
func rollupWriteFixture(t *testing.T) *rollupDB {
	t.Helper()
	r := newRollupDB(t)
	r.movable("Rm__c", "Rd__c", metadata.FieldInput{Object: "Rd__c", Name: "Ext__c", Label: "Ext", Type: "Text", Length: 40, ExternalID: true})
	r.rollups(rollupInput("Rm__c", "Count__c", "Rd__c", "count", ""), rollupInput("Rm__c", "Sum__c", "Rd__c", "sum", "Amount__c"),
		rollupInput("Rm__c", "CountWon__c", "Rd__c", "count", "", wonOnly))
	return r
}

// expectMasterMoved asserts the answer to a row moved to another master
// while the write waited for its masters.
func expectMasterMoved(t *testing.T, err error) {
	t.Helper()
	var api *APIError
	if !errors.As(err, &api) || api.Status != 409 || api.Code != "UNABLE_TO_LOCK_ROW" {
		t.Fatalf("error %v, want 409 UNABLE_TO_LOCK_ROW", err)
	}
}

// onceAfterRead sets the test seam to run fn the first time it is reached;
// fn's own writes reach the seam again and pass through.
func onceAfterRead(t *testing.T, fn func()) *bool {
	t.Helper()
	fired := false
	rollupAfterRead = func() {
		if fired {
			return
		}
		fired = true
		fn()
	}
	t.Cleanup(func() { rollupAfterRead = nil })
	return &fired
}

func TestRollupWriteCreate(t *testing.T) {
	r := rollupWriteFixture(t)
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	other := r.create("Rm__c", map[string]any{"Name": "other"})
	r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("10"), "Stage__c": "Won"})
	r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("5"), "Stage__c": "Open"})
	r.expectValues(m, map[string]string{"Count__c": "2", "Sum__c": "15", "CountWon__c": "1"})
	r.expectValues(other, map[string]string{"Count__c": "0", "Sum__c": "0", "CountWon__c": "0"})
}

func TestRollupWriteNewMasterZero(t *testing.T) {
	r := rollupWriteFixture(t)
	m := r.create("Rm__c", map[string]any{"Name": "new"})
	r.expectValues(m, map[string]string{"Count__c": "0", "Sum__c": "0", "CountWon__c": "0"})
}

func TestRollupWriteUpdate(t *testing.T) {
	r := rollupWriteFixture(t)
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	d := r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("10"), "Stage__c": "Open"})
	r.update("Rd__c", d, map[string]any{"Amount__c": json.Number("25")})
	r.expectValues(m, map[string]string{"Count__c": "1", "Sum__c": "25", "CountWon__c": "0"})
	r.update("Rd__c", d, map[string]any{"Stage__c": "Won"})
	r.expectValues(m, map[string]string{"Count__c": "1", "Sum__c": "25", "CountWon__c": "1"})

	// Another transaction holds the master. An unrelated field takes no
	// master lock, so its update completes beside it.
	holder := r.holdRow("Rm__c", m, false)
	_, done := r.goTx(func(ctx context.Context, db database) error {
		return update(ctx, db, r.p, "Rd__c", d, map[string]any{"Note__c": "unrelated"})
	})
	if err := r.awaitDone(done); err != nil {
		t.Fatal("unrelated update:", err)
	}
	// A summarized field waits for the master, then counts.
	pid, done := r.goTx(func(ctx context.Context, db database) error {
		return update(ctx, db, r.p, "Rd__c", d, map[string]any{"Amount__c": json.Number("30")})
	})
	r.waitBlocked(pid, done)
	if err := holder.Rollback(r.ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.awaitDone(done); err != nil {
		t.Fatal("summarized update:", err)
	}
	r.expectValues(m, map[string]string{"Count__c": "1", "Sum__c": "30", "CountWon__c": "1"})
	if got := r.textOf("Rd__c", "Note__c", d); got != "unrelated" {
		t.Fatalf("note %s", got)
	}
}

func TestRollupWriteReparent(t *testing.T) {
	r := rollupWriteFixture(t)
	m1 := r.create("Rm__c", map[string]any{"Name": "one"})
	m2 := r.create("Rm__c", map[string]any{"Name": "two"})
	d := r.detailRow("Rd__c", m1, map[string]any{"Amount__c": json.Number("10"), "Stage__c": "Won"})
	r.detailRow("Rd__c", m1, map[string]any{"Amount__c": json.Number("1"), "Stage__c": "Open"})
	r.update("Rd__c", d, map[string]any{"Master__c": m2})
	r.expectValues(m1, map[string]string{"Count__c": "1", "Sum__c": "1", "CountWon__c": "0"})
	r.expectValues(m2, map[string]string{"Count__c": "1", "Sum__c": "10", "CountWon__c": "1"})
}

// TestRollupWriteReparentRace moves the row to another master from another
// connection between the update's unlocked read of its masters and their
// locks. The new master was never locked, so the update must fail.
func TestRollupWriteReparentRace(t *testing.T) {
	r := rollupWriteFixture(t)
	m1 := r.create("Rm__c", map[string]any{"Name": "one"})
	m2 := r.create("Rm__c", map[string]any{"Name": "two"})
	m3 := r.create("Rm__c", map[string]any{"Name": "three"})
	d := r.detailRow("Rd__c", m1, map[string]any{"Amount__c": json.Number("10")})
	fired := onceAfterRead(t, func() { r.update("Rd__c", d, map[string]any{"Master__c": m2}) })
	err := r.attempt(func(db database) error {
		return update(r.ctx, db, r.p, "Rd__c", d, map[string]any{"Master__c": m3})
	})
	if !*fired {
		t.Fatal("the update never reached the seam")
	}
	expectMasterMoved(t, err)
	if got := r.textOf("Rd__c", "Master__c", d); got != m2 {
		t.Fatalf("master %s, want %s", got, m2)
	}
	r.expectValues(m1, map[string]string{"Count__c": "0", "Sum__c": "0"})
	r.expectValues(m2, map[string]string{"Count__c": "1", "Sum__c": "10"})
	r.expectValues(m3, map[string]string{"Count__c": "0", "Sum__c": "0"})
}

// TestRollupWriteHiddenMaster: a master the caller can't read answers as a
// missing one, and is never waited for: another transaction holds it for the
// whole test, and the create must still answer at once.
func TestRollupWriteHiddenMaster(t *testing.T) {
	r := rollupWriteFixture(t)
	user := r.standardUser(testUserID("005000000000RW1"), map[string]string{"Rm__c": metadata.AccessNone})
	hidden := r.create("Rm__c", map[string]any{"Name": "hidden"})
	missing, err := recordid.New(hidden[:3])
	if err != nil {
		t.Fatal(err)
	}
	r.holdRow("Rm__c", hidden, true)
	ctx, cancel := context.WithTimeout(r.ctx, rollupRaceDeadline)
	defer cancel()
	try := func(master string) error {
		return r.attempt(func(db database) error {
			_, err := create(ctx, db, user, "Rd__c", map[string]any{"Name": "d", "Master__c": master})
			return err
		})
	}
	atHidden, atMissing := try(hidden), try(missing)
	var api *APIError
	if !errors.As(atHidden, &api) || api.Status != 400 || api.Code != "INVALID_CROSS_REFERENCE_KEY" || !reflect.DeepEqual(atHidden, atMissing) {
		t.Fatalf("hidden master: %v, missing master: %v", atHidden, atMissing)
	}
	r.expectValues(hidden, map[string]string{"Count__c": "0"})
}

// TestRollupWriteSkipsMasterRule: the roll-up value is a direct write, so a
// detail write runs no rule of the master (G63-08). The master's next edit
// is checked against the new value.
func TestRollupWriteSkipsMasterRule(t *testing.T) {
	r := rollupWriteFixture(t)
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	r.installRule("Rm__c", "FewDetails", "Count__c > 1", true, false)
	r.detailRow("Rd__c", m, nil)
	r.detailRow("Rd__c", m, nil)
	r.expectValues(m, map[string]string{"Count__c": "2"})
	ruleFailure(t, r.attempt(func(db database) error {
		return update(r.ctx, db, r.p, "Rm__c", m, map[string]any{"Name": "renamed"})
	}))
}

func TestRollupWriteCurrency(t *testing.T) {
	r := newRollupDB(t)
	r.movable("Rm__c", "Rd__c")
	r.rollups(rollupInput("Rm__c", "PriceSum__c", "Rd__c", "sum", "Price__c"))
	if err := metadata.EnableMultiCurrency(r.ctx, r.pool, r.p.Tenant); err != nil {
		t.Fatal(err)
	}
	r.customObjects(nil, nil)
	eur := r.create("CurrencyType", map[string]any{"IsoCode": "EUR", "ConversionRate": json.Number("0.9"), "DecimalPlaces": json.Number("2"), "IsActive": true})
	r.customObjects(nil, nil)
	m := r.create("Rm__c", map[string]any{"Name": "m", "CurrencyIsoCode": "EUR"})
	d := r.detailRow("Rd__c", m, map[string]any{"Price__c": json.Number("10.00"), "CurrencyIsoCode": "USD"})
	sum := func() string { return r.textOf("Rm__c", "PriceSum__c", m) }
	if got := sum(); got != "9.00" { // 10.00 USD × 0.9
		t.Fatalf("sum %s after create, want 9.00", got)
	}
	// Drift the stored value, so only a calculation puts it back.
	r.do(func(db database) {
		column := pgx.Identifier{r.field("Rm__c", "PriceSum__c").Column}.Sanitize()
		if _, err := db.Exec(r.ctx, "UPDATE "+r.object("Rm__c").TableSQL()+" SET "+column+"=0 WHERE tenant_id=$1 AND id=$2", r.p.Tenant, m); err != nil {
			t.Fatal(err)
		}
	})
	// The detail's currency change converts its price to 9.00 EUR.
	r.update("Rd__c", d, map[string]any{"CurrencyIsoCode": "EUR"})
	if got := sum(); got != "9.00" {
		t.Fatalf("sum %s after the detail's currency change, want 9.00", got)
	}
	// The master's own currency change: 9.00 EUR is 10.00 USD.
	r.update("Rm__c", m, map[string]any{"CurrencyIsoCode": "USD"})
	if got := sum(); got != "10.00" {
		t.Fatalf("sum %s after the master's currency change, want 10.00", got)
	}
	// A changed conversion rate recalculates nothing (D63-11, G63-12).
	r.update("CurrencyType", eur, map[string]any{"ConversionRate": json.Number("0.8"), "IsActive": true})
	r.customObjects(nil, nil)
	if got := sum(); got != "10.00" {
		t.Fatalf("sum %s after a rate change, want 10.00", got)
	}
}

func TestRollupWriteTenantIsolation(t *testing.T) {
	a := newRollupDB(t)
	b := a.otherTenant()
	bAccount := b.create("Account", map[string]any{"Name": "B"})
	accounts := b.object("Account").TableSQL()
	stamp := func() string {
		return b.text("SELECT system_modstamp::text FROM "+accounts+" WHERE tenant_id=$1 AND id=$2", bAccount)
	}
	before := stamp()
	a.customObjects([]string{"Rd__c"}, detailInputs("Account", "Rd__c", false))
	a.rollups(rollupInput("Account", "DetailCount__c", "Rd__c", "count", ""))
	aAccount := a.create("Account", map[string]any{"Name": "A"})
	a.detailRow("Rd__c", aAccount, nil)
	a.detailRow("Rd__c", aAccount, nil)
	if got := a.textOf("Account", "DetailCount__c", aAccount); got != "2" {
		t.Fatalf("tenant A's count %s, want 2", got)
	}
	if after := stamp(); after != before {
		t.Fatalf("tenant B's account was written: SystemModstamp %s, was %s", after, before)
	}
	column := pgx.Identifier{a.field("Account", "DetailCount__c").Column}.Sanitize()
	if got := b.text("SELECT coalesce("+column+"::text,'NULL') FROM "+accounts+" WHERE tenant_id=$1 AND id=$2", bAccount); got != "0" {
		t.Fatalf("tenant B's account holds %s in tenant A's roll-up column, want the default 0", got)
	}
	b.customObjects(nil, nil)
	if _, err := b.p.Catalog.Field("Account", "DetailCount__c"); err == nil {
		t.Fatal("tenant B's catalog has tenant A's roll-up")
	}
	if _, err := b.p.Catalog.Object("Rd__c"); err == nil {
		t.Fatal("tenant B's catalog has tenant A's detail")
	}
	if n := len(b.p.Catalog.RollupsOver("Rd__c")); n != 0 {
		t.Fatalf("tenant B has %d roll-ups over Rd__c", n)
	}
}

// TestRollupWriteConcurrentSameMaster (Review Focus 1): the second writer
// waits for the first one's master lock, and both counts land.
func TestRollupWriteConcurrentSameMaster(t *testing.T) {
	r := rollupWriteFixture(t)
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	first := r.openTx()
	if _, err := create(r.ctx, first, r.p, "Rd__c", map[string]any{"Name": "one", "Master__c": m, "Amount__c": json.Number("10")}); err != nil {
		t.Fatal(err)
	}
	pid, done := r.goTx(func(ctx context.Context, db database) error {
		_, err := create(ctx, db, r.p, "Rd__c", map[string]any{"Name": "two", "Master__c": m, "Amount__c": json.Number("5")})
		return err
	})
	r.waitBlocked(pid, done)
	if err := first.Commit(r.ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.awaitDone(done); err != nil {
		t.Fatal("second writer:", err)
	}
	r.expectValues(m, map[string]string{"Count__c": "2", "Sum__c": "15"})

	many := r.create("Rm__c", map[string]any{"Name": "many"})
	var writers []<-chan error
	for range 20 {
		_, done := r.goTx(func(ctx context.Context, db database) error {
			_, err := create(ctx, db, r.p, "Rd__c", map[string]any{"Name": "d", "Master__c": many, "Amount__c": json.Number("2")})
			return err
		})
		writers = append(writers, done)
	}
	for i, done := range writers {
		if err := r.awaitDone(done); err != nil {
			t.Errorf("writer %d: %v", i, err)
		}
	}
	r.expectValues(many, map[string]string{"Count__c": "20", "Sum__c": "40"})
}
