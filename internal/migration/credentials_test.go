package migration

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/metadeploy"
)

// credentialTables are the Plan 104 tables; the last one holds the secrets.
var credentialTables = []string{"external_credentials", "external_credential_parameters", "external_credential_principals",
	"external_credential_principal_access", "named_credentials", "named_credential_headers", "credential_secrets"}

// identityPool connects as the identity login to the test's own database.
func identityPool(t *testing.T, admin *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_IDENTITY_URL")
	if url == "" {
		t.Fatal("TEST_IDENTITY_URL required")
	}
	cfg, e := pgxpool.ParseConfig(url)
	if e != nil {
		t.Fatal(e)
	}
	cfg.ConnConfig.Database = admin.Config().ConnConfig.Database
	p, e := pgxpool.NewWithConfig(context.Background(), cfg)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(p.Close)
	return p
}

// execIn runs one statement in a transaction scoped to tenant.
func execIn(p *pgxpool.Pool, tenant, sql string, args ...any) error {
	return inTenant(p, tenant, func(tx pgx.Tx) error {
		_, e := tx.Exec(context.Background(), sql, args...)
		return e
	})
}

// TestCredentialsUpgrade: a tenant from before the migration and one seeded
// after it both have the credential tables, empty, under the same rules (Plan 104).
func TestCredentialsUpgrade(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	at := slices.IndexFunc(manifest(), func(c change) bool { return c.entry.Name == "credentials" })
	if at < 0 {
		t.Fatal("no credentials migration in the manifest")
	}
	if err := up(ctx, p, manifest()[:1]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('upgraded')")
	if err := up(ctx, p, manifest()[:at]); err != nil {
		t.Fatal(err)
	}
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	seedTenant(t, p, "fresh")
	// The conversion of rows stored before Plan 104 runs on the upgraded
	// database; with nothing stored both tenants stay empty and equal.
	if err := metadeploy.ConvertStoredCredentials(ctx, p, nil, t.Logf); err != nil {
		t.Fatal(err)
	}
	for _, table := range credentialTables {
		var exists bool
		if e := p.QueryRow(ctx, "SELECT to_regclass('sc_setup.'||$1) IS NOT NULL", table).Scan(&exists); e != nil || !exists {
			t.Fatalf("sc_setup.%s missing: %v", table, e)
		}
		for _, tenant := range []string{"upgraded", "fresh"} {
			var n int
			if e := inTenant(p, tenant, func(tx pgx.Tx) error {
				return tx.QueryRow(ctx, "SELECT count(*) FROM sc_setup."+table+" WHERE tenant_id=$1", tenant).Scan(&n)
			}); e != nil || n != 0 {
				t.Errorf("%s in %s: %d rows, %v", table, tenant, n, e)
			}
		}
		var rls, force, records, identity bool
		var policies, isolation int
		var owner string
		if e := p.QueryRow(ctx, `SELECT c.relrowsecurity,c.relforcerowsecurity,
			(SELECT count(*) FROM pg_policy WHERE polrelid=c.oid),
			(SELECT count(*) FROM pg_policy WHERE polrelid=c.oid AND polname='tenant_isolation'),
			pg_get_userbyid(c.relowner),
			has_table_privilege('salescompel_records',c.oid,'SELECT'),
			has_table_privilege('salescompel_identity',c.oid,'SELECT')
			FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='sc_setup' AND c.relname=$1`, table).Scan(&rls, &force, &policies, &isolation, &owner, &records, &identity); e != nil {
			t.Fatal(e)
		}
		secrets := table == "credential_secrets"
		if !rls || !force || policies != 1 || isolation != 1 || owner != "salescompel_owner" || records == secrets || identity != secrets {
			t.Errorf("sc_setup.%s rls=%v force=%v policies=%d isolation=%d owner=%s records=%v identity=%v", table, rls, force, policies, isolation, owner, records, identity)
		}
	}
	// A Named Credential the upgraded tenant stored before the plan is taken
	// into the tables, and its stored row goes.
	stored := `<?xml version="1.0" encoding="UTF-8"?><NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Leg</label>` +
		`<endpoint>https://legacy.example.com</endpoint><principalType>NamedUser</principalType><protocol>Password</protocol><username>svc</username></NamedCredential>`
	if e := execIn(p, "upgraded", `INSERT INTO sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by)
		VALUES('upgraded','NamedCredential','Leg','namedCredentials/Leg.namedCredential',$1,'x','fixture')`, []byte(stored)); e != nil {
		t.Fatal(e)
	}
	if err := metadeploy.ConvertStoredCredentials(ctx, p, nil, t.Logf); err != nil {
		t.Fatal(err)
	}
	var named, components int
	if e := inTenant(p, "upgraded", func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM sc_setup.named_credentials WHERE tenant_id='upgraded' AND name='Leg' AND kind='Legacy'),
			(SELECT count(*) FROM sc_setup.metadata_components WHERE tenant_id='upgraded' AND type='NamedCredential')`).Scan(&named, &components)
	}); e != nil || named != 1 || components != 0 {
		t.Fatalf("after the conversion: %d named credentials, %d stored components, %v", named, components, e)
	}
}

// TestSecretOwnerCheck: a secret has exactly one owner, in its own tenant,
// and one value per owner and name.
func TestSecretOwnerCheck(t *testing.T) {
	p := testPool(t)
	ctx := context.Background()
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	seedTenant(t, p, "t1")
	seedTenant(t, p, "t2")
	for i, tenant := range []string{"t1", "t2"} {
		n := string(rune('1' + i))
		if e := execIn(p, tenant, "INSERT INTO sc_setup.external_credentials(id,tenant_id,name,label,protocol) VALUES($1,$2,'Ext','Ext','Basic')", "0pt00000000000"+n+"AAA", tenant); e != nil {
			t.Fatal(e)
		}
		if e := execIn(p, tenant, "INSERT INTO sc_setup.external_credential_principals(id,tenant_id,credential_id,name,sequence_number) VALUES($1,$2,$3,'P',1)", "0pq00000000000"+n+"AAA", tenant, "0pt00000000000"+n+"AAA"); e != nil {
			t.Fatal(e)
		}
	}
	if e := execIn(p, "t1", "INSERT INTO sc_setup.named_credentials(id,tenant_id,name,label,kind) VALUES('0XA000000000001AAA','t1','L','L','Legacy')"); e != nil {
		t.Fatal(e)
	}
	nonce, sealed := make([]byte, 12), make([]byte, 16)
	insert := "INSERT INTO sc_setup.credential_secrets(id,tenant_id,named_credential_id,principal_id,name,key_id,nonce,ciphertext) VALUES($1,'t1',$2,$3,$4,$5,$6,$7)"
	for _, c := range []struct {
		what              string
		named, principal  any
		name, key         string
		nonce, ciphertext []byte
		want              string
	}{
		{"no owner", nil, nil, "Password", "k1", nonce, sealed, "23514"},
		{"two owners", "0XA000000000001AAA", "0pq000000000001AAA", "Password", "k1", nonce, sealed, "23514"},
		{"another tenant's principal", nil, "0pq000000000002AAA", "Password", "k1", nonce, sealed, "23503"},
		{"short nonce", nil, "0pq000000000001AAA", "Password", "k1", make([]byte, 11), sealed, "23514"},
		{"short ciphertext", nil, "0pq000000000001AAA", "Password", "k1", nonce, make([]byte, 15), "23514"},
		{"empty key id", nil, "0pq000000000001AAA", "Password", "", nonce, sealed, "23514"},
	} {
		if e := execIn(p, "t1", insert, "0sc000000000009AAA", c.named, c.principal, c.name, c.key, c.nonce, c.ciphertext); sqlState(e) != c.want {
			t.Errorf("%s: %v, want %s", c.what, e, c.want)
		}
	}
	// The identity login writes a valid secret; the foreign key check runs as
	// the table owner, so it needs no grant on the principals.
	if e := execIn(identityPool(t, p), "t1", insert, "0sc000000000001AAA", nil, "0pq000000000001AAA", "Password", "k1", nonce, sealed); e != nil {
		t.Fatal(e)
	}
	if e := execIn(p, "t1", insert, "0sc000000000002AAA", nil, "0pq000000000001AAA", "PASSWORD", "k1", nonce, sealed); sqlState(e) != "23505" {
		t.Fatalf("same name in another case: %v", e)
	}
}

// TestCredentialCascades: a Named Credential keeps its External Credential;
// deleting an External Credential removes its principals and their secrets.
func TestCredentialCascades(t *testing.T) {
	p := testPool(t)
	ctx := context.Background()
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	seedTenant(t, p, "t1")
	for _, s := range []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO sc_setup.external_credentials(id,tenant_id,name,label,protocol) VALUES('0pt000000000001AAA','t1','Ext','Ext','Basic')", nil},
		{"INSERT INTO sc_setup.external_credential_principals(id,tenant_id,credential_id,name,sequence_number) VALUES('0pq000000000001AAA','t1','0pt000000000001AAA','P',1)", nil},
		{"INSERT INTO sc_setup.credential_secrets(id,tenant_id,principal_id,name,key_id,nonce,ciphertext) VALUES('0sc000000000001AAA','t1','0pq000000000001AAA','Password','k1',$1,$2)", []any{make([]byte, 12), make([]byte, 16)}},
		{"INSERT INTO sc_setup.named_credentials(id,tenant_id,name,label,kind,url,external_credential_id) VALUES('0XA000000000001AAA','t1','N','N','SecuredEndpoint','https://example.com','0pt000000000001AAA')", nil},
	} {
		if e := execIn(p, "t1", s.sql, s.args...); e != nil {
			t.Fatalf("%s: %v", s.sql, e)
		}
	}
	if e := execIn(p, "t1", "DELETE FROM sc_setup.external_credentials WHERE id='0pt000000000001AAA'"); sqlState(e) != "23503" {
		t.Fatalf("external credential deleted under a named credential: %v", e)
	}
	if e := execIn(p, "t1", "DELETE FROM sc_setup.named_credentials WHERE id='0XA000000000001AAA'"); e != nil {
		t.Fatal(e)
	}
	if e := execIn(p, "t1", "DELETE FROM sc_setup.external_credentials WHERE id='0pt000000000001AAA'"); e != nil {
		t.Fatal(e)
	}
	for _, table := range []string{"external_credential_principals", "credential_secrets"} {
		var n int
		if e := inTenant(p, "t1", func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM sc_setup."+table+" WHERE tenant_id='t1'").Scan(&n)
		}); e != nil || n != 0 {
			t.Errorf("%s after the delete: %d rows, %v", table, n, e)
		}
	}
	if e := execIn(p, "t1", "INSERT INTO sc_setup.external_credentials(id,tenant_id,name,label,protocol) VALUES('0pt000000000003AAA','t1','Ext2','Ext2','Custom')"); e != nil {
		t.Fatal(e)
	}
	for what, sql := range map[string]string{
		"legacy with an external credential": "INSERT INTO sc_setup.named_credentials(id,tenant_id,name,label,kind,external_credential_id) VALUES('0XA000000000002AAA','t1','L','L','Legacy','0pt000000000003AAA')",
		"current with a username":            "INSERT INTO sc_setup.named_credentials(id,tenant_id,name,label,kind,username) VALUES('0XA000000000002AAA','t1','S','S','SecuredEndpoint','u')",
		"unknown callout status":             "INSERT INTO sc_setup.named_credentials(id,tenant_id,name,label,kind,callout_status) VALUES('0XA000000000002AAA','t1','S','S','SecuredEndpoint','Off')",
		"namespaces not an object":           "INSERT INTO sc_setup.named_credentials(id,tenant_id,name,label,kind,namespaces) VALUES('0XA000000000002AAA','t1','S','S','SecuredEndpoint','[]')",
		"unsupported protocol":               "INSERT INTO sc_setup.external_credentials(id,tenant_id,name,label,protocol) VALUES('0pt000000000004AAA','t1','Aws','Aws','AwsSv4')",
		"short id":                           "INSERT INTO sc_setup.external_credentials(id,tenant_id,name,label,protocol) VALUES('0pt4','t1','Short','Short','Basic')",
		"legacy per-user principal":          "INSERT INTO sc_setup.named_credentials(id,tenant_id,name,label,kind,principal_type) VALUES('0XA000000000002AAA','t1','L','L','Legacy','PerUser')",
		"legacy OAuth protocol":              "INSERT INTO sc_setup.named_credentials(id,tenant_id,name,label,kind,protocol) VALUES('0XA000000000002AAA','t1','L','L','Legacy','Oauth')",
	} {
		if e := execIn(p, "t1", sql); sqlState(e) != "23514" {
			t.Errorf("%s: %v", what, e)
		}
	}
	// The accepted legacy kinds.
	if e := execIn(p, "t1", "INSERT INTO sc_setup.named_credentials(id,tenant_id,name,label,kind,principal_type,protocol,username) VALUES('0XA000000000002AAA','t1','L','L','Legacy','NamedUser','Password','u')"); e != nil {
		t.Fatalf("legacy named user with a password: %v", e)
	}
	// A parameter name is unique per credential and type, in any case.
	if e := execIn(p, "t1", "INSERT INTO sc_setup.external_credential_parameters(tenant_id,credential_id,type,name,value) VALUES('t1','0pt000000000003AAA','AuthHeader','X-Key','v')"); e != nil {
		t.Fatal(e)
	}
	if e := execIn(p, "t1", "INSERT INTO sc_setup.external_credential_parameters(tenant_id,credential_id,type,name,value) VALUES('t1','0pt000000000003AAA','AuthHeader','x-key','w')"); sqlState(e) != "23505" {
		t.Errorf("a header name in other case: %v", e)
	}
	if e := execIn(p, "t1", "INSERT INTO sc_setup.external_credential_parameters(tenant_id,credential_id,type,name,value) VALUES('t1','0pt000000000003AAA','AuthParameter','x-key','w')"); e != nil {
		t.Errorf("the same name under another type: %v", e)
	}
}
