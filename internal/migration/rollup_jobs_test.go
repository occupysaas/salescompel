package migration

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// rollupJobInsert adds one job row: tenant, id, field id, status.
const rollupJobInsert = `INSERT INTO sc_setup.rollup_jobs(tenant_id,id,field_id,definition,status) VALUES($1,$2,$3,'{"operation":"count"}',$4)`

// rollupJobsPolicy is the policy expression as PostgreSQL prints it.
const rollupJobsPolicy = "(tenant_id = NULLIF(current_setting('salescompel.tenant_id'::text, true), ''::text))"

// rollupJobsSeed adds a custom object and one field on it for tenant.
func rollupJobsSeed(t *testing.T, p *pgxpool.Pool, tenant, object, prefix, field string) {
	t.Helper()
	ctx := t.Context()
	if _, e := p.Exec(ctx, `INSERT INTO sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix) VALUES($1,$2,'Widget__c','Widget','Widgets',false,'sc_records','widgets',$3)`, object, tenant, prefix); e != nil {
		t.Fatal(e)
	}
	rollupJobsField(t, p, tenant, object, field)
}

// rollupJobsField adds one field to an existing object.
func rollupJobsField(t *testing.T, p *pgxpool.Pool, tenant, object, field string) {
	t.Helper()
	if _, e := p.Exec(t.Context(), `INSERT INTO sc_catalog.fields(id,tenant_id,object_id,api_name,physical_column,definition,ordinal) VALUES($1,$2,$3,$1,$1,'{}',0)`, field, tenant, object); e != nil {
		t.Fatal(e)
	}
}

// rollupJobsAs runs fn in a transaction as role (the pool's own user when
// role is empty) with tenant set, and always rolls it back.
func rollupJobsAs(ctx context.Context, p *pgxpool.Pool, role, tenant string, fn func(pgx.Tx) error) error {
	tx, e := p.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	if role != "" {
		if _, e = tx.Exec(ctx, "SET LOCAL ROLE "+pgx.Identifier{role}.Sanitize()); e != nil {
			return e
		}
	}
	if _, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); e != nil {
		return e
	}
	return fn(tx)
}

// rollupJobsCount counts the job rows role sees with tenant set.
func rollupJobsCount(t *testing.T, p *pgxpool.Pool, role, tenant string) int {
	t.Helper()
	var n int
	if e := rollupJobsAs(t.Context(), p, role, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT count(*) FROM sc_setup.rollup_jobs").Scan(&n)
	}); e != nil {
		t.Fatalf("count as %q for %s: %v", role, tenant, e)
	}
	return n
}

// rollupJobsExec runs one statement as role with tenant set and returns its
// error.
func rollupJobsExec(ctx context.Context, p *pgxpool.Pool, role, tenant, sql string, args ...any) error {
	return rollupJobsAs(ctx, p, role, tenant, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, sql, args...)
		return e
	})
}

