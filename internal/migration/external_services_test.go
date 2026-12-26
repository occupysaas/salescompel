package migration

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// externalServiceTables are the Plan 105 tables, both for the records role.
var externalServiceTables = []string{"external_service_registrations", "external_service_operations"}

// TestExternalServicesUpgrade: a tenant from before the migration and one
// seeded after it both have the External Service tables, empty, under the
// same rules, and the interviews table has the screen busy columns (Plan 105).
func TestExternalServicesUpgrade(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	at := slices.IndexFunc(manifest(), func(c change) bool { return c.entry.Name == "external services" })
	if at < 0 {
		t.Fatal("no external services migration in the manifest")
	}
	if err := up(ctx, p, manifest()[:1]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('upgraded')")
	if err := up(ctx, p, manifest()[:at]); err != nil {
		t.Fatal(err)
	}
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	seedTenant(t, p, "fresh")
	for _, table := range externalServiceTables {
		var exists bool
		if e := p.QueryRow(ctx, "SELECT to_regclass('sc_setup.'||$1) IS NOT NULL", table).Scan(&exists); e != nil || !exists {
			t.Fatalf("sc_setup.%s missing: %v", table, e)
		}
		for _, tenant := range []string{"upgraded", "fresh"} {
			var n int
			if e := inTenant(p, tenant, func(tx pgx.Tx) error {
				return tx.QueryRow(ctx, "SELECT count(*) FROM sc_setup."+table+" WHERE tenant_id=$1", tenant).Scan(&n)
			}); e != nil || n != 0 {
				t.Errorf("%s in %s: %d rows, %v", table, tenant, n, e)
			}
		}
		var rls, force, selects, inserts, updates, deletes, identity bool
		var policies, isolation int
		var owner string
		if e := p.QueryRow(ctx, `SELECT c.relrowsecurity,c.relforcerowsecurity,
			(SELECT count(*) FROM pg_policy WHERE polrelid=c.oid),
			(SELECT count(*) FROM pg_policy WHERE polrelid=c.oid AND polname='tenant_isolation'),
			pg_get_userbyid(c.relowner),
			has_table_privilege('salescompel_records',c.oid,'SELECT'),
			has_table_privilege('salescompel_records',c.oid,'INSERT'),
			has_table_privilege('salescompel_records',c.oid,'UPDATE'),
			has_table_privilege('salescompel_records',c.oid,'DELETE'),
			has_table_privilege('salescompel_identity',c.oid,'SELECT')
			FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='sc_setup' AND c.relname=$1`, table).Scan(
			&rls, &force, &policies, &isolation, &owner, &selects, &inserts, &updates, &deletes, &identity); e != nil {
			t.Fatal(e)
		}
		if !rls || !force || policies != 1 || isolation != 1 || owner != "salescompel_owner" || !selects || !inserts || !updates || !deletes || identity {
			t.Errorf("sc_setup.%s rls=%v force=%v policies=%d isolation=%d owner=%s records=%v,%v,%v,%v identity=%v",
				table, rls, force, policies, isolation, owner, selects, inserts, updates, deletes, identity)
		}
	}
	// The screen busy mark: two plain nullable columns with no default.
	rows, e := p.Query(ctx, `SELECT column_name,data_type,is_nullable,column_default IS NULL FROM information_schema.columns
		WHERE table_schema='sc_flow' AND table_name='interviews' AND column_name IN ('busy_token','busy_until') ORDER BY column_name`)
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name, kind, nullable string
		var noDefault bool
		if e = rows.Scan(&name, &kind, &nullable, &noDefault); e != nil {
			t.Fatal(e)
		}
		if !noDefault {
			kind += " with a default"
		}
		got = append(got, name+" "+kind+" "+nullable)
	}
	if e = rows.Err(); e != nil {
		t.Fatal(e)
	}
	want := []string{"busy_token text YES", "busy_until timestamp with time zone YES"}
	if !slices.Equal(got, want) {
		t.Errorf("sc_flow.interviews busy columns = %q, want %q", got, want)
	}
}

