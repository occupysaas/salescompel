package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// writeDefinition writes body to a new definition file and returns its path.
func writeDefinition(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "definition.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSchemaRollupDefinition(t *testing.T) {
	parse := func(body string) (schemaRequest, error) {
		return parseSchemaArgs("field", []string{"--tenant", "t", "--object", "Order__c", "--definition", writeDefinition(t, body)})
	}
	full := `{"name":"Total__c","label":"Total","type":"RollupSummary","summaryForeignKey":"Line__c.Order__c","summarizedField":"Line__c.Amount__c",
		"summaryOperation":"SUM","summaryFilterItems":[{"field":"Line__c.Stage__c","operation":"equals","value":"Won"},{"field":"Kind__c","operation":"notEqual","valueField":"Line__c.Other__c"}]}`
	req, err := parse(full)
	if err != nil {
		t.Fatal(err)
	}
	want := &metadata.Summary{Detail: "Line__c", ForeignKey: "Order__c", Operation: "SUM", Field: "Amount__c", Filters: []metadata.SummaryFilter{
		{Field: "Stage__c", Operation: "equals", Value: "Won"}, {Field: "Kind__c", Operation: "notEqual", ValueField: "Line__c.Other__c"}}}
	if !reflect.DeepEqual(req.Field.Summary, want) {
		t.Fatalf("summary %#v", req.Field.Summary)
	}
	if f := req.Field; f.Object != "Order__c" || f.Name != "Total__c" || f.Label != "Total" || f.Type != "RollupSummary" {
		t.Fatalf("field %#v", f)
	}
	if string(req.Stored) != full {
		t.Fatalf("raw definition not kept: %q", req.Stored)
	}
	count, err := parse(`{"name":"Lines__c","label":"Lines","type":"RollupSummary","summaryForeignKey":"Line__c.Order__c","summaryOperation":"count"}`)
	if err != nil || count.Field.Summary == nil || count.Field.Summary.Operation != "count" || count.Field.Summary.Field != "" {
		t.Fatalf("count %v %#v", err, count.Field.Summary)
	}
	stored, err := parse(`{"name":"Total__c","label":"Total","type":"RollupSummary"}`)
	if err != nil || stored.Stored == nil || stored.Field.Summary != nil {
		t.Fatalf("no summary members must keep the stored path: %v %#v", err, stored)
	}
	for _, c := range [][2]string{
		{"summarized field of another object", `{"name":"T__c","label":"T","type":"RollupSummary","summaryForeignKey":"Line__c.Order__c","summarizedField":"Other__c.Amount__c","summaryOperation":"sum"}`},
		{"filter field of another object", `{"name":"T__c","label":"T","type":"RollupSummary","summaryForeignKey":"Line__c.Order__c","summaryOperation":"count","summaryFilterItems":[{"field":"Other__c.Stage__c","operation":"equals","value":"Won"}]}`},
		{"bare foreign key", `{"name":"T__c","label":"T","type":"RollupSummary","summaryForeignKey":"Order__c","summarizedField":"Amount__c","summaryOperation":"sum"}`},
		{"foreign key with three parts", `{"name":"T__c","label":"T","type":"RollupSummary","summaryForeignKey":"A.Line__c.Order__c","summaryOperation":"count"}`},
		{"no foreign key", `{"name":"T__c","label":"T","type":"RollupSummary","summaryOperation":"count"}`},
		{"unknown top-level member", `{"name":"T__c","label":"T","type":"RollupSummary","summaryForeignKey":"Line__c.Order__c","summaryOperation":"count","colour":"red"}`},
		{"unknown filter item member", `{"name":"T__c","label":"T","type":"RollupSummary","summaryForeignKey":"Line__c.Order__c","summaryOperation":"count","summaryFilterItems":[{"field":"Stage__c","operation":"equals","value":"Won","colour":"red"}]}`},
		{"summary member on another type", `{"name":"T__c","label":"T","type":"Number","precision":18,"summaryOperation":"sum"}`},
	} {
		if _, err := parse(c[1]); err == nil {
			t.Errorf("%s accepted", c[0])
		}
	}
}

// rollupCLI is one tenant with a custom master Order__c and its detail
// Line__c (master-detail Order__c, Number(18,2) Amount__c and a stored
// formula artifact Score__c), with two orders and their lines loaded by SQL.
type rollupCLI struct {
	t            *testing.T
	ctx          context.Context
	pool         *pgxpool.Pool
	tenant, user string
	order, line  metadata.Object
	orders       []string
}