// Plan 63, Task 4: the job table's columns, keys and status check, its
// cascades from the catalog (departure 13) and the records role's read-only
// access.
func TestRollupJobsMigration(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('a')")
	rollupJobsSeed(t, p, "a", "obj-a", "a01", "fld-a")
	if e := inTenant(p, "a", func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, rollupJobInsert, "a", "job-1", "fld-a", "Pending"); e != nil {
			return e
		}
		_, e := tx.Exec(ctx, rollupJobInsert, "a", "job-2", "fld-a", "Running")
		return e
	}); e != nil {
		t.Fatal(e)
	}
	var defaults int
	if e := rollupJobsAs(ctx, p, "", "a", func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM sc_setup.rollup_jobs WHERE last_id IS NULL AND error IS NULL AND created_at IS NOT NULL AND updated_at IS NOT NULL").Scan(&defaults)
	}); e != nil || defaults != 2 {
		t.Fatalf("%d rows with defaults: %v", defaults, e)
	}
	for _, c := range []struct {
		name, state, sql string
		args             []any
	}{
		{"unknown status", "23514", rollupJobInsert, []any{"a", "job-x", "fld-a", "Other"}},
		{"no definition", "23502", "INSERT INTO sc_setup.rollup_jobs(tenant_id,id,field_id,status) VALUES('a','job-x','fld-a','Pending')", nil},
		{"no field", "23502", `INSERT INTO sc_setup.rollup_jobs(tenant_id,id,definition,status) VALUES('a','job-x','{}','Pending')`, nil},
		{"duplicate key", "23505", rollupJobInsert, []any{"a", "job-1", "fld-a", "Done"}},
		{"unknown field", "23503", rollupJobInsert, []any{"a", "job-x", "fld-missing", "Pending"}},
		{"long last id", "22001", `INSERT INTO sc_setup.rollup_jobs(tenant_id,id,field_id,definition,status,last_id) VALUES('a','job-x','fld-a','{}','Pending','0123456789012345678')`, nil},
	} {
		if e := rollupJobsExec(ctx, p, "", "a", c.sql, c.args...); sqlState(e) != c.state {
			t.Errorf("%s: want SQLSTATE %s, got %v", c.name, c.state, e)
		}
	}

	if n := rollupJobsCount(t, p, "salescompel_records", "a"); n != 2 {
		t.Fatalf("records role reads %d jobs, want 2", n)
	}
	for _, sql := range []string{
		`INSERT INTO sc_setup.rollup_jobs(tenant_id,id,field_id,definition,status) VALUES('a','job-r','fld-a','{}','Pending')`,
		"UPDATE sc_setup.rollup_jobs SET status='Done'",
		"DELETE FROM sc_setup.rollup_jobs",
	} {
		if e := rollupJobsExec(ctx, p, "salescompel_records", "a", sql); sqlState(e) != "42501" {
			t.Errorf("records role %s: want 42501, got %v", sql, e)
		}
	}
	if n := rollupJobsCount(t, p, "", "a"); n != 2 {
		t.Fatalf("%d jobs after the refused writes, want 2", n)
	}

	productExec(t, p, "DELETE FROM sc_catalog.fields WHERE id='fld-a'")
	if n := rollupJobsCount(t, p, "", "a"); n != 0 {
		t.Fatalf("%d jobs left after their field was deleted", n)
	}
	rollupJobsField(t, p, "a", "obj-a", "fld-b")
	if e := inTenant(p, "a", func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, rollupJobInsert, "a", "job-3", "fld-b", "Pending")
		return e
	}); e != nil {
		t.Fatal(e)
	}
	if n := rollupJobsCount(t, p, "", "a"); n != 1 {
		t.Fatalf("%d jobs before the object delete, want 1", n)
	}
	productExec(t, p, "DELETE FROM sc_catalog.objects WHERE id='obj-a'")
	if n := rollupJobsCount(t, p, "", "a"); n != 0 {
		t.Fatalf("%d jobs left after their object was deleted", n)
	}
}

// With tenant b set, tenant a's jobs are invisible to the owner (forced row
// security) and to the records role, and the owner cannot write a row for
// tenant a.
func TestRollupJobsTenantIsolation(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('a'),('b')")
	rollupJobsSeed(t, p, "a", "obj-a", "a01", "fld-a")
	if e := inTenant(p, "a", func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, rollupJobInsert, "a", "job-a", "fld-a", "Pending")
		return e
	}); e != nil {
		t.Fatal(e)
	}
	for _, role := range []string{"salescompel_owner", "salescompel_records"} {
		for tenant, want := range map[string]int{"a": 1, "b": 0} {
			if n := rollupJobsCount(t, p, role, tenant); n != want {
				t.Errorf("%s with tenant %s reads %d jobs, want %d", role, tenant, n, want)
			}
		}
	}
	// The owner may write the row with tenant a set, so the refusal with
	// tenant b set is the policy's, not a missing privilege.
	if e := rollupJobsExec(ctx, p, "salescompel_owner", "a", rollupJobInsert, "a", "job-b", "fld-a", "Pending"); e != nil {
		t.Fatalf("owner with tenant a: %v", e)
	}
	if e := rollupJobsExec(ctx, p, "salescompel_owner", "b", rollupJobInsert, "a", "job-b", "fld-a", "Pending"); sqlState(e) != "42501" || !strings.Contains(e.Error(), "row-level security") {
		t.Errorf("owner with tenant b wrote a row for tenant a: %v", e)
	}
	// A job cannot name another tenant's field, whoever writes it.
	productExec(t, p, "INSERT INTO sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix) VALUES('obj-b','b','Widget__c','Widget','Widgets',false,'sc_records','widgets_b','a01')")
	rollupJobsField(t, p, "b", "obj-b", "fld-b")
	if e := rollupJobsExec(ctx, p, "salescompel_owner", "a", rollupJobInsert, "a", "job-x", "fld-b", "Pending"); sqlState(e) != "23503" {
		t.Errorf("tenant a's job on tenant b's field: want 23503, got %v", e)
	}
	var changed int64 = -1
	if e := rollupJobsAs(ctx, p, "salescompel_owner", "b", func(tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, "UPDATE sc_setup.rollup_jobs SET status='Done' WHERE id='job-a'")
		changed = tag.RowsAffected()
		return e
	}); e != nil || changed != 0 {
		t.Errorf("owner with tenant b changed %d of tenant a's jobs: %v", changed, e)
	}
	changed = -1
	if e := rollupJobsAs(ctx, p, "salescompel_owner", "b", func(tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, "DELETE FROM sc_setup.rollup_jobs WHERE id='job-a'")
		changed = tag.RowsAffected()
		return e
	}); e != nil || changed != 0 {
		t.Errorf("owner with tenant b deleted %d of tenant a's jobs: %v", changed, e)
	}
	if n := rollupJobsCount(t, p, "", "a"); n != 1 {
		t.Errorf("tenant a has %d jobs, want 1", n)
	}
}

