package migration

import (
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"reflect"
	"testing"
)

var metadataTables = []string{"metadata_jobs", "metadata_components", "metadata_remainders", "record_types", "record_type_visibilities"}

func TestMetadataUpgrade(t *testing.T) {
	ctx := t.Context()
	old, fresh := testPool(t), testPool(t)
	// The upgraded tenant exists before the catalog migrations, so it has a
	// catalog at 0018. The bare tenant is created afterwards and has none.
	if err := up(ctx, old, manifest()[:1]); err != nil {
		t.Fatal(err)
	}
	productExec(t, old, "INSERT INTO public.tenants(id) VALUES('upgrade')")
	if err := up(ctx, old, manifest()[:18]); err != nil {
		t.Fatal(err)
	}
	productExec(t, old, "INSERT INTO public.tenants(id) VALUES('bare')")
	for _, p := range []*pgxpool.Pool{old, fresh} {
		if err := Up(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	seedTenant(t, fresh, "fresh")
	catalog := func(p *pgxpool.Pool, tenant string) []string {
		rows, e := p.Query(ctx, `SELECT jsonb_build_array(o.api_name,o.label,o.plural_label,o.standard,o.physical_schema,o.physical_table,o.prefix,o.searchable,f.api_name,f.physical_column,f.definition,f.ordinal)::text
 FROM sc_catalog.objects o JOIN sc_catalog.fields f ON f.tenant_id=o.tenant_id AND f.object_id=o.id
 WHERE o.tenant_id=$1 AND o.api_name='RecordType' ORDER BY f.ordinal`, tenant)
		if e != nil {
			t.Fatal(e)
		}
		values, e := pgx.CollectRows(rows, pgx.RowTo[string])
		if e != nil {
			t.Fatal(e)
		}
		return values
	}
	got, want := catalog(old, "upgrade"), catalog(fresh, "fresh")
	if len(want) == 0 || !reflect.DeepEqual(got, want) {
		t.Fatalf("RecordType catalog differs: %v versus %v", got, want)
	}
	if bare := catalog(old, "bare"); len(bare) != 0 {
		t.Fatalf("a tenant without a catalog got RecordType rows: %d", len(bare))
	}
	var objects int
	if e := old.QueryRow(ctx, "SELECT count(*) FROM sc_catalog.objects WHERE tenant_id='bare'").Scan(&objects); e != nil || objects != 0 {
		t.Fatalf("bare tenant catalog objects %d: %v", objects, e)
	}
	for _, table := range metadataTables {
		snapshot := func(p *pgxpool.Pool) []string {
			rows, e := p.Query(ctx, `SELECT v FROM (
 SELECT attname||':'||format_type(atttypid,atttypmod)||':'||attnotnull||':'||coalesce(pg_get_expr(adbin,adrelid),'') AS v FROM pg_attribute LEFT JOIN pg_attrdef ON adrelid=attrelid AND adnum=attnum WHERE attrelid=$1::regclass AND attnum>0
 UNION ALL SELECT relowner::regrole||':'||relrowsecurity||':'||relforcerowsecurity||':'||coalesce(relacl,acldefault('r',relowner))::text FROM pg_class WHERE oid=$1::regclass
 UNION ALL SELECT policyname||':'||qual||':'||with_check FROM pg_policies WHERE schemaname='sc_setup' AND tablename=$2
 UNION ALL SELECT pg_get_triggerdef(oid) FROM pg_trigger WHERE tgrelid=$1::regclass AND NOT tgisinternal
 UNION ALL SELECT indexdef FROM pg_indexes WHERE schemaname='sc_setup' AND tablename=$2
 UNION ALL SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid=$1::regclass
 ) schema ORDER BY v`, "sc_setup."+table, table)
			if e != nil {
				t.Fatal(e)
			}
			values, e := pgx.CollectRows(rows, pgx.RowTo[string])
			if e != nil {
				t.Fatal(e)
			}
			return values
		}
		if !reflect.DeepEqual(snapshot(old), snapshot(fresh)) {
			t.Fatalf("%s schema differs", table)
		}
	}
}

func TestMetadataTablesIsolated(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	productExec(t, p, "INSERT INTO tenants VALUES('a'),('b')", "INSERT INTO sc_setup.permission_sets(tenant_id,id,name,label) VALUES('a','parent','Parent','Parent')")
	inserts := []string{
		"INSERT INTO sc_setup.metadata_jobs(tenant_id,id,kind,status,created_by) VALUES('a','job','deploy','Pending','actor')",
		"INSERT INTO sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by) VALUES('a','type','name','path','bytes','digest','actor')",
		"INSERT INTO sc_setup.metadata_remainders VALUES('a','type','name','xml')",
		"INSERT INTO sc_setup.record_types(tenant_id,id,sobject_type,developer_name,name,created_by,modified_by) VALUES('a','record','Account','Example','Example','actor','actor')",
		"INSERT INTO sc_setup.record_type_visibilities(tenant_id,parent_id,record_type_id,sobject_type,visible,is_default) VALUES('a','parent','record','Account',true,true)",
	}
	for i, table := range metadataTables {
		productExec(t, p, inserts[i])
		tx, e := p.Begin(ctx)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = tx.Exec(ctx, "SET LOCAL ROLE salescompel_owner; SET LOCAL salescompel.tenant_id='b'"); e != nil {
			t.Fatal(e)
		}
		var count int
		if e = tx.QueryRow(ctx, "SELECT count(*) FROM sc_setup."+table).Scan(&count); e != nil || count != 0 {
			t.Fatalf("%s count %d: %v", table, count, e)
		}
		_, e = tx.Exec(ctx, inserts[i])
		var pe *pgconn.PgError
		if !errors.As(e, &pe) || pe.Code != "42501" {
			t.Fatalf("%s wrong-tenant insert: %v", table, e)
		}
		if e = tx.Rollback(ctx); e != nil {
			t.Fatal(e)
		}
	}
}

func TestMetadataTenantKeysAndGrants(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"metadata_jobs", "record_types"} {
		var key string
		err := p.QueryRow(ctx, "SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid=$1::regclass AND contype='p'", "sc_setup."+table).Scan(&key)
		if err != nil || key != "PRIMARY KEY (tenant_id, id)" {
			t.Errorf("%s key %q: %v", table, key, err)
		}
	}
	for _, table := range metadataTables {
		var grants string
		err := p.QueryRow(ctx, `SELECT coalesce(string_agg(privilege_type,',' ORDER BY privilege_type),'') FROM information_schema.table_privileges WHERE table_schema='sc_setup' AND table_name=$1 AND grantee='salescompel_records'`, table).Scan(&grants)
		want := map[string]string{"metadata_jobs": "INSERT,SELECT", "metadata_components": "SELECT", "record_types": "SELECT", "record_type_visibilities": "SELECT"}[table]
		if err != nil || grants != want {
			t.Errorf("%s grants %q want %q: %v", table, grants, want, err)
		}
	}
}

func TestRecordTypeVisibilityDefaults(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants VALUES('a')", "INSERT INTO sc_setup.permission_sets(tenant_id,id,name,label) VALUES('a','parent','Parent','Parent')",
		`INSERT INTO sc_setup.record_types(tenant_id,id,sobject_type,developer_name,name,created_by,modified_by) SELECT 'a',id,obj,id,id,'actor','actor' FROM (VALUES ('one','Account'),('two','Account'),('three','Contact')) r(id,obj)`)
	for _, tc := range []struct{ id, obj, code string }{{"one", "Account", ""}, {"two", "Account", "23505"}, {"three", "Contact", ""}, {"two", "Lead", "23503"}} {
		_, err := p.Exec(ctx, `INSERT INTO sc_setup.record_type_visibilities(tenant_id,parent_id,record_type_id,sobject_type,visible,is_default) VALUES('a','parent',$1,$2,true,true)`, tc.id, tc.obj)
		var pe *pgconn.PgError
		if tc.code == "" && err != nil || tc.code != "" && (!errors.As(err, &pe) || pe.Code != tc.code) {
			t.Errorf("%s/%s: got %v, want SQLSTATE %q", tc.id, tc.obj, err, tc.code)
		}
	}
}