func newRollupCLI(t *testing.T) *rollupCLI {
	t.Helper()
	pool := adminFixture(t)
	ctx := context.Background()
	var out bytes.Buffer
	if err := dispatch([]string{"user", "create"}, &out); err != nil {
		t.Fatal(err)
	}
	f := &rollupCLI{t: t, ctx: ctx, pool: pool, tenant: os.Getenv("SALESCOMPEL_TENANT"), user: strings.TrimSpace(out.String())}
	var err error
	if f.order, err = metadata.CreateObject(ctx, pool, f.tenant, metadata.ObjectInput{Name: "Order__c", Label: "Order", PluralLabel: "Orders"}); err != nil {
		t.Fatal(err)
	}
	if f.line, err = metadata.CreateObject(ctx, pool, f.tenant, metadata.ObjectInput{Name: "Line__c", Label: "Line", PluralLabel: "Lines"}); err != nil {
		t.Fatal(err)
	}
	fk, err := metadata.CreateField(ctx, pool, f.tenant, metadata.FieldInput{Object: "Line__c", Name: "Order__c", Label: "Order", Type: "MasterDetail", ReferenceTo: "Order__c"})
	if err != nil {
		t.Fatal(err)
	}
	amount, err := metadata.CreateField(ctx, pool, f.tenant, metadata.FieldInput{Object: "Line__c", Name: "Amount__c", Label: "Amount", Type: "Number", Precision: 18, Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = metadata.CreateStoredField(ctx, pool, f.tenant, "Line__c", []byte(`{"name":"Score__c","label":"Score","type":"Formula","formula":"1+1"}`)); err != nil {
		t.Fatal(err)
	}
	lines := map[int][]string{0: {"10.50", "4.25"}, 1: {"7.00"}}
	f.scoped(func(tx pgx.Tx) error {
		for i := 0; i < 2; i++ {
			id := f.newID(f.order.Prefix)
			f.orders = append(f.orders, id)
			if _, err := tx.Exec(ctx, "INSERT INTO "+f.order.TableSQL()+"(tenant_id,id,name,owner_id) VALUES($1,$2,$3,$4)", f.tenant, id, "order", f.user); err != nil {
				return err
			}
			for _, a := range lines[i] {
				if _, err := tx.Exec(ctx, "INSERT INTO "+f.line.TableSQL()+"(tenant_id,id,name,"+pgx.Identifier{fk.Column}.Sanitize()+","+pgx.Identifier{amount.Column}.Sanitize()+
					") VALUES($1,$2,'line',$3,$4::numeric)", f.tenant, f.newID(f.line.Prefix), id, a); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return f
}

// newID returns a fresh record id of prefix.
func (f *rollupCLI) newID(prefix string) string {
	f.t.Helper()
	id, err := recordid.New(prefix)
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

// scoped runs fn in a transaction with the fixture's tenant set.
func (f *rollupCLI) scoped(fn func(pgx.Tx) error) {
	f.t.Helper()
	err := pgx.BeginFunc(f.ctx, f.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(f.ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", f.tenant); err != nil {
			return err
		}
		return fn(tx)
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

// schema runs `salescompel schema args...` and returns its output.
func (f *rollupCLI) schema(args ...string) (string, error) {
	var out bytes.Buffer
	err := dispatch(append([]string{"schema"}, args...), &out)
	return out.String(), err
}

// create runs `schema field create` on Order__c with the definition body.
func (f *rollupCLI) create(body string) (map[string]any, error) {
	out, err := f.schema("field", "create", "--tenant", f.tenant, "--object", "Order__c", "--definition", writeDefinition(f.t, body))
	if err != nil {
		return nil, err
	}
	var got map[string]any
	if err = json.Unmarshal([]byte(out), &got); err != nil {
		f.t.Fatalf("output %q: %v", out, err)
	}
	return got, nil
}

// field finds object.name in the catalog.
func (f *rollupCLI) field(object, name string) (metadata.Field, bool) {
	f.t.Helper()
	var out metadata.Field
	var found bool
	f.scoped(func(tx pgx.Tx) error {
		s, err := metadata.Load(f.ctx, tx, f.tenant)
		if err != nil {
			return err
		}
		o, err := s.Object(object)
		if err != nil {
			return err
		}
		for _, fl := range o.Fields {
			if strings.EqualFold(fl.Name, name) {
				out, found = fl, true
			}
		}
		return nil
	})
	return out, found
}

// count runs a count query in the tenant's scope.
func (f *rollupCLI) count(sql string, args ...any) int {
	f.t.Helper()
	var n int
	f.scoped(func(tx pgx.Tx) error { return tx.QueryRow(f.ctx, sql, args...).Scan(&n) })
	return n
}

// artifacts counts the stored artifacts named name.
func (f *rollupCLI) artifacts(name string) int {
	return f.count("SELECT count(*) FROM sc_catalog.artifacts WHERE tenant_id=$1 AND lower(api_name)=lower($2)", f.tenant, name)
}

// columns counts the columns of Order__c's live table.
func (f *rollupCLI) columns() int {
	return f.count("SELECT count(*) FROM information_schema.columns WHERE table_schema=$1 AND table_name=$2", f.order.Schema, f.order.Table)
}

// value reads field of order number i as text.
func (f *rollupCLI) value(field metadata.Field, i int) string {
	f.t.Helper()
	var v string
	f.scoped(func(tx pgx.Tx) error {
		return tx.QueryRow(f.ctx, "SELECT coalesce("+pgx.Identifier{field.Column}.Sanitize()+"::text,'') FROM "+f.order.TableSQL()+" WHERE tenant_id=$1 AND id=$2",
			f.tenant, f.orders[i]).Scan(&v)
	})
	return v
}

// checkTotals compares field of both orders with the sums of their lines.
func (f *rollupCLI) checkTotals(field metadata.Field) {
	f.t.Helper()
	for i, want := range []string{"14.75", "7.00"} {
		if got := f.value(field, i); got != want {
			f.t.Errorf("%s of order %d is %q, want %q", field.Name, i, got, want)
		}
	}
}

const totalDefinition = `{"name":"Total__c","label":"Total","type":"RollupSummary","summaryForeignKey":"Line__c.Order__c","summarizedField":"Amount__c","summaryOperation":"SUM"}`

// createTotal creates the live roll-up Total__c and returns it.
func (f *rollupCLI) createTotal() metadata.Field {
	f.t.Helper()
	got, err := f.create(totalDefinition)
	if err != nil {
		f.t.Fatal(err)
	}
	if got["name"] != "Total__c" || got["calculated"] != true {
		f.t.Fatalf("created field %v", got)
	}
	total, ok := f.field("Order__c", "Total__c")
	if !ok || total.Options.Summary == nil {
		f.t.Fatalf("Total__c is not a live roll-up: %#v", total)
	}
	return total
}

// The command returns only once every existing master is calculated.
func TestSchemaRollupCreate(t *testing.T) {
	f := newRollupCLI(t)
	total := f.createTotal()
	f.checkTotals(total)
	rows, err := f.pool.Query(f.ctx, "SELECT status FROM sc_setup.rollup_jobs WHERE tenant_id=$1 AND field_id=$2", f.tenant, total.ID)
	if err != nil {
		t.Fatal(err)
	}
	statuses, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(statuses) == 0 {
		t.Fatal("no job row for the new roll-up")
	}
	for _, s := range statuses {
		if s != "Done" {
			t.Errorf("job status %s, want Done", s)
		}
	}
}

// A roll-up over a formula is kept as a stored artifact with its reason.
func TestSchemaRollupUnsupported(t *testing.T) {
	f := newRollupCLI(t)
	before := f.columns()
	got, err := f.create(`{"name":"Scored__c","label":"Scored","type":"RollupSummary","summaryForeignKey":"Line__c.Order__c","summarizedField":"Line__c.Score__c","summaryOperation":"sum"}`)
	if err != nil {
		t.Fatal(err)
	}
	if got["status"] != "stored-not-enforced" || got["name"] != "Scored__c" || got["type"] != "RollupSummary" {
		t.Fatalf("output %v", got)
	}
	if reason, _ := got["reason"].(string); reason == "" {
		t.Fatalf("no reason in %v", got)
	}
	if n := f.artifacts("Scored__c"); n != 1 {
		t.Fatalf("%d artifacts, want 1", n)
	}
	if _, ok := f.field("Order__c", "Scored__c"); ok {
		t.Fatal("an unsupported roll-up became a live field")
	}
	if after := f.columns(); after != before {
		t.Fatalf("Order__c has %d columns, had %d", after, before)
	}
}

// A roll-up over a standard detail SalesCompel lacks is kept, as a deploy
// keeps it, not refused as invalid.
func TestSchemaRollupMissingStandardDetail(t *testing.T) {
	f := newRollupCLI(t)
	got, err := f.create(`{"name":"Contracts__c","label":"Contracts","type":"RollupSummary","summaryForeignKey":"Contract.Order__c","summaryOperation":"count"}`)
	if err != nil {
		t.Fatal(err)
	}
	if got["status"] != "stored-not-enforced" || got["reason"] != "the detail object is a standard object" {
		t.Fatalf("output %v", got)
	}
	if n := f.artifacts("Contracts__c"); n != 1 {
		t.Fatalf("%d artifacts, want 1", n)
	}
	if _, ok := f.field("Order__c", "Contracts__c"); ok {
		t.Fatal("a roll-up over a missing standard detail became a live field")
	}
}

// An invalid filter is refused and nothing is stored.
func TestSchemaRollupInvalid(t *testing.T) {
	f := newRollupCLI(t)
	before := f.columns()
	_, err := f.create(`{"name":"Filtered__c","label":"Filtered","type":"RollupSummary","summaryForeignKey":"Line__c.Order__c","summarizedField":"Amount__c",
		"summaryOperation":"sum","summaryFilterItems":[{"field":"Amount__c","operation":"within","value":"5"}]}`)
	if err == nil {
		t.Fatal("a filter with operation within was accepted")
	}
	if n := f.artifacts("Filtered__c"); n != 0 {
		t.Fatalf("%d artifacts stored", n)
	}
	if _, ok := f.field("Order__c", "Filtered__c"); ok {
		t.Fatal("an invalid roll-up was created")
	}
	if after := f.columns(); after != before {
		t.Fatalf("Order__c has %d columns, had %d", after, before)
	}
}

// recalculate repairs a value that drifted outside the write path.
func TestSchemaRollupRecalculate(t *testing.T) {
	f := newRollupCLI(t)
	total := f.createTotal()
	f.scoped(func(tx pgx.Tx) error {
		_, err := tx.Exec(f.ctx, "UPDATE "+f.order.TableSQL()+" SET "+pgx.Identifier{total.Column}.Sanitize()+"=999 WHERE tenant_id=$1 AND id=$2", f.tenant, f.orders[0])
		return err
	})
	if got := f.value(total, 0); got != "999.00" {
		t.Fatalf("drift not applied: %q", got)
	}
	out, err := f.schema("rollup", "recalculate", "--tenant", f.tenant, "--field", "Order__c.Total__c")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err = json.Unmarshal([]byte(out), &got); err != nil || got["status"] != "done" || got["object"] != "Order__c" || got["field"] != "Total__c" || got["tenant"] != f.tenant {
		t.Fatalf("output %q %v", out, err)
	}
	f.checkTotals(total)
	for _, bad := range []string{"Order__c", "Order__c.", ".Total__c", "Order__c.Total__c.X", ""} {
		if _, err := f.schema("rollup", "recalculate", "--tenant", f.tenant, "--field", bad); err == nil {
			t.Errorf("--field %q accepted", bad)
		}
	}
	if _, err := f.schema("rollup", "recalculate", "--tenant", f.tenant, "--field", "Order__c.Name"); err == nil {
		t.Error("a field that is no roll-up was recalculated")
	}
	if _, err := f.schema("rollup", "run", "--tenant", f.tenant, "--field", "Order__c.Total__c"); err == nil {
		t.Error("an unknown rollup subcommand was accepted")
	}
}

// inspect shows each roll-up's definition and its calculation state.
func TestSchemaRollupInspect(t *testing.T) {
	f := newRollupCLI(t)
	f.createTotal()
	out, err := f.schema("inspect", "--tenant", f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Objects []struct {
			Name   string           `json:"name"`
			Fields []map[string]any `json:"fields"`
		}
	}
	if err = json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	var total map[string]any
	for _, o := range got.Objects {
		for _, fl := range o.Fields {
			if o.Name == "Order__c" && fl["name"] == "Total__c" {
				total = fl
			}
			if o.Name == "Line__c" && fl["name"] == "Amount__c" && (fl["summary"] != nil || fl["rollupStatus"] != nil) {
				t.Errorf("a plain field carries roll-up members: %v", fl)
			}
		}
	}
	if total == nil {
		t.Fatalf("Total__c missing from inspect output")
	}
	summary, _ := total["summary"].(map[string]any)
	if summary["detail"] != "Line__c" || summary["operation"] != "sum" || summary["foreignKey"] != "Order__c" || summary["field"] != "Amount__c" {
		t.Fatalf("summary %v", total["summary"])
	}
	if total["rollupStatus"] != "ready" {
		t.Fatalf("rollupStatus %v", total["rollupStatus"])
	}
}
