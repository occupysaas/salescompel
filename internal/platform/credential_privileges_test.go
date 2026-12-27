package platform

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Plan 104 credential rows. Primary keys include the tenant, and every test
// provisions its own tenants, so fixed ids don't collide.
const (
	credExternalID  = "0pt000000000001AAA"
	credPrincipalID = "0pq000000000001AAA"
	credNamedID     = "0XA000000000001AAA"
	credSecretID    = "0sc000000000001AAA"
)

// credentialPartTables are the six credential tables of the records login.
var credentialPartTables = []string{"external_credentials", "external_credential_parameters", "external_credential_principals",
	"external_credential_principal_access", "named_credentials", "named_credential_headers"}

// scopedTx runs fn on p in a transaction scoped to tenant and commits it.
func scopedTx(p *pgxpool.Pool, tenant string, fn func(pgx.Tx) error) error {
	ctx := context.Background()
	return pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); e != nil {
			return e
		}
		return fn(tx)
	})
}

// scopedExec runs one statement on p in a transaction scoped to tenant.
func scopedExec(p *pgxpool.Pool, tenant, sql string, args ...any) error {
	return scopedTx(p, tenant, func(tx pgx.Tx) error {
		_, e := tx.Exec(context.Background(), sql, args...)
		return e
	})
}

// scopedCount counts the rows of query on p in tenant's scope.
func scopedCount(t *testing.T, p *pgxpool.Pool, tenant, query string, args ...any) int {
	t.Helper()
	var n int
	if e := scopedTx(p, tenant, func(tx pgx.Tx) error { return tx.QueryRow(context.Background(), query, args...).Scan(&n) }); e != nil {
		t.Fatalf("%s: %v", query, e)
	}
	return n
}

// ownerIn runs one statement as the owner in tenant's scope.
func ownerIn(t *testing.T, s *Store, tenant, sql string, args ...any) {
	t.Helper()
	if e := scopedExec(s.pool, tenant, sql, args...); e != nil {
		t.Fatalf("%s: %v", sql, e)
	}
}

func pgCode(e error) string {
	var pgErr *pgconn.PgError
	if errors.As(e, &pgErr) {
		return pgErr.Code
	}
	return ""
}

// seedCredentials writes one row of each credential table for tenant; the
// secret belongs to the principal.
func seedCredentials(t *testing.T, s *Store, tenant string) {
	t.Helper()
	var set string
	if e := scopedTx(s.pool, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT id FROM sc_setup.permission_sets WHERE tenant_id=$1 ORDER BY id LIMIT 1", tenant).Scan(&set)
	}); e != nil {
		t.Fatal(e)
	}
	ownerIn(t, s, tenant, "INSERT INTO sc_setup.external_credentials(id,tenant_id,name,label,protocol) VALUES($1,$2,'Ext','Ext','Basic')", credExternalID, tenant)
	ownerIn(t, s, tenant, "INSERT INTO sc_setup.external_credential_parameters(tenant_id,credential_id,type,name,value) VALUES($1,$2,'AuthParameter','Scope','read')", tenant, credExternalID)
	ownerIn(t, s, tenant, "INSERT INTO sc_setup.external_credential_principals(id,tenant_id,credential_id,name,sequence_number) VALUES($1,$2,$3,'P',1)", credPrincipalID, tenant, credExternalID)
	ownerIn(t, s, tenant, "INSERT INTO sc_setup.external_credential_principal_access(tenant_id,principal_id,permission_set_id) VALUES($1,$2,$3)", tenant, credPrincipalID, set)
	ownerIn(t, s, tenant, "INSERT INTO sc_setup.named_credentials(id,tenant_id,name,label,kind,url,external_credential_id) VALUES($1,$2,'Named','Named','SecuredEndpoint','https://example.com',$3)", credNamedID, tenant, credExternalID)
	ownerIn(t, s, tenant, "INSERT INTO sc_setup.named_credential_headers(tenant_id,credential_id,name,value,sequence_number) VALUES($1,$2,'X-Test','value',1)", tenant, credNamedID)
	ownerIn(t, s, tenant, "INSERT INTO sc_setup.credential_secrets(id,tenant_id,principal_id,name,key_id,nonce,ciphertext) VALUES($1,$2,$3,'Password','k1',$4,$5)", credSecretID, tenant, credPrincipalID, make([]byte, 12), make([]byte, 16))
}

