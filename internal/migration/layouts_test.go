package migration

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/layout"
)

func layoutUpgrade(t *testing.T) *pgxpool.Pool {
	t.Helper()
	p := testPool(t)
	ctx := context.Background()
	if e := up(ctx, p, manifest()[:1]); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Exec(ctx, "INSERT INTO tenants VALUES('layout1'),('layout2')"); e != nil {
		t.Fatal(e)
	}
	if e := up(ctx, p, manifest()[:8]); e != nil {
		t.Fatal(e)
	}
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	return p
}
func TestMigrationLayoutsUpgrade(t *testing.T) {
	p := layoutUpgrade(t)
	ctx := context.Background()
	for _, tenant := range []string{"layout1", "layout2"} {
		rows, e := p.Query(ctx, "SELECT o.api_name,l.name,l.body FROM sc_setup.layouts l JOIN sc_catalog.objects o ON o.tenant_id=l.tenant_id AND o.id=l.object_id WHERE l.tenant_id=$1 ORDER BY o.api_name", tenant)
		if e != nil {
			t.Fatal(e)
		}
		n := 0
		for rows.Next() {
			var object, name string
			var raw []byte
			var body layout.Body
			if e = rows.Scan(&object, &name, &raw); e != nil {
				t.Fatal(e)
			}
			if e = json.Unmarshal(raw, &body); e != nil {
				t.Fatal(e)
			}
			if name != object+" Layout" || !reflect.DeepEqual(body, layout.DefaultBody(object)) {
				t.Fatalf("%s: %s %s", tenant, name, raw)
			}
			n++
		}
		e = rows.Err()
		rows.Close()
		if e != nil || n != 2 {
			t.Fatalf("layouts=%d error=%v", n, e)
		}
	}
	var n int
	if e := p.QueryRow(ctx, "SELECT count(*) FROM sc_setup.layout_assignments").Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}
func TestMigrationLayoutsRLS(t *testing.T) {
	p := layoutUpgrade(t)
	ctx := context.Background()
	for _, table := range []string{"layouts", "layout_assignments"} {
		var rls, force, read, write bool
		e := p.QueryRow(ctx, "SELECT relrowsecurity,relforcerowsecurity,has_table_privilege('salescompel_records',oid,'SELECT'),has_table_privilege('salescompel_records',oid,'INSERT,UPDATE,DELETE') FROM pg_class WHERE oid=$1::regclass", "sc_setup."+table).Scan(&rls, &force, &read, &write)
		if e != nil || !rls || !force || !read || write {
			t.Fatal(table, rls, force, read, write, e)
		}
	}
	if _, e := p.Exec(ctx, `INSERT INTO sc_setup.layout_assignments SELECT l.tenant_id,p.id,l.object_id,l.id FROM sc_setup.layouts l JOIN sc_setup.profiles p ON p.tenant_id=l.tenant_id AND p.name='Standard User'`); e != nil {
		t.Fatal(e)
	}
	_, e := p.Exec(ctx, "DELETE FROM sc_setup.layouts WHERE tenant_id='layout1'")
	var pe *pgconn.PgError
	if !errors.As(e, &pe) || pe.Code != "23503" {
		t.Fatalf("assigned delete: %v", e)
	}
	// Exercise the actual records login against this disposable database.
	cfg, e := pgxpool.ParseConfig(p.Config().ConnString())
	if e != nil {
		t.Fatal(e)
	}
	cfg.ConnConfig.Database = p.Config().ConnConfig.Database
	cfg.ConnConfig.User = "rt_records"
	cfg.ConnConfig.Password = "rt-local"
	runtime, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer runtime.Close()
	tx, e := runtime.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id','layout1',true)"); e != nil {
		t.Fatal(e)
	}
	for _, table := range []string{"layouts", "layout_assignments"} {
		var n, foreign int
		if e = tx.QueryRow(ctx, "SELECT count(*),count(*) FILTER(WHERE tenant_id!='layout1') FROM sc_setup."+table).Scan(&n, &foreign); e != nil || n != 2 || foreign != 0 {
			t.Fatal(table, n, foreign, e)
		}
	}
}

// Both parent cascades must work even while layouts are assigned.
func TestMigrationLayoutsParentCascades(t *testing.T) {
	p := layoutUpgrade(t)
	ctx := context.Background()
	if _, e := p.Exec(ctx, `INSERT INTO sc_setup.layout_assignments SELECT l.tenant_id,p.id,l.object_id,l.id FROM sc_setup.layouts l JOIN sc_setup.profiles p ON p.tenant_id=l.tenant_id AND p.name='Standard User'`); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Exec(ctx, "DELETE FROM sc_setup.profiles WHERE tenant_id='layout1' AND name='Standard User'"); e != nil {
		t.Fatal("profile cascade:", e)
	}
	if _, e := p.Exec(ctx, "DELETE FROM sc_catalog.objects WHERE tenant_id='layout2' AND api_name='Account'"); e != nil {
		t.Fatal("object cascade:", e)
	}
	var assignments, layouts int
	e := p.QueryRow(ctx, `SELECT (SELECT count(*) FROM sc_setup.layout_assignments),
 (SELECT count(*) FROM sc_setup.layouts WHERE tenant_id='layout2')`).Scan(&assignments, &layouts)
	if e != nil || assignments != 1 || layouts != 1 {
		t.Fatal(assignments, layouts, e)
	}
}
