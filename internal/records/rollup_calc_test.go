package records

import (
	"encoding/json"
	"errors"
	"sort"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

var wonOnly = metadata.SummaryFilter{Field: "Stage__c", Operation: "equals", Value: "Won"}

// fourRollups is count, sum, min and max over Amount__c, named with suffix.
func fourRollups(suffix string, filters ...metadata.SummaryFilter) []metadata.FieldInput {
	return []metadata.FieldInput{
		rollupInput("Rm__c", "Count"+suffix+"__c", "Rd__c", "count", "", filters...),
		rollupInput("Rm__c", "Sum"+suffix+"__c", "Rd__c", "sum", "Amount__c", filters...),
		rollupInput("Rm__c", "Min"+suffix+"__c", "Rd__c", "min", "Amount__c", filters...),
		rollupInput("Rm__c", "Max"+suffix+"__c", "Rd__c", "max", "Amount__c", filters...),
	}
}

// expectValues asserts the text form of master fields of id.
func (r *rollupDB) expectValues(id string, want map[string]string) {
	r.t.Helper()
	names := make([]string, 0, len(want))
	for name := range want {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if got := r.textOf("Rm__c", name, id); got != want[name] {
			r.t.Errorf("%s = %s, want %s", name, got, want[name])
		}
	}
}

func TestRollupCalcOperations(t *testing.T) {
	r := newRollupDB(t)
	r.masterDetail("Rm__c", "Rd__c")
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	other := r.create("Rm__c", map[string]any{"Name": "other"})
	for _, d := range []struct{ amount, stage string }{{"10", "Open"}, {"20", "Won"}, {"30", "Won"}} {
		r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number(d.amount), "Stage__c": d.stage})
	}
	r.detailRow("Rd__c", other, map[string]any{"Amount__c": json.Number("1000"), "Stage__c": "Won"})
	// The roll-ups come after the rows, so a detail write calculates nothing
	// here and only the calculation below sets the values.
	r.rollups(append(fourRollups("Won", wonOnly), fourRollups("All")...)...)
	// calculateMasters finds every roll-up of the master itself.
	if err := r.attempt(func(db database) error {
		masters := map[string][]string{"Rm__c": {m, other}}
		if err := lockRollupMasters(r.ctx, db, r.p, masters, nil); err != nil {
			return err
		}
		return calculateMasters(r.ctx, db, r.p, masters, "")
	}); err != nil {
		t.Fatal(err)
	}
	r.expectValues(m, map[string]string{
		"CountWon__c": "2", "SumWon__c": "50", "MinWon__c": "20", "MaxWon__c": "30",
		"CountAll__c": "3", "SumAll__c": "60", "MinAll__c": "10", "MaxAll__c": "30",
	})
	r.expectValues(other, map[string]string{"CountWon__c": "1", "SumWon__c": "1000", "CountAll__c": "1", "MaxAll__c": "1000"})
	// A detail name that matches no roll-up calculates nothing. The new row
	// is calculated live, so the stored values are put back to the ones
	// above: only a calculation can move them again.
	r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("5"), "Stage__c": "Won"})
	r.setStored("Rm__c", m, map[string]string{
		"CountWon__c": "2", "SumWon__c": "50", "MinWon__c": "20", "MaxWon__c": "30",
		"CountAll__c": "3", "SumAll__c": "60", "MinAll__c": "10", "MaxAll__c": "30",
	})
	if err := r.attempt(func(db database) error {
		masters := map[string][]string{"Rm__c": {m}}
		if err := lockRollupMasters(r.ctx, db, r.p, masters, nil); err != nil {
			return err
		}
		return calculateMasters(r.ctx, db, r.p, masters, "Other__c")
	}); err != nil {
		t.Fatal(err)
	}
	r.expectValues(m, map[string]string{"CountAll__c": "3"})
	// Named by its detail, in any case, it does.
	if err := r.attempt(func(db database) error {
		masters := map[string][]string{"Rm__c": {m}}
		if err := lockRollupMasters(r.ctx, db, r.p, masters, nil); err != nil {
			return err
		}
		return calculateMasters(r.ctx, db, r.p, masters, "rd__c")
	}); err != nil {
		t.Fatal(err)
	}
	r.expectValues(m, map[string]string{"CountWon__c": "3", "SumWon__c": "55", "MinWon__c": "5", "CountAll__c": "4", "MinAll__c": "5"})
}

