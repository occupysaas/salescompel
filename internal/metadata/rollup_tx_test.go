package metadata_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/fieldtype"
	. "salescompel/internal/metadata"
)

// rollupTxTotal is a request for the roll-up Master__c.Total__c over the
// Detail__c rows whose Status__c equals status.
func rollupTxTotal(label, op, field, status string) FieldInput {
	return FieldInput{Object: "Master__c", Name: "Total__c", Label: label, Type: "RollupSummary",
		Summary: &Summary{Detail: "Detail__c", ForeignKey: "Master__c", Operation: op, Field: field,
			Filters: []SummaryFilter{{Field: "Status__c", Operation: "equals", Value: status}}}}
}

// rollupTxSetup creates Master__c and Detail__c, the detail's master-detail
// Master__c, Amount__c (18,2), Small__c (10,2) and Status__c, and the
// roll-up Master__c.Total__c: the sum of Amount__c over the Open rows.
func rollupTxSetup(t *testing.T, tenant string) (*pgxpool.Pool, Object, Field) {
	t.Helper()
	p := catalogPool(t)
	ctx := t.Context()
	seed(t, p, tenant)
	var master Object
	var total Field
	err := OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		var e error
		if master, e = CreateObjectTx(ctx, tx, tenant, ObjectInput{Name: "Master__c", Label: "Master", PluralLabel: "Masters"}); e != nil {
			return e
		}
		if _, e = CreateObjectTx(ctx, tx, tenant, ObjectInput{Name: "Detail__c", Label: "Detail", PluralLabel: "Details"}); e != nil {
			return e
		}
		for _, in := range []FieldInput{
			{Object: "Detail__c", Name: "Master__c", Label: "Master", Type: "MasterDetail", ReferenceTo: "Master__c"},
			{Object: "Detail__c", Name: "Amount__c", Label: "Amount", Type: "Number", Precision: 18, Scale: 2},
			{Object: "Detail__c", Name: "Small__c", Label: "Small", Type: "Number", Precision: 10, Scale: 2},
			{Object: "Detail__c", Name: "Status__c", Label: "Status", Type: "Text", Length: 40},
		} {
			if _, e = CreateFieldTx(ctx, tx, tenant, in); e != nil {
				return fmt.Errorf("%s: %w", in.Name, e)
			}
		}
		total, e = CreateFieldTx(ctx, tx, tenant, rollupTxTotal("Total", "sum", "Amount__c", "Open"))
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	return p, master, total
}

// rollupTxJobs counts the tenant's roll-up jobs, or one field's.
func rollupTxJobs(t *testing.T, p *pgxpool.Pool, tenant, fieldID string) int {
	t.Helper()
	var n int
	if e := p.QueryRow(t.Context(), "SELECT count(*) FROM sc_setup.rollup_jobs WHERE tenant_id=$1 AND ($2::text='' OR field_id=$2::text)", tenant, fieldID).Scan(&n); e != nil {
		t.Fatal(e)
	}
	return n
}

// rollupTxField reads object.name from the committed catalog.
func rollupTxField(t *testing.T, p *pgxpool.Pool, tenant, object, name string) (Field, error) {
	t.Helper()
	ctx := t.Context()
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	s, e := Load(ctx, tx, tenant)
	if e != nil {
		t.Fatal(e)
	}
	return s.Field(object, name)
}

// rollupTxColumn is a column's type and its default, "" when it has none.
func rollupTxColumn(t *testing.T, p *pgxpool.Pool, table, column string) string {
	t.Helper()
	var v string
	e := p.QueryRow(t.Context(), `SELECT format_type(atttypid,atttypmod)||'|'||coalesce(pg_get_expr(adbin,adrelid),'') FROM pg_attribute LEFT JOIN pg_attrdef ON adrelid=attrelid AND adnum=attnum WHERE attrelid=$1::regclass AND attname=$2 AND NOT attisdropped`, table, column).Scan(&v)
	if e != nil {
		t.Fatalf("%s: %v", table, e)
	}
	return v
}