func loginPool(t *testing.T, dsn string) *pgxpool.Pool {
	t.Helper()
	p, e := pgxpool.New(context.Background(), dsn)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(p.Close)
	return p
}

// TestCredentialIsolation: no tenant reads or writes another's credentials,
// on the records login and, for the secrets, on the identity login (Plan 104).
func TestCredentialIsolation(t *testing.T) {
	s := testStore(t)
	a, b := principals(t, s)
	seedCredentials(t, s, a.Tenant)
	urls := limitedURLs(t)
	records, identity := loginPool(t, urls[0]), loginPool(t, urls[1])
	for _, table := range credentialPartTables {
		q := "SELECT count(*) FROM sc_setup." + table
		if n := scopedCount(t, records, b.Tenant, q+" WHERE tenant_id=$1", a.Tenant); n != 0 {
			t.Errorf("%s: tenant b reads %d rows of tenant a", table, n)
		}
		if n := scopedCount(t, records, b.Tenant, q); n != 0 {
			t.Errorf("%s: tenant b reads %d rows", table, n)
		}
		if n := scopedCount(t, records, a.Tenant, q); n != 1 {
			t.Errorf("%s: tenant a reads %d rows, want 1", table, n)
		}
	}
	// The policy's WITH CHECK refuses each row before its foreign keys are read.
	for table, insert := range map[string]string{
		"external_credentials":                 "INSERT INTO sc_setup.external_credentials(id,tenant_id,name,label,protocol) VALUES('0pt000000000002AAA',$1,'X','X','Basic')",
		"external_credential_parameters":       "INSERT INTO sc_setup.external_credential_parameters(tenant_id,credential_id,type,name,value) VALUES($1,'" + credExternalID + "','AuthParameter','Other','v')",
		"external_credential_principals":       "INSERT INTO sc_setup.external_credential_principals(id,tenant_id,credential_id,name,sequence_number) VALUES('0pq000000000002AAA',$1,'" + credExternalID + "','Other',2)",
		"external_credential_principal_access": "INSERT INTO sc_setup.external_credential_principal_access(tenant_id,principal_id,permission_set_id) VALUES($1,'" + credPrincipalID + "','0PS000000000002AAA')",
		"named_credentials":                    "INSERT INTO sc_setup.named_credentials(id,tenant_id,name,label,kind) VALUES('0XA000000000002AAA',$1,'Other','Other','Legacy')",
		"named_credential_headers":             "INSERT INTO sc_setup.named_credential_headers(tenant_id,credential_id,name,value,sequence_number) VALUES($1,'" + credNamedID + "','X-Other','v',2)",
	} {
		if e := scopedExec(records, b.Tenant, insert, a.Tenant); pgCode(e) != "42501" {
			t.Errorf("%s: records login wrote a row for another tenant: %v", table, e)
		}
	}
	if len(credentialPartTables) != 6 {
		t.Fatalf("credentialPartTables has %d tables; give each an insert above", len(credentialPartTables))
	}
	secrets := "SELECT count(*) FROM sc_setup.credential_secrets"
	// Without a tenant set, neither login sees a row.
	unscoped := func(p *pgxpool.Pool, query string) int {
		t.Helper()
		var n int
		if e := p.QueryRow(context.Background(), query).Scan(&n); e != nil {
			t.Fatalf("%s: %v", query, e)
		}
		return n
	}
	for _, table := range credentialPartTables {
		if n := unscoped(records, "SELECT count(*) FROM sc_setup."+table); n != 0 {
			t.Errorf("%s: records login without a tenant reads %d rows", table, n)
		}
	}
	if n := unscoped(identity, secrets); n != 0 {
		t.Errorf("identity login without a tenant reads %d secrets", n)
	}
	if n := scopedCount(t, identity, b.Tenant, secrets); n != 0 {
		t.Errorf("identity login in tenant b reads %d secrets", n)
	}
	if n := scopedCount(t, identity, b.Tenant, secrets+" WHERE tenant_id=$1", a.Tenant); n != 0 {
		t.Errorf("identity login in tenant b reads %d secrets of tenant a", n)
	}
	if n := scopedCount(t, identity, a.Tenant, secrets); n != 1 {
		t.Errorf("identity login in tenant a reads %d secrets, want 1", n)
	}
	if e := scopedExec(identity, b.Tenant, "INSERT INTO sc_setup.credential_secrets(id,tenant_id,principal_id,name,key_id,nonce,ciphertext) VALUES('0sc000000000002AAA',$1,$2,'Other','k1',$3,$4)",
		a.Tenant, credPrincipalID, make([]byte, 12), make([]byte, 16)); pgCode(e) != "42501" {
		t.Errorf("identity login wrote a secret for another tenant: %v", e)
	}
}

