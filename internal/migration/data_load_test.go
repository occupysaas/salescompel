package migration

import (
	"context"
	"strings"
	"testing"
)

// Plan 45: a database at the oldest supported schema upgrades to the load run,
// ID map, blob and file record tables. Runs are unique per unfinished tenant,
// and every new table is tenant-isolated.
func TestDataLoadMigration(t *testing.T) {
	p := testPool(t)
	ctx := context.Background()
	if e := up(ctx, p, manifest()[:1]); e != nil {
		t.Fatal(e)
	}
	productExec(t, p, "INSERT INTO tenants VALUES('loada'),('loadb')")
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"sc_load.runs", "sc_load.steps", "sc_load.id_map", "sc_load.id_alias", "sc_load.row_outcomes",
		"sc_files.blobs", "sc_files.blob_chunks", "public.attachments", "public.content_documents",
		"public.content_versions", "public.content_document_links",
		"sc_bin.attachments", "sc_bin.content_documents", "sc_bin.content_versions", "sc_bin.content_document_links"} {
		var ok bool
		if e := p.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", name).Scan(&ok); e != nil || !ok {
			t.Fatalf("%s missing: %v", name, e)
		}
	}
	run := "INSERT INTO sc_load.runs(id,tenant_id,input_hash,source_org,acting_user,phase,state) VALUES($1,'loada','h','org','u','records',$2)"
	if _, e := p.Exec(ctx, run, "r1", "running"); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Exec(ctx, run, "r2", "running"); e == nil || !strings.Contains(e.Error(), "duplicate key") {
		t.Fatalf("second running run: %v", e)
	}
	if _, e := p.Exec(ctx, run, "r2", "complete"); e != nil {
		t.Fatalf("finished run beside a running one: %v", e)
	}
	if _, e := p.Exec(ctx, run, "r3", "paused"); e == nil || !strings.Contains(e.Error(), "check") {
		t.Fatalf("bad state: %v", e)
	}
	productExec(t, p,
		"INSERT INTO sc_load.id_map(tenant_id,source_org,source_id,object,target_id,run_id) VALUES('loada','org','001000000000001AAA','Account','001000000000001AAA','r1')",
		"INSERT INTO sc_files.blobs(tenant_id,sha256,size) VALUES('loada',repeat('a',64),3)")
	if _, e := p.Exec(ctx, "INSERT INTO sc_load.id_map(tenant_id,source_org,source_id,object,target_id,run_id) VALUES('loada','org','001000000000002AAA','Account','001000000000001AAA','r1')"); e == nil || !strings.Contains(e.Error(), "duplicate key") {
		t.Fatalf("target reuse: %v", e)
	}
	// Aliases share targets but not sources.
	productExec(t, p,
		"INSERT INTO sc_load.id_alias(tenant_id,source_org,source_id,object,target_id,run_id) VALUES('loada','org','00G000000000001AAA','User','005000000000001AAA','r1')",
		"INSERT INTO sc_load.id_alias(tenant_id,source_org,source_id,object,target_id,run_id) VALUES('loada','org','00G000000000002AAA','User','005000000000001AAA','r1')")
	if _, e := p.Exec(ctx, "INSERT INTO sc_load.id_alias(tenant_id,source_org,source_id,object,target_id,run_id) VALUES('loada','org','00G000000000001AAA','User','005000000000002AAA','r1')"); e == nil || !strings.Contains(e.Error(), "duplicate key") {
		t.Fatalf("second alias for one source: %v", e)
	}
	if _, e := p.Exec(ctx, "INSERT INTO public.attachments(tenant_id,id,parent_id,name,blob_sha256) VALUES('loada','00P000000000001AAA','001000000000001AAA','a.txt',repeat('b',64))"); e == nil || !strings.Contains(e.Error(), "foreign key") {
		t.Fatalf("attachment with unknown blob: %v", e)
	}
	productExec(t, p,
		"INSERT INTO public.attachments(tenant_id,id,parent_id,name,blob_sha256) VALUES('loada','00P000000000001AAA','001000000000001AAA','a.txt',repeat('a',64))",
		"INSERT INTO public.content_documents(tenant_id,id,title) VALUES('loada','069000000000001AAA','Doc')",
		"INSERT INTO public.content_versions(tenant_id,id,content_document_id,title,content_url) VALUES('loada','068000000000001AAA','069000000000001AAA','Doc','https://example.com')",
		"INSERT INTO public.content_document_links(tenant_id,id,content_document_id,linked_entity_id) VALUES('loada','06A000000000001AAA','069000000000001AAA','001000000000001AAA')",
		"DELETE FROM public.content_documents WHERE id='069000000000001AAA'")
	var n int
	if e := p.QueryRow(ctx, "SELECT (SELECT count(*) FROM public.content_versions)+(SELECT count(*) FROM public.content_document_links)").Scan(&n); e != nil || n != 0 {
		t.Fatalf("document delete left %d children: %v", n, e)
	}

	// REST can look up an old ID without knowing the source org.
	var indexed bool
	if err := p.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_index
		WHERE indrelid='sc_load.id_map'::regclass AND indisvalid AND indpred IS NULL
		AND pg_get_indexdef(indexrelid,1,true)='tenant_id'
		AND pg_get_indexdef(indexrelid,2,true)='source_id')`).Scan(&indexed); err != nil || !indexed {
		t.Errorf("missing index for tenant and source ID: %v", err)
	}

	// Plan 84 allows the records login to read just the old-ID lookup columns.
	var readable string
	if e := p.QueryRow(ctx, `SELECT coalesce(string_agg(attname,',' ORDER BY attnum),'')
		FROM pg_attribute WHERE attrelid='sc_load.id_map'::regclass AND attnum>0 AND NOT attisdropped
		AND has_column_privilege('salescompel_records',attrelid,attnum,'SELECT')`).Scan(&readable); e != nil || readable != "tenant_id,source_id,target_id,loaded_at" {
		t.Fatalf("records login reads id_map columns %q: %v", readable, e)
	}
	var loadRights bool
	if e := p.QueryRow(ctx, `SELECT has_schema_privilege('salescompel_records','sc_load','CREATE') OR EXISTS(
		SELECT FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='sc_load' AND
		(has_table_privilege('salescompel_records',c.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
		OR has_any_column_privilege('salescompel_records',c.oid,'INSERT,UPDATE,REFERENCES')
		OR (c.relname<>'id_map' AND has_any_column_privilege('salescompel_records',c.oid,'SELECT'))))`).Scan(&loadRights); e != nil || loadRights {
		t.Fatalf("records login has extra sc_load rights: %v %v", loadRights, e)
	}

	// The records login sees only its own tenant, and every new table has
	// forced row security with the tenant policy.
	for _, tbl := range []string{"sc_load.runs", "sc_load.steps", "sc_load.id_map", "sc_load.id_alias", "sc_load.row_outcomes", "sc_files.blobs",
		"sc_files.blob_chunks", "public.attachments", "public.content_documents", "public.content_versions", "public.content_document_links"} {
		var force bool
		var pol int
		if e := p.QueryRow(ctx, `SELECT c.relrowsecurity AND c.relforcerowsecurity,(SELECT count(*) FROM pg_policy WHERE polrelid=c.oid AND polname='tenant_isolation')
			FROM pg_class c WHERE c.oid=$1::regclass`, tbl).Scan(&force, &pol); e != nil || !force || pol != 1 {
			t.Fatalf("%s: force=%v policies=%d %v", tbl, force, pol, e)
		}
	}
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "SET LOCAL ROLE salescompel_records"); e != nil {
		t.Fatal(e)
	}
	count := func(tenant string) int {
		if _, e := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); e != nil {
			t.Fatal(e)
		}
		var c, mappings int
		if e := tx.QueryRow(ctx, "SELECT (SELECT count(*) FROM sc_files.blobs), (SELECT count(target_id) FROM sc_load.id_map)").Scan(&c, &mappings); e != nil {
			t.Fatal(e)
		}
		if mappings != c {
			t.Fatalf("tenant %s sees %d mappings and %d blobs", tenant, mappings, c)
		}
		return c
	}
	if a, b := count("loada"), count("loadb"); a != 1 || b != 0 {
		t.Fatalf("tenant a sees %d, tenant b sees %d", a, b)
	}
}

func TestWrittenAtBackfill(t *testing.T) {
	admin := testPool(t)
	owner := operatorPool(t, admin)
	ctx := context.Background()
	if err := up(ctx, owner, manifest()[:44]); err != nil {
		t.Fatal(err)
	}
	productExec(t, admin,
		"INSERT INTO tenants VALUES('loada'),('loadb')",
		`INSERT INTO sc_load.runs(id,tenant_id,input_hash,source_org,acting_user,phase,state,created_at,finished_at) VALUES
			('old','loada','h1','org','u','records','abandoned','2026-04-01','2026-04-01 01:00+00'),
			('other','loada','h2','org2','u','complete','complete','2026-04-02','2026-04-02 01:00+00'),
			('second','loadb','h3','org','u','complete','complete','2026-04-02','2026-04-02 02:00+00'),
			('adopter','loada','h4','org','u','complete','complete','2026-04-03','2026-04-03 12:34:56+00'),
			('later','loada','h5','org','u','complete','complete','2026-04-04','2026-04-04 01:00+00'),
			('alone','loada','h6','org','u','records','abandoned','2026-04-05','2026-04-05 01:00+00'),
			('running','loada','h7','org','u','records','running','2026-04-06',NULL)`,
		`INSERT INTO sc_load.id_map(tenant_id,source_org,source_id,object,target_id,run_id)
		 SELECT tenant_id,source_org,id,'Account',id,id FROM sc_load.runs`)
	if err := Up(ctx, owner); err != nil {
		t.Fatal(err)
	}
	for run, want := range map[string]any{
		"old": "2026-04-03 12:34:56+00", "adopter": "2026-04-03 12:34:56+00",
		"second": "2026-04-02 02:00+00", "alone": nil, "running": nil,
	} {
		var matches bool
		err := admin.QueryRow(ctx, `SELECT written_at IS NOT DISTINCT FROM $2::text::timestamptz
			FROM sc_load.id_map WHERE run_id=$1`, run, want).Scan(&matches)
		if err != nil || !matches {
			t.Errorf("run %s: expected written_at %v, matches=%v, error=%v", run, want, matches, err)
		}
	}
}
