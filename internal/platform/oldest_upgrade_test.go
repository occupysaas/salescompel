package platform

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/migration"
)

// tenantIDs maps the generated ids of one tenant that other rows refer to, and
// its bounce key, which is random (Plan 80, D80-08).
const tenantIDs = `
SELECT id,'object '||api_name FROM sc_catalog.objects WHERE tenant_id=$1
UNION ALL SELECT f.id,'field '||o.api_name||'.'||f.api_name FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id WHERE f.tenant_id=$1
UNION ALL SELECT id,'profile '||name FROM sc_setup.profiles WHERE tenant_id=$1
UNION ALL SELECT s.id,'permission set '||coalesce(p.name,s.name) FROM sc_setup.permission_sets s LEFT JOIN sc_setup.profiles p ON p.tenant_id=s.tenant_id AND p.id=s.profile_id WHERE s.tenant_id=$1
UNION ALL SELECT id,'price book '||name FROM pricebooks WHERE tenant_id=$1
UNION ALL SELECT bounce_key,'bounce key' FROM sc_flow.email_settings WHERE tenant_id=$1`

// comparableRows returns every row a tenant has, by table, without what
// differs by construction: tenant_id, a row's own id and timestamps. An id
// that refers to another row is replaced by that row's name, and the rows of
// the records in skip are left out. Neither tenant has custom objects, so no
// physical name is generated.
func comparableRows(t *testing.T, p *pgxpool.Pool, tenant string, skip ...string) map[string][]string {
	t.Helper()
	ctx := t.Context()
	var pairs []string
	rows, e := p.Query(ctx, tenantIDs, tenant)
	if e != nil {
		t.Fatal(e)
	}
	var id, name string
	if _, e = pgx.ForEachRow(rows, []any{&id, &name}, func() error { pairs = append(pairs, id, name); return nil }); e != nil {
		t.Fatal(e)
	}
	names := strings.NewReplacer(pairs...)
	rows, e = p.Query(ctx, `SELECT c.oid::regclass::text FROM pg_class c JOIN pg_attribute a ON a.attrelid=c.oid
	 WHERE c.relkind IN('r','p') AND a.attname='tenant_id' AND NOT a.attisdropped ORDER BY 1`)
	if e != nil {
		t.Fatal(e)
	}
	tables, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		t.Fatal(e)
	}
	out := map[string][]string{}
	for _, table := range tables {
		rows, e = p.Query(ctx, `SELECT (SELECT coalesce(jsonb_object_agg(key,value),'{}') FROM jsonb_each(to_jsonb(r))
		 WHERE key NOT IN('tenant_id','id','created_date','last_modified_date','system_modstamp','last_activated_date') AND key NOT LIKE '%\_at')::text,to_jsonb(r)::text FROM `+table+` r WHERE tenant_id=$1`, tenant)
		if e != nil {
			t.Fatal(table, e)
		}
		var line, whole string
		if _, e = pgx.ForEachRow(rows, []any{&line, &whole}, func() error {
			if !slices.ContainsFunc(skip, func(id string) bool { return strings.Contains(whole, `"`+id+`"`) }) {
				out[table] = append(out[table], names.Replace(line))
			}
			return nil
		}); e != nil {
			t.Fatal(table, e)
		}
		slices.Sort(out[table])
	}
	return out
}