// TestCredentialSecretPrivileges: only the identity login reaches the
// secrets, a records-login delete of their owner still removes them, and the
// runtime refuses any other grant or a weaker policy on them (Plan 104).
func TestCredentialSecretPrivileges(t *testing.T) {
	owner := testStore(t)
	a, _ := principals(t, owner)
	seedCredentials(t, owner, a.Tenant)
	urls := limitedURLs(t)
	ctx := context.Background()
	records, identity := loginPool(t, urls[0]), loginPool(t, urls[1])
	selectSecrets := func() error {
		return scopedTx(records, a.Tenant, func(tx pgx.Tx) error {
			var n int
			return tx.QueryRow(ctx, "SELECT count(*) FROM sc_setup.credential_secrets").Scan(&n)
		})
	}
	if e := selectSecrets(); pgCode(e) != "42501" {
		t.Fatalf("records login selected credential secrets: %v", e)
	}
	if e := scopedExec(records, a.Tenant, "DELETE FROM sc_setup.external_credential_principals WHERE id=$1", credPrincipalID); e != nil {
		t.Fatalf("records login could not delete a principal: %v", e)
	}
	if n := scopedCount(t, owner.pool, a.Tenant, "SELECT count(*) FROM sc_setup.credential_secrets WHERE tenant_id=$1", a.Tenant); n != 0 {
		t.Fatalf("the principal's secret outlived it: %d rows", n)
	}
	if e := selectSecrets(); pgCode(e) != "42501" {
		t.Fatalf("records login selected credential secrets after the delete: %v", e)
	}
	if e := scopedTx(identity, a.Tenant, func(tx pgx.Tx) error {
		var n int
		return tx.QueryRow(ctx, "SELECT count(*) FROM sc_setup.named_credentials").Scan(&n)
	}); pgCode(e) != "42501" {
		t.Fatalf("identity login selected named credentials: %v", e)
	}

	groups := []string{"salescompel_records", "salescompel_identity"}
	var logins []string
	for _, dsn := range urls {
		cfg, e := pgxpool.ParseConfig(dsn)
		if e != nil {
			t.Fatal(e)
		}
		logins = append(logins, pgx.Identifier{cfg.ConnConfig.User}.Sanitize())
	}
	refused := func(i int) bool {
		t.Helper()
		p, e := checkedPool(ctx, urls[i], groups[i])
		if e == nil {
			p.Close()
			return false
		}
		if e.Error() != "unsafe runtime database privileges" {
			t.Fatal(e)
		}
		return true
	}
	const secretsTable = "sc_setup.credential_secrets"
	const isolation = "(tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))"
	type change struct {
		do, undo string
		refused  [2]bool // the records login, the identity login
	}
	changes := []change{
		{"GRANT SELECT ON " + secretsTable + " TO " + logins[0], "REVOKE SELECT ON " + secretsTable + " FROM " + logins[0], [2]bool{true, false}},
		{"GRANT SELECT(name) ON " + secretsTable + " TO " + logins[0], "REVOKE SELECT(name) ON " + secretsTable + " FROM " + logins[0], [2]bool{true, false}},
		{"GRANT TRUNCATE ON " + secretsTable + " TO " + logins[1], "REVOKE TRUNCATE ON " + secretsTable + " FROM " + logins[1], [2]bool{false, true}},
		{"GRANT REFERENCES ON " + secretsTable + " TO " + logins[1], "REVOKE REFERENCES ON " + secretsTable + " FROM " + logins[1], [2]bool{false, true}},
		{"ALTER TABLE " + secretsTable + " NO FORCE ROW LEVEL SECURITY", "ALTER TABLE " + secretsTable + " FORCE ROW LEVEL SECURITY", [2]bool{true, true}},
		{"ALTER TABLE " + secretsTable + " DISABLE ROW LEVEL SECURITY", "ALTER TABLE " + secretsTable + " ENABLE ROW LEVEL SECURITY", [2]bool{true, true}},
		{"ALTER POLICY tenant_isolation ON " + secretsTable + " USING(true)", "ALTER POLICY tenant_isolation ON " + secretsTable + " USING" + isolation + " WITH CHECK" + isolation, [2]bool{true, true}},
		// The RLS rule of runtimeTablesSafe holds for both groups.
		{"ALTER TABLE sc_setup.named_credentials NO FORCE ROW LEVEL SECURITY", "ALTER TABLE sc_setup.named_credentials FORCE ROW LEVEL SECURITY", [2]bool{true, true}},
	}
	// The identity login may hold no grant on any other credential table.
	for _, table := range credentialPartTables {
		changes = append(changes, change{"GRANT SELECT ON sc_setup." + table + " TO " + logins[1], "REVOKE SELECT ON sc_setup." + table + " FROM " + logins[1], [2]bool{false, true}})
	}
	for _, c := range changes {
		t.Run(c.do, func(t *testing.T) {
			if _, e := owner.pool.Exec(ctx, c.do); e != nil {
				t.Fatal(e)
			}
			defer func() {
				if _, e := owner.pool.Exec(ctx, c.undo); e != nil {
					t.Errorf("%s: %v", c.undo, e)
				}
			}()
			if got := [2]bool{refused(0), refused(1)}; got != c.refused {
				t.Errorf("records and identity refused: %v, want %v", got, c.refused)
			}
		})
	}
	if refused(0) || refused(1) {
		t.Fatal("the migrated grants are refused")
	}
}