func TestRollupCalcEmptySet(t *testing.T) {
	r := newRollupDB(t)
	r.masterDetail("Rm__c", "Rd__c")
	r.rollups(fourRollups("")...)
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	// Drift the stored values, so only a calculation gives the empty result.
	r.do(func(db database) {
		set := ""
		for i, name := range []string{"Count__c", "Sum__c", "Min__c", "Max__c"} {
			if i > 0 {
				set += ","
			}
			set += pgx.Identifier{r.field("Rm__c", name).Column}.Sanitize() + "=7"
		}
		if _, err := db.Exec(r.ctx, "UPDATE "+r.object("Rm__c").TableSQL()+" SET "+set+" WHERE tenant_id=$1 AND id=$2", r.p.Tenant, m); err != nil {
			t.Fatal(err)
		}
	})
	r.mustCalculate(r.p, "Rm__c", []string{"Count__c", "Sum__c", "Min__c", "Max__c"}, m)
	r.expectValues(m, map[string]string{"Count__c": "0", "Sum__c": "0", "Min__c": "NULL", "Max__c": "NULL"})
}

func TestRollupCalcKeepsLastModified(t *testing.T) {
	r := newRollupDB(t)
	r.masterDetail("Rm__c", "Rd__c")
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	r.detailRow("Rd__c", m, nil)
	// The roll-up comes after the row, so only the calculation below sets it.
	r.rollups(rollupInput("Rm__c", "Count__c", "Rd__c", "count", ""))
	table := r.object("Rm__c").TableSQL()
	before := readAudit(t, r.ctx, r.pool, r.p, table, m)
	// Another user runs the calculation: it must not become LastModifiedById.
	other := r.p
	other.User = "005000000000009AAA"
	r.mustCalculate(other, "Rm__c", []string{"Count__c"}, m)
	after := readAudit(t, r.ctx, r.pool, r.p, table, m)
	if got := r.textOf("Rm__c", "Count__c", m); got != "1" {
		t.Fatalf("count %s, want 1", got)
	}
	if !after.stamp.After(before.stamp) {
		t.Errorf("SystemModstamp %v did not move past %v", after.stamp, before.stamp)
	}
	if !after.modified.Equal(before.modified) || after.modifiedBy != before.modifiedBy {
		t.Errorf("LastModified moved: %v %s, was %v %s", after.modified, after.modifiedBy, before.modified, before.modifiedBy)
	}
	r.mustCalculate(other, "Rm__c", []string{"Count__c"}, m)
	again := readAudit(t, r.ctx, r.pool, r.p, table, m)
	if !again.stamp.Equal(after.stamp) || !again.modified.Equal(before.modified) || again.modifiedBy != before.modifiedBy {
		t.Errorf("an unchanged calculation wrote the master: %+v, was %+v", again, after)
	}
}

// limitedPrincipal is a principal with only the given object and field grants.
func limitedPrincipal(p Principal, objects map[string]policy.ObjectAccess, fields map[string]policy.FieldAccess) Principal {
	p.Perms = policy.Union(policy.PermissionSet{System: policy.SystemPerms{APIEnabled: true}, Objects: objects, Fields: fields})
	return p
}

