package migration

import (
	"context"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// D48-05, D48-11: an upgraded database keeps the day's count as shard 0, row
// security on the counter stays forced, a tenant has no Bulk maximum of its
// own, and both tables end up as in a fresh install.
func TestUsageLimitsUpgrade(t *testing.T) {
	p, fresh := testPool(t), testPool(t)
	ctx := context.Background()
	before := 0
	for i, c := range manifest() {
		if c.entry.Name == "usage limits" {
			before = i
		}
	}
	if before == 0 {
		t.Fatal("migration not in the manifest")
	}
	if e := up(ctx, p, manifest()[:1]); e != nil {
		t.Fatal(e)
	}
	productExec(t, p, "INSERT INTO tenants VALUES('usage')")
	if e := up(ctx, p, manifest()[:before]); e != nil {
		t.Fatal(e)
	}
	productExec(t, p, "INSERT INTO sc_setup.api_usage(tenant_id,day,requests) VALUES('usage',(now() AT TIME ZONE 'utc')::date,7)")
	for _, pool := range []*pgxpool.Pool{p, fresh} {
		if e := Up(ctx, pool); e != nil {
			t.Fatal(e)
		}
	}
	var rows, shard int
	var requests int64
	if e := p.QueryRow(ctx, "SELECT count(*),max(shard),sum(requests)::bigint FROM sc_setup.api_usage WHERE tenant_id='usage'").Scan(&rows, &shard, &requests); e != nil || rows != 1 || shard != 0 || requests != 7 {
		t.Fatalf("%d rows, shard %d, %d requests: %v", rows, shard, requests, e)
	}
	var unset bool
	if e := p.QueryRow(ctx, "SELECT daily_bulk_batches IS NULL AND daily_bulk_query_jobs IS NULL FROM sc_catalog.settings WHERE tenant_id='usage'").Scan(&unset); e != nil || !unset {
		t.Fatalf("Bulk maxima unset %v: %v", unset, e)
	}

	describe := func(pool *pgxpool.Pool) []string {
		t.Helper()
		r, e := pool.Query(ctx, `WITH t AS (SELECT c.oid,c.relname,c.relacl,c.relrowsecurity,c.relforcerowsecurity,c.relowner FROM pg_class c
 WHERE c.oid IN ('sc_setup.api_usage'::regclass,'sc_catalog.settings'::regclass))
 SELECT relname||' rls '||relrowsecurity||' force '||relforcerowsecurity||' owner '||relowner::regrole||' acl '||coalesce(relacl::text,'') FROM t
 UNION ALL SELECT t.relname||'.'||a.attname||' '||format_type(a.atttypid,a.atttypmod)||' notnull '||a.attnotnull||' default '||coalesce(pg_get_expr(d.adbin,d.adrelid),'')||' acl '||coalesce(a.attacl::text,'')
  FROM t JOIN pg_attribute a ON a.attrelid=t.oid AND a.attnum>0 AND NOT a.attisdropped LEFT JOIN pg_attrdef d ON d.adrelid=t.oid AND d.adnum=a.attnum
 UNION ALL SELECT t.relname||' '||k.conname||' '||pg_get_constraintdef(k.oid) FROM t JOIN pg_constraint k ON k.conrelid=t.oid
 UNION ALL SELECT t.relname||' policy '||l.polname||' '||coalesce(pg_get_expr(l.polqual,l.polrelid),'')||' '||coalesce(pg_get_expr(l.polwithcheck,l.polrelid),'') FROM t JOIN pg_policy l ON l.polrelid=t.oid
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
		"api_usage.shard smallint notnull true default 0 acl ",
		"api_usage api_usage_pkey PRIMARY KEY (tenant_id, day, shard)",
		"settings.daily_bulk_batches integer notnull false default  acl ",
		"settings.daily_bulk_query_jobs integer notnull false default  acl ",
	} {
		if !has[line] {
			t.Errorf("missing %q in %q", line, got)
		}
	}
	var forced bool
	if e := p.QueryRow(ctx, "SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid='sc_setup.api_usage'::regclass").Scan(&forced); e != nil || !forced {
		t.Fatalf("row security forced %v: %v", forced, e)
	}
	for _, bad := range []string{
		"INSERT INTO sc_setup.api_usage(tenant_id,day,shard) VALUES('usage','2027-01-01',16)",
		"UPDATE sc_catalog.settings SET daily_bulk_batches=0 WHERE tenant_id='usage'",
		"UPDATE sc_catalog.settings SET daily_bulk_query_jobs=0 WHERE tenant_id='usage'",
	} {
		if _, e := p.Exec(ctx, bad); e == nil {
			t.Errorf("accepted: %s", bad)
		}
	}
}
