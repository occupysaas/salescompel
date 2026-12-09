package migration

import (
	"context"
	"strings"
	"testing"
)

// Plan 32: every sc_bulk table is keyed by tenant first, has forced row
// security with the tenant policy, and gives the records login exactly
// SELECT, INSERT, UPDATE and DELETE, as sc_bin does.
func TestBulkAPIMigration(t *testing.T) {
	p := testPool(t)
	ctx := context.Background()
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	want := map[string]string{
		"jobs":           "tenant_id,id",
		"job_events":     "tenant_id,seq",
		"event_counters": "tenant_id",
		"files":          "tenant_id,job_id,name,seq",
		"ingest_rows":    "tenant_id,job_id,row_no",
	}
	rows, e := p.Query(ctx, `SELECT c.relname,c.relrowsecurity,c.relforcerowsecurity,
		(SELECT count(*) FROM pg_policy WHERE polrelid=c.oid AND polname='tenant_isolation'),
		(SELECT string_agg(a.attname,',' ORDER BY array_position(x.indkey::int2[],a.attnum)) FROM pg_index x
		  JOIN pg_attribute a ON a.attrelid=c.oid AND a.attnum=ANY(x.indkey) WHERE x.indrelid=c.oid AND x.indisprimary),
		has_table_privilege('salescompel_records',c.oid,'SELECT'),has_table_privilege('salescompel_records',c.oid,'INSERT'),
		has_table_privilege('salescompel_records',c.oid,'UPDATE'),has_table_privilege('salescompel_records',c.oid,'DELETE'),
		has_table_privilege('salescompel_records',c.oid,'TRUNCATE'),pg_get_userbyid(c.relowner)
		FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='sc_bulk' AND c.relkind='r' ORDER BY 1`)
	if e != nil {
		t.Fatal(e)
	}
	seen := 0
	for rows.Next() {
		var name, pk, owner string
		var rls, force, sel, ins, upd, del, trunc bool
		var policies int
		if e = rows.Scan(&name, &rls, &force, &policies, &pk, &sel, &ins, &upd, &del, &trunc, &owner); e != nil {
			t.Fatal(e)
		}
		if want[name] == "" {
			t.Fatalf("unexpected table sc_bulk.%s", name)
		}
		seen++
		if !rls || !force || policies != 1 || pk != want[name] || !sel || !ins || !upd || !del || trunc || owner != "salescompel_owner" {
			t.Fatalf("sc_bulk.%s: rls=%v force=%v policies=%d pk=%s grants=%v%v%v%v truncate=%v owner=%s", name, rls, force, policies, pk, sel, ins, upd, del, trunc, owner)
		}
	}
	if e = rows.Err(); e != nil || seen != len(want) {
		t.Fatalf("saw %d tables, %v", seen, e)
	}
	// A job's creator is a user or a role, never both or neither.
	if _, e = p.Exec(ctx, "INSERT INTO tenants(id) VALUES('bulkcheck')"); e != nil {
		t.Fatal(e)
	}
	insert := `INSERT INTO sc_bulk.jobs(tenant_id,id,kind,object,operation,state,created_by_id,creator_role)
		VALUES('bulkcheck',$1,'ingest','Account','insert','Open',$2,$3)`
	for _, c := range []struct {
		id         string
		user, role any
		ok         bool
	}{
		{"750000000000001AAA", "005000000000001AAA", nil, true},
		{"750000000000002AAA", nil, "admin", true},
		{"750000000000003AAA", nil, nil, false},
		{"750000000000004AAA", "005000000000001AAA", "admin", false},
	} {
		_, e = p.Exec(ctx, insert, c.id, c.user, c.role)
		if (e == nil) != c.ok || e != nil && !strings.Contains(e.Error(), "check") {
			t.Fatalf("creator user=%v role=%v: %v", c.user, c.role, e)
		}
	}
}