func TestRollupUpdateTx(t *testing.T) {
	const tenant = "rollupupdatetx"
	p, master, total := rollupTxSetup(t, tenant)
	ctx := t.Context()
	update := func(in FieldInput) (bool, error) {
		var changed bool
		err := OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
			var e error
			changed, e = UpdateRollupTx(ctx, tx, tenant, in)
			return e
		})
		return changed, err
	}
	step := func(name string, in FieldInput, want bool, newJobs int) Field {
		t.Helper()
		before := rollupTxJobs(t, p, tenant, total.ID)
		if changed, err := update(in); err != nil || changed != want {
			t.Fatalf("%s: changed %v, %v; want %v", name, changed, err, want)
		}
		if got := rollupTxJobs(t, p, tenant, total.ID) - before; got != newJobs {
			t.Fatalf("%s: %d new jobs, want %d", name, got, newJobs)
		}
		f, err := rollupTxField(t, p, tenant, "Master__c", "Total__c")
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	if f := step("label only", rollupTxTotal("Grand total", "sum", "Amount__c", "Open"), true, 0); f.Label != "Grand total" {
		t.Fatalf("label %q", f.Label)
	}
	step("same again", rollupTxTotal("Grand total", "sum", "Amount__c", "Open"), false, 0)
	if f := step("filter", rollupTxTotal("Grand total", "sum", "Amount__c", "Closed"), true, 1); f.Options.Summary.Filters[0].Value != "Closed" {
		t.Fatalf("filters %#v", f.Options.Summary.Filters)
	}
	f := step("sum to max", rollupTxTotal("Grand total", "max", "Amount__c", "Closed"), true, 1)
	if f.Options.Kind != fieldtype.Number || f.Precision != 18 || f.Scale != 2 || f.Options.Summary.Operation != "max" || f.ID != total.ID || f.Column != total.Column {
		t.Fatalf("after max %#v", f)
	}
	if got := rollupTxColumn(t, p, master.TableSQL(), total.Column); got != "numeric(18,2)|" {
		t.Fatalf("max column %q", got)
	}
	if got := rollupTxColumn(t, p, BinTableSQL(master), total.Column); got != "numeric(18,2)|" {
		t.Fatalf("bin column %q", got)
	}
	step("max to sum", rollupTxTotal("Grand total", "sum", "Amount__c", "Closed"), true, 1)
	if got := rollupTxColumn(t, p, master.TableSQL(), total.Column); got != "numeric(18,2)|0" {
		t.Fatalf("sum column %q", got)
	}
	// A sum keeps precision 18 and takes the field's scale: Small__c (10,2)
	// sums into (18,2), as Amount__c does, so only the field changes.
	if f := step("summarized field", rollupTxTotal("Grand total", "sum", "Small__c", "Closed"), true, 1); f.Options.Summary.Field != "Small__c" {
		t.Fatalf("summarized field %q", f.Options.Summary.Field)
	}
	step("summarized field back", rollupTxTotal("Grand total", "sum", "Amount__c", "Closed"), true, 1)

	// A second master-detail to Master__c, a second detail, a plain number.
	err := OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		if _, e := CreateObjectTx(ctx, tx, tenant, ObjectInput{Name: "Detail2__c", Label: "Detail2", PluralLabel: "Detail2s"}); e != nil {
			return e
		}
		for _, in := range []FieldInput{
			{Object: "Detail__c", Name: "Master2__c", Label: "Master 2", Type: "MasterDetail", ReferenceTo: "Master__c", ChildRelationshipName: "Seconds__r"},
			{Object: "Detail2__c", Name: "Master__c", Label: "Master", Type: "MasterDetail", ReferenceTo: "Master__c"},
			{Object: "Master__c", Name: "Plain__c", Label: "Plain", Type: "Number", Precision: 18},
		} {
			if _, e := CreateFieldTx(ctx, tx, tenant, in); e != nil {
				return fmt.Errorf("%s: %w", in.Name, e)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	refused := func(want string, in FieldInput) {
		t.Helper()
		before := rollupTxJobs(t, p, tenant, "")
		if changed, err := update(in); changed || err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%q: changed %v, %v", want, changed, err)
		}
		if after := rollupTxJobs(t, p, tenant, ""); after != before {
			t.Fatalf("%q: %d jobs, want %d", want, after, before)
		}
	}
	other := rollupTxTotal("Grand total", "sum", "Amount__c", "Closed")
	other.Summary.ForeignKey = "Master2__c"
	refused("cannot change the foreign key of roll-up summary field Total__c", other)
	refused("cannot change the detail object", FieldInput{Object: "Master__c", Name: "Total__c", Label: "Grand total", Type: "RollupSummary",
		Summary: &Summary{Detail: "Detail2__c", ForeignKey: "Master__c", Operation: "count"}})
	refused("cannot change the precision", rollupTxTotal("Grand total", "max", "Small__c", "Closed"))
	refused("cannot change the scale", rollupTxTotal("Grand total", "count", "", "Closed"))
	refused("field Plain__c is not a roll-up summary field", FieldInput{Object: "Master__c", Name: "Plain__c", Label: "Plain", Type: "RollupSummary",
		Summary: &Summary{Detail: "Detail__c", ForeignKey: "Master__c", Operation: "count"}})
	if f, _ := rollupTxField(t, p, tenant, "Master__c", "Total__c"); f.Options.Summary.Operation != "sum" || f.Options.Summary.ForeignKey != "Master__c" || f.Options.Summary.Detail != "Detail__c" {
		t.Fatalf("a refused change was kept: %#v", f.Options.Summary)
	}

	// 25 roll-ups on Master__c: a change of one leaves it out of the limit.
	count := func(name string) FieldInput {
		return FieldInput{Object: "Master__c", Name: name, Label: name, Type: "RollupSummary", Summary: &Summary{Detail: "Detail__c", ForeignKey: "Master__c", Operation: "count"}}
	}
	var first Field
	err = OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		for i := 1; i <= 24; i++ {
			f, e := CreateFieldTx(ctx, tx, tenant, count(fmt.Sprintf("C%02d__c", i)))
			if e != nil {
				return fmt.Errorf("C%02d__c: %w", i, e)
			}
			if i == 1 {
				first = f
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		_, e := CreateFieldTx(ctx, tx, tenant, count("C25__c"))
		return e
	})
	if err == nil || !strings.Contains(err.Error(), "at most 25") {
		t.Fatalf("a 26th roll-up: %v", err)
	}
	jobs := rollupTxJobs(t, p, tenant, first.ID)
	in := count("C01__c")
	in.Label = "Count one"
	if changed, err := update(in); !changed || err != nil {
		t.Fatalf("label of one of 25 roll-ups: %v, %v", changed, err)
	}
	if got := rollupTxJobs(t, p, tenant, first.ID); got != jobs {
		t.Fatalf("%d jobs for C01__c after a label change, want %d", got, jobs)
	}
}

func TestRollupChangeWords(t *testing.T) {
	base := func() Field {
		f := rollupNumber("Total__c", fieldtype.Number, 18, 2)
		f.Calculated = true
		f.Options.Summary = &Summary{Detail: "Detail__c", ForeignKey: "Master__c", Operation: "sum", Field: "Amount__c"}
		return f
	}
	cases := []struct {
		name, want string
		change     func(*Field)
	}{
		{"same", "", func(*Field) {}},
		{"label", "", func(f *Field) { f.Label = "Other" }},
		{"operation", "", func(f *Field) { f.Options.Summary.Operation = "max" }},
		{"summarized field", "", func(f *Field) { f.Options.Summary.Field = "Other__c" }},
		{"filters", "", func(f *Field) {
			f.Options.Summary.Filters = []SummaryFilter{{Field: "Status__c", Operation: "equals", Value: "Open"}}
		}},
		{"detail spelling", "", func(f *Field) { f.Options.Summary.Detail = "DETAIL__C" }},
		{"detail", "detail object", func(f *Field) { f.Options.Summary.Detail = "Other__c" }},
		{"foreign key", "foreign key", func(f *Field) { f.Options.Summary.ForeignKey = "Second__c" }},
		{"kind", "type", func(f *Field) { f.Options.Kind = fieldtype.Currency }},
		{"precision", "precision", func(f *Field) { f.Precision = 10 }},
		{"scale", "scale", func(f *Field) { f.Scale = 0 }},
		{"no summary", "type", func(f *Field) { f.Options.Summary = nil }},
	}
	for _, c := range cases {
		next := base()
		c.change(&next)
		if got := RollupChange(base(), next); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	plain := base()
	plain.Options.Summary = nil
	if got := RollupChange(plain, base()); got != "type" {
		t.Errorf("from a field without a summary: %q", got)
	}
}

func TestRollupConvertStored(t *testing.T) {
	const tenant = "rollupconvertstored"
	p, _, _ := rollupTxSetup(t, tenant)
	ctx := t.Context()
	err := OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		if _, e := CreateStoredFieldTx(ctx, tx, tenant, "Master__c", []byte(`{"name":"Count__c","label":"Count","type":"RollupSummary"}`)); e != nil {
			return e
		}
		_, e := CreateStoredFieldTx(ctx, tx, tenant, "Master__c", []byte(`{"name":"F__c","label":"F","type":"Formula"}`))
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	artifacts := func(name string) int {
		t.Helper()
		var n int
		if e := p.QueryRow(ctx, "SELECT count(*) FROM sc_catalog.artifacts WHERE tenant_id=$1 AND api_name=$2", tenant, name).Scan(&n); e != nil {
			t.Fatal(e)
		}
		return n
	}
	if artifacts("Count__c") != 1 || artifacts("F__c") != 1 {
		t.Fatal("stored definitions missing")
	}
	convert := func(name string) (Field, error) {
		var f Field
		err := OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
			var e error
			f, e = ConvertStoredRollupTx(ctx, tx, tenant, FieldInput{Object: "Master__c", Name: name, Label: "Count", Type: "RollupSummary",
				Summary: &Summary{Detail: "Detail__c", ForeignKey: "Master__c", Operation: "count"}})
			return e
		})
		return f, err
	}
	count, err := convert("Count__c")
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := rollupTxField(t, p, tenant, "Master__c", "Count__c")
	if err != nil || loaded.ID != count.ID || loaded.Options.Summary == nil {
		t.Fatalf("converted field %#v: %v", loaded, err)
	}
	if n := artifacts("Count__c"); n != 0 {
		t.Fatalf("%d stored definitions named Count__c after the conversion", n)
	}
	if n := rollupTxJobs(t, p, tenant, count.ID); n != 1 {
		t.Fatalf("%d jobs for the converted field, want 1", n)
	}
	if _, err = convert("F__c"); err == nil || !strings.Contains(err.Error(), "stored definition F__c is a Formula, not a roll-up summary") {
		t.Fatalf("a stored formula: %v", err)
	}
	if n := artifacts("F__c"); n != 1 {
		t.Fatalf("%d stored definitions named F__c after a refused conversion", n)
	}
	if _, err = rollupTxField(t, p, tenant, "Master__c", "F__c"); err == nil {
		t.Fatal("a refused conversion created F__c")
	}
	if _, err = convert("None__c"); err == nil || !strings.Contains(err.Error(), "no stored definition named None__c on Master__c") {
		t.Fatalf("no stored definition: %v", err)
	}
}
