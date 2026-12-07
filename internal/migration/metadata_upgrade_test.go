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
	if err := up(ctx, old, manifest()[:18]); err != nil {
		t.Fatal(err)
	}
	for _, p := range []*pgxpool.Pool{old, fresh} {
		if err := Up(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range metadataTables {
		snapshot := func(p *pgxpool.Pool) []string {
			rows, e := p.Query(ctx, `SELECT v FROM (
 SELECT attname||':'||format_type(atttypid,atttypmod)||':'||attnotnull AS v FROM pg_attribute WHERE attrelid=$1::regclass AND attnum>0
 UNION ALL SELECT relowner::regrole||':'||relrowsecurity||':'||relforcerowsecurity||':'||relacl::text FROM pg_class WHERE oid=$1::regclass
 UNION ALL SELECT policyname||':'||qual||':'||with_check FROM pg_policies WHERE schemaname='sc_setup' AND tablename=$2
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
