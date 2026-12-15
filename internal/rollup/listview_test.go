package rollup_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
	"salescompel/internal/soql"
)

// lvTenant seeds a tenant with a master, a detail with one field of each
// filter kind and a count roll-up, all in one transaction that the test
// rolls back.
func lvTenant(t *testing.T) (context.Context, pgx.Tx, records.Principal) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = migration.Up(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tenant := fmt.Sprintf("rollup-lv-%d", time.Now().UnixNano())
	user, err := recordid.New("005")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	steps := []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO tenants(id) VALUES($1)", []any{tenant}},
		{"SELECT set_config('salescompel.tenant_id',$1,true)", []any{tenant}},
	}
	for _, s := range steps {
		if _, err = tx.Exec(ctx, s.sql, s.args...); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = metadata.SeedTenant(ctx, tx, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,$2,$3,$3,'','restricted')", user, tenant, tenant+"@example.invalid"); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key)
		SELECT $1,$2,$3,$3,'User','user',$3,id,'America/Los_Angeles','en_US','en_US','UTF-8' FROM sc_setup.profiles WHERE tenant_id=$2 AND name='System Administrator'`,
		user, tenant, tenant+"@example.invalid"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"LvMaster__c", "LvDetail__c"} {
		label := name[:len(name)-3]
		if _, err = metadata.CreateObjectTx(ctx, tx, tenant, metadata.ObjectInput{Name: name, Label: label, PluralLabel: label + "s"}); err != nil {
			t.Fatal(err)
		}
	}
	stages := []metadata.PicklistValue{{Value: "Open", Label: "Open", Active: true}, {Value: "Won", Label: "Won", Active: true}, {Value: "Lost", Label: "Lost", Active: true}}
	fields := []metadata.FieldInput{
		{Name: "Master__c", Type: "MasterDetail", ReferenceTo: "LvMaster__c"},
		{Name: "Note__c", Type: "Text", Length: 40},
		{Name: "Mail__c", Type: "Email"},
		{Name: "Stage__c", Type: "Picklist", Values: stages},
		{Name: "Amount__c", Type: "Number", Precision: 18, Scale: 2},
		{Name: "Price__c", Type: "Currency", Precision: 16, Scale: 2},
		{Name: "Flag__c", Type: "Checkbox"},
		{Name: "Day__c", Type: "Date"},
		{Name: "At__c", Type: "DateTime"},
		{Object: "LvMaster__c", Name: "Count__c", Type: "RollupSummary", Summary: &metadata.Summary{Detail: "LvDetail__c", ForeignKey: "Master__c", Operation: "count"}},
	}
	for _, f := range fields {
		if f.Object == "" {
			f.Object = "LvDetail__c"
		}
		f.Label = f.Name[:len(f.Name)-3]
		if _, err = metadata.CreateFieldTx(ctx, tx, tenant, f); err != nil {
			t.Fatal(f.Name, err)
		}
	}
	return ctx, tx, records.Principal{Tenant: tenant, User: user, Perms: policytest.Admin()}
}

// bindAs binds the transaction with catalog.
func bindAs(t *testing.T, tx pgx.Tx, p records.Principal, catalog metadata.Snapshot) *records.Tx {
	t.Helper()
	e, err := policy.ForAPI(p, "65.0")
	if err != nil {
		t.Fatal(err)
	}
	return records.Bind(tx, e, catalog)
}

// withCountFilter returns a copy of s whose LvMaster__c.Count__c carries
// filter, sharing nothing with s that the change touches.
func withCountFilter(t *testing.T, s metadata.Snapshot, filter metadata.SummaryFilter) metadata.Snapshot {
	t.Helper()
	s.Objects = slices.Clone(s.Objects)
	for i, o := range s.Objects {
		if o.Name != "LvMaster__c" {
			continue
		}
		o.Fields = slices.Clone(o.Fields)
		for j, f := range o.Fields {
			if f.Name == "Count__c" && f.Options.Summary != nil {
				summary := *f.Options.Summary
				summary.Filters = []metadata.SummaryFilter{filter}
				o.Fields[j].Options.Summary = &summary
				s.Objects[i] = o
				return s
			}
		}
	}
	t.Fatal("no LvMaster__c.Count__c roll-up in the catalog")
	return s
}

func TestRollupFilterMatchesListView(t *testing.T) {
	ctx, tx, p := lvTenant(t)
	catalog, err := metadata.Load(ctx, tx, p.Tenant)
	if err != nil {
		t.Fatal(err)
	}
	rt := bindAs(t, tx, p, catalog)
	create := func(object string, data map[string]any) string {
		t.Helper()
		id, err := rt.Create(ctx, object, data)
		if err != nil {
			t.Fatal(object, data, err)
		}
		return id
	}
	m1 := create("LvMaster__c", map[string]any{"Name": "m1"})
	m2 := create("LvMaster__c", map[string]any{"Name": "m2"})
	n := func(v string) json.Number { return json.Number(v) }
	rows := []map[string]any{
		{"Note__c": "Alpha", "Mail__c": "A@Example.com", "Stage__c": "Open", "Amount__c": n("10"), "Price__c": n("5.50"), "Flag__c": true, "Day__c": "2026-01-10", "At__c": "2026-01-10T10:00:00Z"},
		{"Note__c": "alpha", "Mail__c": "b@example.com", "Stage__c": "Won", "Amount__c": n("20"), "Price__c": n("10"), "Day__c": "2026-02-10", "At__c": "2026-02-10T10:00:00Z"},
		{"Note__c": "BETA", "Stage__c": "Won", "Amount__c": n("30"), "Flag__c": true},
		{"Price__c": n("1.25"), "Day__c": "2026-03-01", "At__c": "2026-03-01T00:00:00Z"},
		{"Note__c": "50%_off", "Mail__c": "c@example.com", "Stage__c": "Lost", "Amount__c": n("-5"), "Price__c": n("0"), "Day__c": "2026-01-10", "At__c": "2026-01-10T10:00:01Z"},
		{"Note__c": `a\b`, "Stage__c": "Open", "Amount__c": n("0.5")},
	}
	var first string
	for i, data := range rows {
		data["Name"], data["Master__c"] = fmt.Sprintf("r%d", i+1), m1
		id := create("LvDetail__c", data)
		if i == 0 {
			first = id
		}
	}
	// Rows of another master never count toward m1.
	create("LvDetail__c", map[string]any{"Name": "o1", "Master__c": m2, "Note__c": "Alpha", "Stage__c": "Won", "Amount__c": n("10")})
	create("LvDetail__c", map[string]any{"Name": "o2", "Master__c": m2})
	detail, err := catalog.Object("LvDetail__c")
	if err != nil {
		t.Fatal(err)
	}

	type fc struct{ field, op, value string }
	cases := []fc{
		{"Note__c", "equals", "alpha"}, {"Note__c", "equals", "ALPHA"}, {"Note__c", "notEqual", "alpha"},
		{"Note__c", "lessThan", "B"}, {"Note__c", "greaterThan", "B"}, {"Note__c", "lessOrEqual", "alpha"}, {"Note__c", "greaterOrEqual", "BETA"},
		{"Note__c", "contains", "lph"}, {"Note__c", "contains", "%_"}, {"Note__c", "contains", `\`}, {"Note__c", "notContain", "lph"},
		{"Note__c", "startsWith", "AL"}, {"Note__c", "startsWith", `a\`},
		{"Mail__c", "equals", "a@example.com"}, {"Mail__c", "notEqual", "a@example.com"}, {"Mail__c", "contains", "EXAMPLE"},
		{"Mail__c", "notContain", "b@"}, {"Mail__c", "startsWith", "c"}, {"Mail__c", "lessThan", "b"},
		{"Stage__c", "equals", "Won"}, {"Stage__c", "equals", "Won, Lost"}, {"Stage__c", "equals", "won"}, {"Stage__c", "notEqual", "Won"},
		{"Amount__c", "equals", "20"}, {"Amount__c", "notEqual", "20"}, {"Amount__c", "lessThan", "20"}, {"Amount__c", "greaterThan", "+10"},
		{"Amount__c", "lessOrEqual", "0.5"}, {"Amount__c", "greaterOrEqual", "-5"},
		// More decimals than the field's scale: rounded to it, as SOQL does.
		{"Amount__c", "lessOrEqual", "0.499"}, {"Amount__c", "equals", "0.495"}, {"Amount__c", "greaterThan", "0.495"}, {"Amount__c", "equals", "-4.995"},
		{"Price__c", "equals", "10"}, {"Price__c", "notEqual", "0"}, {"Price__c", "lessThan", "5.5"}, {"Price__c", "greaterThan", "1.25"},
		{"Price__c", "lessOrEqual", "5.5"}, {"Price__c", "greaterOrEqual", "0"},
		{"Flag__c", "equals", "true"}, {"Flag__c", "equals", "false"}, {"Flag__c", "notEqual", "true"},
		{"Day__c", "equals", "2026-01-10"}, {"Day__c", "notEqual", "2026-01-10"}, {"Day__c", "lessThan", "2026-02-10"},
		{"Day__c", "greaterThan", "2026-01-10"}, {"Day__c", "lessOrEqual", "2026-02-10"}, {"Day__c", "greaterOrEqual", "2026-02-10"},
		{"At__c", "equals", "2026-01-10T10:00:00Z"}, {"At__c", "notEqual", "2026-01-10T10:00:00Z"}, {"At__c", "lessThan", "2026-02-10T10:00:00Z"},
		// Fractional seconds: truncated to whole seconds, as SOQL does.
		{"At__c", "equals", "2026-01-10T10:00:00.4Z"}, {"At__c", "greaterOrEqual", "2026-01-10T10:00:00.4Z"},
		{"At__c", "greaterThan", "2026-01-10T10:00:00Z"}, {"At__c", "lessOrEqual", "2026-02-10T10:00:00Z"}, {"At__c", "greaterOrEqual", "2026-02-10T10:00:00Z"},
		{"Id", "equals", first}, {"Id", "notEqual", first},
	}
	for _, c := range cases {
		name := c.field + " " + c.op + " " + c.value
		f, ok := listviews.Field(detail, c.field)
		if !ok || !listviews.ValidFilter(f, c.op, c.value) {
			t.Errorf("%s: not a valid list view filter", name)
			continue
		}
		filter := metadata.SummaryFilter{Field: f.Name, Operation: c.op, Value: c.value}
		bt := bindAs(t, tx, p, withCountFilter(t, catalog, filter))
		if _, done, err := bt.RollupBatch(ctx, "LvMaster__c", "Count__c", "", 10); err != nil || !done {
			t.Fatalf("%s: RollupBatch done %v: %v", name, done, err)
		}
		res, err := rt.Query(ctx, "SELECT Count__c FROM LvMaster__c WHERE Id = '"+m1+"'", soql.Options{})
		if err != nil || len(res.Records) != 1 {
			t.Fatalf("%s: read the roll-up: %v %v", name, res.Records, err)
		}
		rollup, err := strconv.ParseFloat(fmt.Sprint(res.Records[0]["Count__c"]), 64)
		if err != nil {
			t.Fatalf("%s: roll-up value %v: %v", name, res.Records[0]["Count__c"], err)
		}
		view := listviews.View{Object: detail.Name, FilterScope: "Everything", Columns: []string{"Name", "Master__c"}, SortField: "Name", SortDirection: "ASC",
			Filters: []listviews.Filter{{Field: c.field, Operation: c.op, Value: c.value}}}
		q, err := listviews.Compile(detail, view, p.User, nil)
		if err != nil {
			t.Fatalf("%s: compile the list view: %v", name, err)
		}
		listed, err := rt.Query(ctx, q, soql.Options{})
		if err != nil {
			t.Fatalf("%s: run the list view %q: %v", name, q, err)
		}
		if !listed.Done {
			t.Fatalf("%s: the list view did not fit one page", name)
		}
		matched := 0
		for _, row := range listed.Records {
			if row["Master__c"] == m1 {
				matched++
			}
		}
		if rollup != float64(matched) {
			t.Errorf("%s: roll-up counts %v, list view lists %d rows of the master", name, rollup, matched)
		}
	}
}