// A tenant of the oldest baseline ends equal to a new one, and works. What is
// compared comes from the database, so an object, a grant or a table that a
// later migration adds is compared as well.
func TestOldestTenantMatchesNewTenant(t *testing.T) {
	const account, contact = "001000000000001AAA", "003000000000001AAA" // seedLegacy
	ctx := t.Context()
	databaseURL, db := migrationDB(t)
	seedLegacy(t, db)
	// The oldest layout has no identity tables.
	sqlDo(t, db, "DROP TABLE users,oauth_apps,oauth_app_jwt_users,oauth_requests,oauth_codes,oauth_refresh_tokens,oauth_access_tokens,oauth_jwt_ids")
	// Not Open: its test bootstrap would upgrade the catalog before migration 1.
	pool, e := pgxpool.New(ctx, databaseURL)
	if e != nil {
		t.Fatal(e)
	}
	e = migration.Up(ctx, pool)
	pool.Close()
	if e != nil {
		t.Fatal(e)
	}
	store, e := OpenOperator(ctx, databaseURL)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(store.Close)
	// serve completes older tenants before it takes requests. The new tenant
	// comes after it, so that provisioning alone has to complete that one.
	if e = store.BackfillSearch(ctx, io.Discard); e != nil {
		t.Fatal(e)
	}
	newTenant, _ := principals(t, store)

	old, want := comparableRows(t, store.pool, "first", account, contact), comparableRows(t, store.pool, newTenant.Tenant)
	if len(old["principals"]) != 0 || len(want["principals"]) != 1 {
		t.Fatalf("principals: %v, %v", old["principals"], want["principals"])
	}
	delete(want, "principals") // the new tenant's token; the old one gets its below
	for _, table := range []string{"sc_catalog.objects", "sc_catalog.fields", "sc_catalog.settings", "sc_setup.layouts", "sc_ui.list_views", "sc_setup.profiles",
		"sc_setup.permission_sets", "sc_setup.object_permissions", "sc_setup.field_permissions", "sc_sharing.object_settings", "sc_setup.opportunity_stages", "sc_setup.lead_statuses", "sc_setup.forecasting_types"} {
		if len(want[table]) == 0 {
			t.Errorf("%s: nothing to compare", table)
		}
	}
	for table := range old {
		if want[table] == nil {
			want[table] = []string{}
		}
	}
	for table, rows := range want {
		for _, row := range rows {
			if !slices.Contains(old[table], row) {
				t.Errorf("%s: only the new tenant has %s", table, row)
			}
		}
		for _, row := range old[table] {
			if !slices.Contains(rows, row) {
				t.Errorf("%s: only the old tenant has %s", table, row)
			}
		}
		if len(rows) != len(old[table]) || len(rows) > 0 && !slices.Equal(rows, old[table]) {
			t.Errorf("%s: %d rows in the old tenant, %d in the new, or a different number of equal ones", table, len(old[table]), len(rows))
		}
	}

	const oldToken = "token-oldest-first"
	if e = store.Provision(ctx, oldToken, Principal{Tenant: "first", User: "oldest", Role: "admin"}); e != nil {
		t.Fatal(e)
	}
	h := NewHandler(store, "")
	call := func(token, method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, apiBase+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	same := func(path string, status int) {
		t.Helper()
		if call(oldToken, "GET", path, "", status) != call("token-"+newTenant.Tenant, "GET", path, "", status) {
			t.Errorf("%s differs on upgrade", path)
		}
	}
	same("sobjects", http.StatusOK)
	rows, e := store.pool.Query(ctx, "SELECT api_name FROM sc_catalog.objects WHERE tenant_id='first' ORDER BY 1")
	if e != nil {
		t.Fatal(e)
	}
	objects, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil || len(objects) != len(old["sc_catalog.objects"]) {
		t.Fatal(len(objects), e)
	}
	for _, o := range objects {
		status := http.StatusOK
		if o == "AccountShare" || o == "ContactShare" || o == "OpportunityShare" {
			status = http.StatusNotFound // hidden while the default access is public; their rows are compared above
		}
		same("sobjects/"+o+"/describe", status)
	}

	query := func(q, want string) {
		t.Helper()
		if got := call(oldToken, "GET", "query?q="+url.QueryEscape(q), "", http.StatusOK); !strings.Contains(got, `"totalSize":1}`) || !strings.Contains(got, want) {
			t.Fatalf("%s: %s", q, got)
		}
	}
	query("SELECT Id,Name FROM Account", `"Id":"`+account+`"`)
	query("SELECT Id,Account.Name FROM Contact WHERE LastName='Contact'", `"Id":"`+contact+`"`)
	var created struct{ ID string }
	if e = json.Unmarshal([]byte(call(oldToken, "POST", "sobjects/Account", `{"Name":"After the upgrade"}`, http.StatusCreated)), &created); e != nil {
		t.Fatal(e)
	}
	call(oldToken, "PATCH", "sobjects/Account/"+created.ID, `{"Name":"Renamed"}`, http.StatusNoContent)
	query("SELECT Id FROM Account WHERE Name='Renamed'", `"Id":"`+created.ID+`"`)
	call(oldToken, "DELETE", "sobjects/Account/"+created.ID, "", http.StatusNoContent)
	call(oldToken, "GET", "sobjects/Account/"+created.ID, "", http.StatusNotFound)
	query("SELECT Id FROM Account", `"Id":"`+account+`"`)
}