func TestRollupCalcHiddenFieldCounted(t *testing.T) {
	r := newRollupDB(t)
	r.masterDetail("Rm__c", "Rd__c")
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	for _, a := range []string{"4", "5"} {
		r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number(a)})
	}
	// The roll-up comes after the rows, so only the calculation below sets it.
	r.rollups(rollupInput("Rm__c", "Sum__c", "Rd__c", "sum", "Amount__c"))
	hidden := limitedPrincipal(r.p, map[string]policy.ObjectAccess{"Rm__c": {Read: true, Edit: true}, "Rd__c": {Read: true}},
		map[string]policy.FieldAccess{"Rm__c.Sum__c": {Read: true}})
	if policy.Allowed(hidden, "Rd__c", r.field("Rd__c", "Amount__c")) {
		t.Fatal("the principal can read the summarized field")
	}
	r.mustCalculate(hidden, "Rm__c", []string{"Sum__c"}, m)
	if got := r.textOf("Rm__c", "Sum__c", m); got != "9" {
		t.Fatalf("sum %s, want 9", got)
	}
}

// TestRollupCalcHiddenRowCounted hides the detail rows by object access: a
// principal without Read on the detail sees none of its rows through any
// share. The calculation reads no permission and no sharing table, so this
// covers rows hidden by sharing as well (G63-07).
func TestRollupCalcHiddenRowCounted(t *testing.T) {
	r := newRollupDB(t)
	r.masterDetail("Rm__c", "Rd__c")
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	for _, a := range []string{"4", "5", "6"} {
		r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number(a)})
	}
	// The roll-ups come after the rows, so only the calculation below sets them.
	r.rollups(rollupInput("Rm__c", "Count__c", "Rd__c", "count", ""), rollupInput("Rm__c", "Sum__c", "Rd__c", "sum", "Amount__c"))
	hidden := limitedPrincipal(r.p, map[string]policy.ObjectAccess{"Rm__c": {Read: true}}, nil)
	if hidden.Perms.Object("Rd__c").Read {
		t.Fatal("the principal can read the detail rows")
	}
	r.mustCalculate(hidden, "Rm__c", []string{"Count__c", "Sum__c"}, m)
	if count, sum := r.textOf("Rm__c", "Count__c", m), r.textOf("Rm__c", "Sum__c", m); count != "3" || sum != "15" {
		t.Fatalf("count %s and sum %s, want 3 and 15", count, sum)
	}
}

func TestRollupCalcMultiCurrency(t *testing.T) {
	r := newRollupDB(t)
	r.masterDetail("Rm__c", "Rd__c")
	if err := metadata.EnableMultiCurrency(r.ctx, r.pool, r.p.Tenant); err != nil {
		t.Fatal(err)
	}
	r.customObjects(nil, nil)
	if !r.p.Catalog.MultiCurrency {
		t.Fatal("multi-currency is off")
	}
	if usd, ok := r.p.Catalog.Corporate(); !ok || usd.Code != "USD" {
		t.Fatalf("corporate currency %+v", usd)
	}
	r.create("CurrencyType", map[string]any{"IsoCode": "EUR", "ConversionRate": json.Number("0.9"), "DecimalPlaces": json.Number("2"), "IsActive": true})
	r.customObjects(nil, nil)
	m := r.create("Rm__c", map[string]any{"Name": "m", "CurrencyIsoCode": "EUR"})
	r.detailRow("Rd__c", m, map[string]any{"Price__c": json.Number("10.01"), "CurrencyIsoCode": "USD"})
	r.detailRow("Rd__c", m, map[string]any{"Price__c": json.Number("5.00"), "CurrencyIsoCode": "EUR"})
	// The roll-ups come after the rows, so only the calculation below sets them.
	r.rollups(rollupInput("Rm__c", "Sum__c", "Rd__c", "sum", "Price__c"), rollupInput("Rm__c", "Count__c", "Rd__c", "count", ""))
	if sum := r.field("Rm__c", "Sum__c"); sum.Scale != 2 {
		t.Fatalf("roll-up scale %d, want 2", sum.Scale)
	}
	r.mustCalculate(r.p, "Rm__c", []string{"Sum__c", "Count__c"}, m)
	// 10.01 USD × 0.9 / 1 = 9.009 EUR; 5.00 EUR × 0.9 / 0.9 = 5.00 EUR;
	// 14.009 rounds to the roll-up's two places. A count is not converted.
	if sum, count := r.textOf("Rm__c", "Sum__c", m), r.textOf("Rm__c", "Count__c", m); sum != "14.01" || count != "2" {
		t.Fatalf("sum %s and count %s, want 14.01 and 2", sum, count)
	}
}

