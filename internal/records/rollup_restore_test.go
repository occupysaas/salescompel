package records

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
)

// textIn reads object.field of id as text inside db, so a test sees its own
// transaction's writes; NULL reads as "NULL".
func (r *rollupDB) textIn(db database, object, field, id string) string {
	r.t.Helper()
	var v *string
	col := pgx.Identifier{r.field(object, field).Column}.Sanitize()
	if err := db.QueryRow(r.ctx, "SELECT "+col+"::text FROM "+r.object(object).TableSQL()+" WHERE tenant_id=$1 AND id=$2", r.p.Tenant, id).Scan(&v); err != nil {
		r.t.Fatal(object, field, id, err)
	}
	if v == nil {
		return "NULL"
	}
	return *v
}

// Restoring a detail row puts it back into its live master's values.
func TestRollupUndeleteDetail(t *testing.T) {
	r := rollupWriteFixture(t)
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	d := r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("10"), "Stage__c": "Won"})
	r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("5"), "Stage__c": "Open"})
	r.mustRemove("Rd__c", d)
	r.expectValues(m, map[string]string{"Count__c": "1", "Sum__c": "5", "CountWon__c": "0"})
	succeeded(r.binDB, r.undelete(d)[0], d)
	r.expectValues(m, map[string]string{"Count__c": "2", "Sum__c": "15", "CountWon__c": "1"})
}

// A master restored with its details is calculated, not left with its bin
// copy. The copy here holds drifted values, so only the restore's
// calculation puts them right.
func TestRollupUndeleteMaster(t *testing.T) {
	r := rollupWriteFixture(t)
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	d1 := r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("10"), "Stage__c": "Won"})
	d2 := r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("5"), "Stage__c": "Open"})
	r.setStored("Rm__c", m, map[string]string{"Count__c": "9", "Sum__c": "99", "CountWon__c": "9"})
	r.mustRemove("Rm__c", m)
	if r.live("Rd__c", d1) || r.live("Rd__c", d2) {
		t.Fatal("the master's delete left its details live")
	}
	succeeded(r.binDB, r.undelete(m)[0], m)
	if !r.live("Rd__c", d1) || !r.live("Rd__c", d2) {
		t.Fatal("the details did not come back with their master")
	}
	r.expectValues(m, map[string]string{"Count__c": "2", "Sum__c": "15", "CountWon__c": "1"})
}

// TestRollupUndeleteMasterStaleBinCopy (Review Focus 3): a roll-up created
// while its master is in the bin has no value in the bin copy. The restored
// master holds the count of its restored details, not that null.
func TestRollupUndeleteMasterStaleBinCopy(t *testing.T) {
	r := newRollupDB(t)
	r.masterDetail("Sm__c", "Sd__c")
	m := r.create("Sm__c", map[string]any{"Name": "m"})
	r.detailRow("Sd__c", m, nil)
	r.detailRow("Sd__c", m, nil)
	r.mustRemove("Sm__c", m)
	r.rollups(rollupInput("Sm__c", "Count__c", "Sd__c", "count", ""))
	succeeded(r.binDB, r.undelete(m)[0], m)
	if got := r.textOf("Sm__c", "Count__c", m); got != "2" {
		t.Fatalf("restored Count__c = %s, want 2", got)
	}
}

// Deleting junction master A cascades its junction rows under the surviving
// master B; restoring A brings them back, and B, a live master of restored
// rows, is locked and calculated.
func TestRollupUndeleteJunction(t *testing.T) {
	r := newRollupDB(t)
	r.junction("Je__c", "A__c", "Ja__c", "Jb__c")
	a := r.create("Ja__c", map[string]any{"Name": "a"})
	a2 := r.create("Ja__c", map[string]any{"Name": "a2"})
	b := r.create("Jb__c", map[string]any{"Name": "b"})
	r.create("Je__c", junctionData("A__c", a, b, "10"))
	r.create("Je__c", junctionData("A__c", a, b, "5"))
	r.create("Je__c", junctionData("A__c", a2, b, "1"))
	r.expectRollups("Jb__c", b, "3", "16")
	r.mustRemove("Ja__c", a)
	r.expectRollups("Jb__c", b, "1", "1")
	got := traceLocks(t)
	succeeded(r.binDB, r.undelete(a)[0], a)
	want := []lockStatement{{r.object("Jb__c").TableSQL(), "FOR NO KEY UPDATE", []string{b}}}
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("restore lock statements\n got %v\nwant %v", *got, want)
	}
	r.expectRollups("Jb__c", b, "3", "16")
}