// TestIdentityWithinScopes: the identity helper sets the tenant, and a store
// without an identity login refuses rather than use the records login.
func TestIdentityWithinScopes(t *testing.T) {
	owner := testStore(t)
	a, b := principals(t, owner)
	seedCredentials(t, owner, a.Tenant)
	urls := limitedURLs(t)
	ctx := context.Background()
	runtime, e := OpenRuntime(ctx, StoreConfig{urls[0], urls[1]})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(runtime.Close)
	count := func(s *Store, tenant string) (int, string, bool, error) {
		var n int
		var scope string
		called := false
		e := s.identityWithin(ctx, tenant, func(tx pgx.Tx) error {
			called = true
			if e := tx.QueryRow(ctx, "SELECT count(*) FROM sc_setup.credential_secrets").Scan(&n); e != nil {
				return e
			}
			return tx.QueryRow(ctx, "SELECT current_setting('salescompel.tenant_id')").Scan(&scope)
		})
		return n, scope, called, e
	}
	if n, scope, _, e := count(runtime, a.Tenant); e != nil || n != 1 || scope != a.Tenant {
		t.Fatalf("tenant a: %d secrets in scope %q, %v", n, scope, e)
	}
	if n, scope, _, e := count(runtime, b.Tenant); e != nil || n != 0 || scope != b.Tenant {
		t.Fatalf("tenant b: %d secrets in scope %q, %v", n, scope, e)
	}
	if _, _, called, e := count(runtime, ""); e == nil || called {
		t.Fatalf("no tenant: called=%v, %v", called, e)
	}
	// The bulk worker's store holds the records login alone and never falls
	// back to it.
	recordsOnly, e := OpenBulkWorker(ctx, urls[0], 1)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(recordsOnly.Close)
	if _, _, called, e := count(recordsOnly, a.Tenant); !errors.Is(e, errNoIdentityPool) || called {
		t.Fatalf("store without an identity login: called=%v, %v", called, e)
	}
	// The scheduler worker holds an identity login (D105-11), scoped by
	// tenant as the runtime's is.
	scheduler, e := OpenSchedulerWorker(ctx, urls[0], urls[1], 1)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(scheduler.Close)
	if n, scope, _, e := count(scheduler, a.Tenant); e != nil || n != 1 || scope != a.Tenant {
		t.Fatalf("scheduler, tenant a: %d secrets in scope %q, %v", n, scope, e)
	}
	if n, scope, _, e := count(scheduler, b.Tenant); e != nil || n != 0 || scope != b.Tenant {
		t.Fatalf("scheduler, tenant b: %d secrets in scope %q, %v", n, scope, e)
	}
	if _, _, called, e := count(scheduler, ""); e == nil || called {
		t.Fatalf("scheduler, no tenant: called=%v, %v", called, e)
	}
}