func TestRollupCalcOverflow(t *testing.T) {
	r := newRollupDB(t)
	r.masterDetail("Rm__c", "Rd__c")
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	for range 2 {
		r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("900000000000000000")})
	}
	// The roll-up comes after the rows, or their own writes would overflow
	// it. The new column starts at its default 0 (D63-03), which the earlier
	// calculation of the empty master gave.
	r.rollups(rollupInput("Rm__c", "Sum__c", "Rd__c", "sum", "Amount__c"))
	if got := r.textOf("Rm__c", "Sum__c", m); got != "0" {
		t.Fatalf("stored sum %s before the calculation, want 0", got)
	}
	err := r.calculate(r.p, "Rm__c", []string{"Sum__c"}, m)
	var api *APIError
	if !errors.As(err, &api) || api.Status != 400 || api.Code != "NUMBER_OUTSIDE_VALID_RANGE" {
		t.Fatalf("overflow error %#v (%v), want 400 NUMBER_OUTSIDE_VALID_RANGE", api, err)
	}
	if got := r.textOf("Rm__c", "Sum__c", m); got != "0" {
		t.Fatalf("stored sum %s after the failed calculation, want 0", got)
	}
}

func TestRollupCalcBatch(t *testing.T) {
	r := newRollupDB(t)
	r.masterDetail("Rm__c", "Rd__c")
	var ids []string
	r.do(func(db database) {
		for range 450 {
			id, err := create(r.ctx, db, r.p, "Rm__c", map[string]any{"Name": "m"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = create(r.ctx, db, r.p, "Rd__c", map[string]any{"Name": "d", "Master__c": id}); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
	})
	// The roll-up comes after the rows, so only the batches set it.
	r.rollups(rollupInput("Rm__c", "Count__c", "Rd__c", "count", ""))
	column := pgx.Identifier{r.field("Rm__c", "Count__c").Column}.Sanitize()
	table := r.object("Rm__c").TableSQL()
	// Batches page in the primary key's order, the table's ORDER BY id.
	created := len(ids)
	r.do(func(db database) {
		rows, err := db.Query(r.ctx, "SELECT id FROM "+table+" WHERE tenant_id=$1 ORDER BY id", r.p.Tenant)
		if err != nil {
			t.Fatal(err)
		}
		if ids, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			t.Fatal(err)
		}
	})
	if len(ids) != created {
		t.Fatalf("read %d masters, created %d", len(ids), created)
	}
	counted := func() int {
		return r.count("SELECT count(*) FROM " + table + " WHERE tenant_id=$1 AND " + column + "=1")
	}
	if n := counted(); n != 0 {
		t.Fatalf("%d masters counted before the first batch", n)
	}
	steps := []struct {
		done  bool
		last  string
		count int
	}{{false, ids[199], 200}, {false, ids[399], 400}, {true, ids[449], 450}}
	after := ""
	for i, s := range steps {
		last, done := r.batch("Rm__c", "Count__c", after, 200)
		if last != s.last || done != s.done {
			t.Fatalf("batch %d: last %s done %v, want %s %v", i+1, last, done, s.last, s.done)
		}
		if n := counted(); n != s.count {
			t.Fatalf("batch %d: %d masters counted, want %d", i+1, n, s.count)
		}
		after = last
	}
	if n := r.count("SELECT count(*) FROM " + table + " WHERE tenant_id=$1 AND " + column + " IS DISTINCT FROM 1"); n != 0 {
		t.Fatalf("%d masters without count 1", n)
	}
}