// Load mode under a collector defers the roll-up step: detail inserts and a
// delete record the master in the touches and take no roll-up lock, and
// RecomputeDerived calculates it. A master that does not exist is skipped.
func TestRollupLoadDefers(t *testing.T) {
	r := rollupWriteFixture(t)
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	missing, err := recordid.New(r.object("Rm__c").Prefix)
	if err != nil {
		t.Fatal(err)
	}
	got := traceLocks(t)
	err = r.binTx(r.loader(), func(tx *Tx) error {
		for _, amount := range []string{"10", "5"} {
			if _, err := tx.Create(r.ctx, "Rd__c", map[string]any{"Name": "d", "Master__c": m, "Amount__c": json.Number(amount)}); err != nil {
				return err
			}
		}
		if len(*got) != 0 {
			t.Fatalf("load-mode inserts took roll-up locks: %v", *got)
		}
		if touches := tx.DeferredTouches(); !reflect.DeepEqual(touches, []DerivedTouch{{"Rm__c", m}}) {
			t.Fatalf("touches %v, want the master", touches)
		}
		if count := r.textIn(tx.db, "Rm__c", "Count__c", m); count != "0" {
			t.Fatalf("Count__c = %s before the derived phase, want 0", count)
		}
		return tx.RecomputeDerived(r.ctx, "Rm__c", []string{m, missing})
	})
	if err != nil {
		t.Fatal(err)
	}
	r.expectValues(m, map[string]string{"Count__c": "2", "Sum__c": "15", "CountWon__c": "0"})

	// A load-mode delete under a collector defers the master too.
	d := r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("7"), "Stage__c": "Won"})
	r.expectValues(m, map[string]string{"Count__c": "3", "Sum__c": "22", "CountWon__c": "1"})
	*got = nil
	set := &touchSet{}
	err = r.attempt(func(db database) error {
		ctx := context.WithValue(r.ctx, touchKey{}, set)
		if err := deleteRecord(ctx, db, r.loader(), "Rd__c", d); err != nil {
			return err
		}
		if len(*got) != 0 {
			t.Fatalf("a load-mode delete took roll-up locks: %v", *got)
		}
		if !reflect.DeepEqual(set.list, []DerivedTouch{{"Rm__c", m}}) {
			t.Fatalf("touches %v, want the master", set.list)
		}
		if count := r.textIn(db, "Rm__c", "Count__c", m); count != "3" {
			t.Fatalf("Count__c = %s before the derived phase, want 3", count)
		}
		tx := &Tx{db: db.(pgx.Tx), principal: r.loader(), catalog: *r.p.Catalog}
		return tx.RecomputeDerived(r.ctx, "Rm__c", []string{m})
	})
	if err != nil {
		t.Fatal(err)
	}
	r.expectValues(m, map[string]string{"Count__c": "2", "Sum__c": "15", "CountWon__c": "0"})
}