// D63-09: a database at the version before holding a stored RollupSummary
// artifact upgrades to a job table equal to a fresh install's, and the
// artifact stays an artifact.
func TestRollupJobsUpgrade(t *testing.T) {
	p, fresh := testPool(t), testPool(t)
	ctx := t.Context()
	before := 0
	for i, c := range manifest() {
		if c.entry.Name == "roll-up jobs" {
			before = i
		}
	}
	if before == 0 {
		t.Fatal("migration not in the manifest")
	}
	if e := up(ctx, p, manifest()[:before]); e != nil {
		t.Fatal(e)
	}
	var exists bool
	if e := p.QueryRow(ctx, "SELECT to_regclass('sc_setup.rollup_jobs') IS NOT NULL").Scan(&exists); e != nil || exists {
		t.Fatalf("job table exists before its migration %v: %v", exists, e)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('up')",
		"INSERT INTO sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix) VALUES('obj-up','up','Widget__c','Widget','Widgets',false,'sc_records','widgets','a01')")
	source := []byte(`{"name":"Total__c","type":"RollupSummary","summaryOperation":"count"}`)
	if _, e := p.Exec(ctx, "INSERT INTO sc_catalog.artifacts(id,tenant_id,source,object_id,api_name,kind) VALUES('art-up','up',$1,'obj-up','Total__c','RollupSummary')", source); e != nil {
		t.Fatal(e)
	}
	for _, pool := range []*pgxpool.Pool{p, fresh} {
		if e := Up(ctx, pool); e != nil {
			t.Fatal(e)
		}
	}

	describe := func(pool *pgxpool.Pool) []string {
		t.Helper()
		r, e := pool.Query(ctx, `WITH t AS (SELECT c.oid,c.relname,c.relacl,c.relrowsecurity,c.relforcerowsecurity,c.relowner FROM pg_class c
 WHERE c.oid='sc_setup.rollup_jobs'::regclass)
 SELECT relname||' rls '||relrowsecurity||' force '||relforcerowsecurity||' owner '||relowner::regrole||' acl '||coalesce(relacl::text,'') FROM t
 UNION ALL SELECT t.relname||'.'||a.attname||' '||format_type(a.atttypid,a.atttypmod)||' notnull '||a.attnotnull||' default '||coalesce(pg_get_expr(d.adbin,d.adrelid),'')||' acl '||coalesce(a.attacl::text,'')
  FROM t JOIN pg_attribute a ON a.attrelid=t.oid AND a.attnum>0 AND NOT a.attisdropped LEFT JOIN pg_attrdef d ON d.adrelid=t.oid AND d.adnum=a.attnum
 UNION ALL SELECT t.relname||' '||k.conname||' '||pg_get_constraintdef(k.oid) FROM t JOIN pg_constraint k ON k.conrelid=t.oid
 UNION ALL SELECT t.relname||' policy '||l.polname||' '||coalesce(pg_get_expr(l.polqual,l.polrelid),'')||' '||coalesce(pg_get_expr(l.polwithcheck,l.polrelid),'') FROM t JOIN pg_policy l ON l.polrelid=t.oid
 UNION ALL SELECT i.tablename||' index '||i.indexdef FROM pg_indexes i WHERE i.schemaname='sc_setup' AND i.tablename='rollup_jobs'
 ORDER BY 1`)
		if e != nil {
			t.Fatal(e)
		}
		out, e := pgx.CollectRows(r, pgx.RowTo[string])
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	got, want := describe(p), describe(fresh)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("upgraded %q\nfresh %q", got, want)
	}
	has := map[string]bool{}
	for _, line := range got {
		has[line] = true
	}
	for _, line := range []string{
		"rollup_jobs rollup_jobs_pkey PRIMARY KEY (tenant_id, id)",
		"rollup_jobs rollup_jobs_status_check CHECK ((status = ANY (ARRAY['Pending'::text, 'Running'::text, 'Done'::text, 'Failed'::text])))",
		"rollup_jobs policy tenant_isolation " + rollupJobsPolicy + " " + rollupJobsPolicy,
		"rollup_jobs.definition jsonb notnull true default  acl ",
		"rollup_jobs.status text notnull true default  acl ",
		"rollup_jobs.last_id character varying(18) notnull false default  acl ",
		"rollup_jobs.error text notnull false default  acl ",
		"rollup_jobs.created_at timestamp with time zone notnull true default now() acl ",
		"rollup_jobs.updated_at timestamp with time zone notnull true default now() acl ",
	} {
		if !has[line] {
			t.Errorf("missing %q in %q", line, got)
		}
	}
	// The printed table name may or may not carry its schema, and the access
	// list's order is not pinned, so these lines are matched by their parts.
	for _, c := range []struct{ prefix, suffix string }{
		{"rollup_jobs rls true force true owner salescompel_owner acl {", "}"},
		{"rollup_jobs rollup_jobs_tenant_id_field_id_fkey FOREIGN KEY (tenant_id, field_id) REFERENCES ", "fields(tenant_id, id) ON DELETE CASCADE"},
		{"rollup_jobs rollup_jobs_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES ", "tenants(id) ON DELETE CASCADE"},
		{"rollup_jobs index CREATE INDEX rollup_jobs_open ON ", " USING btree (tenant_id, created_at, id) WHERE (status = ANY (ARRAY['Pending'::text, 'Running'::text]))"},
		{"rollup_jobs index CREATE INDEX rollup_jobs_field ON ", " USING btree (tenant_id, field_id)"},
	} {
		found := false
		for _, line := range got {
			found = found || strings.HasPrefix(line, c.prefix) && strings.HasSuffix(line, c.suffix)
		}
		if !found {
			t.Errorf("no line %q...%q in %q", c.prefix, c.suffix, got)
		}
	}
	// Only the records role holds a grant besides the owner, and only SELECT.
	var grants string
	if e := p.QueryRow(ctx, "SELECT coalesce(string_agg(grantee||':'||privilege_type,',' ORDER BY grantee,privilege_type),'') FROM information_schema.table_privileges WHERE table_schema='sc_setup' AND table_name='rollup_jobs' AND grantee<>'salescompel_owner'").Scan(&grants); e != nil || grants != "salescompel_records:SELECT" {
		t.Fatalf("grants besides the owner %q: %v", grants, e)
	}

	var kind string
	var stored []byte
	var active bool
	if e := p.QueryRow(ctx, "SELECT kind,source,active FROM sc_catalog.artifacts WHERE id='art-up' AND tenant_id='up' AND api_name='Total__c'").Scan(&kind, &stored, &active); e != nil || kind != "RollupSummary" || string(stored) != string(source) || active {
		t.Fatalf("artifact after upgrade: kind %q source %q active %v: %v", kind, stored, active, e)
	}
	if n := rollupJobsCount(t, p, "", "up"); n != 0 {
		t.Fatalf("upgrade queued %d jobs, want none", n)
	}
}