// TestExternalServiceIsolation: on the records login no tenant reads or
// writes another's registrations or operations; a name is unique per tenant
// in any case; deleting a registration removes its operations (Plan 105).
func TestExternalServiceIsolation(t *testing.T) {
	admin := testPool(t)
	ctx := context.Background()
	if e := Up(ctx, admin); e != nil {
		t.Fatal(e)
	}
	seedTenant(t, admin, "t1")
	seedTenant(t, admin, "t2")
	records := recordsPool(t, admin)
	const registration = "0eS000000000001AAA"
	insertRegistration := `INSERT INTO sc_setup.external_service_registrations(id,tenant_id,name,label,status,source,source_version,source_format,document)
		VALUES($1,$2,$3,'Weather','Complete',convert_to('{}','UTF8'),'3.0.3','json','{}')`
	insertOperation := "INSERT INTO sc_setup.external_service_operations(tenant_id,registration_id,name,active) VALUES($1,$2,$3,true)"
	if e := execIn(records, "t1", insertRegistration, registration, "t1", "Weather"); e != nil {
		t.Fatal(e)
	}
	if e := execIn(records, "t1", insertOperation, "t1", registration, "getForecast"); e != nil {
		t.Fatal(e)
	}
	count := func(tenant, table, where string, args ...any) int {
		t.Helper()
		var n int
		if e := inTenant(records, tenant, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM sc_setup."+table+where, args...).Scan(&n)
		}); e != nil {
			t.Fatalf("%s in %s: %v", table, tenant, e)
		}
		return n
	}
	for _, table := range externalServiceTables {
		if n := count("t1", table, ""); n != 1 {
			t.Errorf("%s: t1 reads %d rows, want 1", table, n)
		}
		if n := count("t2", table, ""); n != 0 {
			t.Errorf("%s: t2 reads %d rows", table, n)
		}
		if n := count("t2", table, " WHERE tenant_id=$1", "t1"); n != 0 {
			t.Errorf("%s: t2 reads %d rows of t1", table, n)
		}
	}
	// The policy's WITH CHECK refuses a row for another tenant.
	if e := execIn(records, "t2", insertRegistration, "0eS000000000002AAA", "t1", "Other"); sqlState(e) != "42501" {
		t.Errorf("registration written for another tenant: %v", e)
	}
	if e := execIn(records, "t2", insertOperation, "t1", registration, "other"); sqlState(e) != "42501" {
		t.Errorf("operation written for another tenant: %v", e)
	}
	if e := execIn(records, "t1", insertRegistration, "0eS000000000003AAA", "t1", "WEATHER"); sqlState(e) != "23505" {
		t.Errorf("a registration name in other case: %v", e)
	}
	if e := execIn(records, "t1", insertOperation, "t1", registration, "GETFORECAST"); sqlState(e) != "23505" {
		t.Errorf("an operation name in other case: %v", e)
	}
	// The foreign key carries the tenant: an operation of t2 can't name t1's registration.
	if e := execIn(records, "t2", insertOperation, "t2", registration, "getForecast"); sqlState(e) != "23503" {
		t.Errorf("an operation naming another tenant's registration: %v", e)
	}
	externalServiceChecks(t, records)
	if e := execIn(records, "t1", "DELETE FROM sc_setup.external_service_registrations WHERE id=$1", registration); e != nil {
		t.Fatal(e)
	}
	for _, table := range externalServiceTables {
		if n := count("t1", table, ""); n != 0 {
			t.Errorf("%s after the delete: %d rows", table, n)
		}
	}
}

// externalServiceChecks: a registration valid in every checked column is
// stored, and each column given one value outside its CHECK, or a status left
// out, is refused (Plan 105, D105-02).
func externalServiceChecks(t *testing.T, records *pgxpool.Pool) {
	t.Helper()
	columns := []string{"id", "status", "provider_type", "system_version", "source_format", "properties", "notes", "stored"}
	valid := map[string]string{"id": "'0eS000000000009AAA'", "status": "'Incomplete'", "provider_type": "'SchemaInferred'", "system_version": "1",
		"source_format": "'yaml'", "properties": "0", "notes": "'[]'", "stored": "'{}'"}
	insert := func(column, value string) error {
		var names, values []string
		for _, c := range columns {
			v := valid[c]
			if c == column {
				v = value
			}
			if v != "" {
				names, values = append(names, c), append(values, v)
			}
		}
		return execIn(records, "t1", "INSERT INTO sc_setup.external_service_registrations(tenant_id,name,label,source,source_version,document,"+
			strings.Join(names, ",")+") VALUES('t1','Checked','Checked',convert_to('a: 1','UTF8'),'2.0','{}',"+strings.Join(values, ",")+")")
	}
	if e := insert("", ""); e != nil {
		t.Fatalf("a valid registration: %v", e)
	}
	if e := execIn(records, "t1", "DELETE FROM sc_setup.external_service_registrations WHERE name='Checked'"); e != nil {
		t.Fatal(e)
	}
	for _, c := range []struct{ column, value, state string }{
		{"id", "'0eS000000000009'", "23514"},
		{"status", "'complete'", "23514"},
		{"status", "", "23502"},
		{"provider_type", "'Other'", "23514"},
		{"system_version", "0", "23514"},
		{"system_version", "10", "23514"},
		{"source_format", "'xml'", "23514"},
		{"properties", "-1", "23514"},
		{"notes", "'{}'", "23514"},
		{"stored", "'[]'", "23514"},
	} {
		if e := insert(c.column, c.value); sqlState(e) != c.state {
			t.Errorf("%s = %q: %v, want %s", c.column, c.value, e, c.state)
		}
		// A row stored by a missing check would hide the next cases behind the name index.
		if e := execIn(records, "t1", "DELETE FROM sc_setup.external_service_registrations WHERE name='Checked'"); e != nil {
			t.Fatal(e)
		}
	}
}
