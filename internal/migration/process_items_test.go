package migration

import (
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestProcessItemsMigration(t *testing.T) {
	ctx := t.Context()
	p := testPool(t)
	all := manifest()
	before := slices.IndexFunc(all, func(c change) bool { return c.entry.Name == "process items" })
	if before < 0 {
		t.Fatal("no process items migration")
	}
	if err := up(ctx, p, all[:before]); err != nil {
		t.Fatal(err)
	}
	const insert = `INSERT INTO sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at)
 VALUES('process-items',$1::text,$2,'def','ver',$1::text,'record','user',$3::timestamptz)`
	for _, q := range []string{
		"INSERT INTO tenants(id) VALUES('process-items')",
		`INSERT INTO sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at)
 SELECT 'process-items',kind,kind,'def','ver',kind,'record','user','2030-01-02' FROM unnest(ARRAY['path','async','schedule','workflow']) kind`,
	} {
		if _, err := p.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	var kept int
	if err := p.QueryRow(ctx, "SELECT count(*) FROM sc_flow.scheduled_items WHERE tenant_id='process-items' AND due_at='2030-01-02'").Scan(&kept); err != nil || kept != 4 {
		t.Fatal(kept, err)
	}
	for _, tc := range []struct {
		id, kind string
		due      any
		ok       bool
	}{
		{"parked", "process", nil, true},
		{"timed", "process", "2030-01-02", true},
		{"path-2", "path", "2030-01-02", true},
		{"path-null", "path", nil, false},
		{"async-null", "async", nil, false},
		{"schedule-null", "schedule", nil, false},
		{"workflow-null", "workflow", nil, false},
		{"unknown", "other", "2030-01-02", false},
	} {
		_, err := p.Exec(ctx, insert, tc.id, tc.kind, tc.due)
		var refused *pgconn.PgError
		if tc.ok && err != nil || !tc.ok && (!errors.As(err, &refused) || refused.Code != "23514") {
			t.Errorf("%s: %v", tc.id, err)
		}
	}

	// The save role can park items, and the listing's lookup has its index.
	err := pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id','process-items',true)"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SET LOCAL ROLE salescompel_records"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, insert, "saved", "process", nil)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var index string
	if err := p.QueryRow(ctx, "SELECT pg_get_indexdef('sc_flow.scheduled_items_process_version'::regclass)").Scan(&index); err != nil {
		t.Fatal(err)
	}
	if want := "CREATE INDEX scheduled_items_process_version ON sc_flow.scheduled_items USING btree (tenant_id, version_id) WHERE (kind = 'process'::text)"; index != want {
		t.Fatal(index)
	}
}