// A custom detail of Opportunity: RecomputeDerived calculates the roll-ups
// and still runs the opportunity's own arm (line totals onto Amount).
func TestRollupLoadOpportunityMaster(t *testing.T) {
	r := newRollupDB(t)
	r.customObjects([]string{"Od__c"}, detailInputs("Opportunity", "Od__c", false))
	r.rollups(rollupInput("Opportunity", "Count__c", "Od__c", "count", ""), rollupInput("Opportunity", "Sum__c", "Od__c", "sum", "Amount__c"))
	opp, entry := pricedOpportunity(r.binDB, "999")
	err := r.binTx(r.loader(), func(tx *Tx) error {
		if _, err := tx.Create(r.ctx, "OpportunityLineItem", with(numbers("Quantity", "2", "UnitPrice", "50"), "OpportunityId", opp, "PricebookEntryId", entry)); err != nil {
			return err
		}
		for _, amount := range []string{"10", "5"} {
			if _, err := tx.Create(r.ctx, "Od__c", map[string]any{"Name": "d", "Master__c": opp, "Amount__c": json.Number(amount)}); err != nil {
				return err
			}
		}
		if touches := tx.DeferredTouches(); !reflect.DeepEqual(touches, []DerivedTouch{{"Opportunity", opp}}) {
			t.Fatalf("touches %v, want the opportunity", touches)
		}
		return tx.RecomputeDerived(r.ctx, "Opportunity", []string{opp})
	})
	if err != nil {
		t.Fatal(err)
	}
	r.expectRollups("Opportunity", opp, "2", "15")
	if got := r.text("SELECT amount::text FROM public.opportunities WHERE tenant_id=$1 AND id=$2", opp); got != "100.00" {
		t.Fatalf("Amount = %s, want the line total 100.00", got)
	}
}

// An object with neither roll-ups nor derived values is still INVALID_TYPE:
// a standard object without an arm, a roll-up's detail (it carries none
// itself) and an unknown name.
func TestRollupLoadInvalidType(t *testing.T) {
	r := newRollupDB(t)
	r.masterDetail("Vm__c", "Vd__c")
	r.rollups(rollupInput("Vm__c", "Count__c", "Vd__c", "count", ""))
	account := r.create("Account", map[string]any{"Name": "a"})
	vm := r.create("Vm__c", map[string]any{"Name": "m"})
	vd := r.detailRow("Vd__c", vm, nil)
	for _, tc := range []struct{ object, id string }{{"Account", account}, {"Vd__c", vd}, {"Nope__c", account}} {
		err := r.binTx(r.loader(), func(tx *Tx) error {
			return tx.RecomputeDerived(r.ctx, tc.object, []string{tc.id})
		})
		wantCode(t, err, "INVALID_TYPE")
	}
}

// A Quote master: RecomputeDerived runs the quote's own arm before its
// roll-ups, so lockQuote takes the opportunity before the quote. While another
// transaction holds the opportunity, the derived phase waits there and has
// not locked the quote yet; then it ends with the roll-up right.
func TestRollupLoadQuoteLockOrder(t *testing.T) {
	r := newRollupDB(t)
	r.customObjects([]string{"Qd__c"}, detailInputs("Quote", "Qd__c", false))
	r.rollups(rollupInput("Quote", "Count__c", "Qd__c", "count", ""))
	opp, _ := pricedOpportunity(r.binDB, "0")
	quote := r.create("Quote", map[string]any{"Name": "q", "OpportunityId": opp, "Pricebook2Id": r.standardBook()})
	r.detailRow("Qd__c", quote, nil)
	r.setStored("Quote", quote, map[string]string{"Count__c": "9"})
	hold := r.holdRow("Opportunity", opp, false)
	pid, done := r.goTx(func(ctx context.Context, db database) error {
		tx := &Tx{db: db.(pgx.Tx), principal: r.loader(), catalog: *r.p.Catalog}
		return tx.RecomputeDerived(ctx, "Quote", []string{quote})
	})
	r.waitBlocked(pid, done)
	probe := r.openTx()
	_, err := probe.Exec(r.ctx, "SELECT id FROM public.quotes WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE NOWAIT", r.p.Tenant, quote)
	_ = probe.Rollback(r.ctx)
	if err != nil {
		_ = hold.Rollback(r.ctx)
		t.Fatalf("the derived phase locked the quote before its opportunity: %v", err)
	}
	if err = hold.Rollback(r.ctx); err != nil {
		t.Fatal(err)
	}
	if err = r.awaitDone(done); err != nil {
		t.Fatal(err)
	}
	if got := r.textOf("Quote", "Count__c", quote); got != "1" {
		t.Fatalf("Quote Count__c = %s, want 1", got)
	}
}
