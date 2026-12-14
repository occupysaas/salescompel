package migration

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/migration/legacy"
)

// The layouts that migration 1 (adopt) accepts, written out as plain SQL: a
// fresh install runs legacy.Install, so building them with it would compare
// the same statements with themselves. The record lists them (Task 12).
const (
	oldBaseTables = `
CREATE TABLE platform_catalog(singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton), version integer NOT NULL, definition jsonb NOT NULL);
CREATE TABLE tenants(id text PRIMARY KEY);
CREATE TABLE principals(token_hash text PRIMARY KEY, tenant_id text NOT NULL REFERENCES tenants(id) ON DELETE CASCADE, user_id text NOT NULL,
 role text NOT NULL CHECK(role IN ('admin','restricted')));
CREATE TABLE accounts(tenant_id text NOT NULL REFERENCES tenants(id) ON DELETE CASCADE, id varchar(18) NOT NULL,
 name varchar(255) NOT NULL CHECK(length(trim(name))>0), compat_text varchar(255), compat_key varchar(255), PRIMARY KEY(tenant_id,id), UNIQUE(tenant_id,compat_key));
CREATE TABLE contacts(tenant_id text NOT NULL REFERENCES tenants(id) ON DELETE CASCADE, id varchar(18) NOT NULL, first_name varchar(255),
 last_name varchar(255) NOT NULL CHECK(length(trim(last_name))>0), account_id varchar(18), PRIMARY KEY(tenant_id,id),
 FOREIGN KEY(tenant_id,account_id) REFERENCES accounts(tenant_id,id));
CREATE INDEX contacts_parent ON contacts(tenant_id,account_id);`

	oldIdentityTables = `
CREATE TABLE users(id varchar(18) PRIMARY KEY, tenant_id text NOT NULL REFERENCES tenants(id) ON DELETE CASCADE, username text NOT NULL,
 username_canonical text NOT NULL UNIQUE, password_hash text NOT NULL, role text NOT NULL CHECK(role IN ('admin','restricted')),
 active boolean NOT NULL DEFAULT true, failed_attempts integer NOT NULL DEFAULT 0, locked_until timestamptz);
CREATE TABLE oauth_apps(client_id text PRIMARY KEY, tenant_id text NOT NULL REFERENCES tenants(id) ON DELETE CASCADE, name text NOT NULL,
 secret_hash text NOT NULL DEFAULT '', public boolean NOT NULL DEFAULT false, active boolean NOT NULL DEFAULT true, redirect_uris text[] NOT NULL,
 grants text[] NOT NULL, scopes text[] NOT NULL, jwt_cert_pem text NOT NULL DEFAULT '', run_as_user_id varchar(18) REFERENCES users(id));
CREATE TABLE oauth_app_jwt_users(client_id text NOT NULL REFERENCES oauth_apps(client_id) ON DELETE CASCADE,
 user_id varchar(18) NOT NULL REFERENCES users(id) ON DELETE CASCADE, PRIMARY KEY(client_id,user_id));
CREATE TABLE oauth_requests(request_hash text PRIMARY KEY, client_id text NOT NULL, redirect_uri text NOT NULL, scope text NOT NULL,
 state text NOT NULL DEFAULT '', code_challenge text NOT NULL DEFAULT '', cookie_hash text NOT NULL, expires_at timestamptz NOT NULL);
CREATE TABLE oauth_codes(code_hash text PRIMARY KEY, client_id text NOT NULL, user_id varchar(18) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 redirect_uri text NOT NULL, scope text NOT NULL, code_challenge text NOT NULL DEFAULT '', expires_at timestamptz NOT NULL, used boolean NOT NULL DEFAULT false);
CREATE TABLE oauth_refresh_tokens(token_hash text PRIMARY KEY, client_id text NOT NULL, user_id varchar(18) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 scope text NOT NULL, issued_at timestamptz NOT NULL, code_hash text REFERENCES oauth_codes(code_hash) ON DELETE CASCADE);
CREATE TABLE oauth_access_tokens(token_hash text PRIMARY KEY, client_id text NOT NULL, user_id varchar(18) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 scope text NOT NULL, issued_at timestamptz NOT NULL, expires_at timestamptz NOT NULL, refresh_token_hash text REFERENCES oauth_refresh_tokens(token_hash) ON DELETE CASCADE,
 code_hash text REFERENCES oauth_codes(code_hash) ON DELETE CASCADE);
CREATE TABLE oauth_jwt_ids(client_id text NOT NULL, jti text NOT NULL, expires_at timestamptz NOT NULL, PRIMARY KEY(client_id,jti));
CREATE INDEX oauth_access_user ON oauth_access_tokens(user_id);
CREATE INDEX oauth_refresh_user ON oauth_refresh_tokens(user_id);`

	oldAuthVersion = `ALTER TABLE users ADD COLUMN auth_version bigint NOT NULL DEFAULT 0;`

	// What catalog versions 2 and 3 changed in the tables of version 1.
	oldCatalog2 = `ALTER TABLE accounts ALTER COLUMN compat_text TYPE varchar(80), ALTER COLUMN compat_key TYPE varchar(80);`
	oldCatalog3 = `ALTER TABLE accounts ADD COLUMN compat_key_canonical text;
UPDATE accounts SET compat_key_canonical=lower(compat_key);
ALTER TABLE accounts ADD CONSTRAINT accounts_compat_key_pair CHECK((compat_key IS NULL)=(compat_key_canonical IS NULL)),
 ADD CONSTRAINT accounts_tenant_id_compat_key_canonical_key UNIQUE(tenant_id,compat_key_canonical), DROP CONSTRAINT accounts_tenant_id_compat_key_key;`

	oldTenantRows = `
INSERT INTO tenants VALUES('first'),('second');
INSERT INTO principals VALUES('hash-first','first','user-first','admin'),('hash-second','second','user-second','restricted');`
	oldRecordRows = `
INSERT INTO accounts(tenant_id,id,name,compat_text,compat_key) VALUES('first','001000000000001AAA','Retain','text','KEY'),('second','001000000000002AAA','Other',NULL,NULL);
INSERT INTO contacts VALUES('first','003000000000001AAA','Given','Contact','001000000000001AAA'),('second','003000000000002AAA',NULL,'Alone',NULL);`
	oldIdentityRows = `
INSERT INTO users(id,tenant_id,username,username_canonical,password_hash,role,failed_attempts,locked_until) VALUES
 ('005000000000001AAA','first','One@example.invalid','one@example.invalid','hash-one','admin',2,'2030-01-01'),
 ('005000000000002AAA','second','two@example.invalid','two@example.invalid','hash-two','restricted',0,NULL);
INSERT INTO oauth_apps(client_id,tenant_id,name,redirect_uris,grants,scopes,run_as_user_id) VALUES
 ('app-first','first','App','{https://example.invalid/cb}','{refresh_token}','{api}','005000000000001AAA'),('app-second','second','App','{}','{refresh_token}','{api}',NULL);
INSERT INTO oauth_app_jwt_users VALUES('app-first','005000000000001AAA');
INSERT INTO oauth_requests(request_hash,client_id,redirect_uri,scope,cookie_hash,expires_at) VALUES('request','app-first','https://example.invalid/cb','api','cookie','2030-01-01');
INSERT INTO oauth_codes(code_hash,client_id,user_id,redirect_uri,scope,expires_at,used) VALUES('code','app-first','005000000000001AAA','https://example.invalid/cb','api','2030-01-01',true);
INSERT INTO oauth_refresh_tokens VALUES('refresh','app-first','005000000000001AAA','api','2026-01-01','code');
INSERT INTO oauth_access_tokens VALUES('access','app-first','005000000000001AAA','api','2026-01-01','2030-01-01','refresh','code');
INSERT INTO oauth_jwt_ids VALUES('app-first','jti','2030-01-01');`
)

// allowedUpgradeDifferences are differences between an upgraded and a fresh
// database that are correct in both, each with its reason. An entry that
// matches nothing fails the test.
var allowedUpgradeDifferences = map[string]string{}

var (
	oldBaseOrder     = map[string]string{"tenants": "id", "principals": "token_hash", "accounts": "tenant_id,id", "contacts": "tenant_id,id"}
	oldIdentityOrder = map[string]string{"users": "id", "oauth_apps": "client_id", "oauth_app_jwt_users": "client_id,user_id", "oauth_requests": "request_hash",
		"oauth_codes": "code_hash", "oauth_refresh_tokens": "token_hash", "oauth_access_tokens": "token_hash", "oauth_jwt_ids": "client_id,jti"}
)

func TestOldestSchemaUpgradeMatchesFresh(t *testing.T) {
	ctx := context.Background()
	fresh := testPool(t)
	// The catalog document of versions 2 and 3, as the baseline writes it.
	tx, e := fresh.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	var current string
	if e = legacy.Install(ctx, tx); e == nil {
		e = tx.QueryRow(ctx, "SELECT definition::text FROM platform_catalog").Scan(&current)
	}
	if e != nil {
		t.Fatal(e)
	}
	if e = tx.Rollback(ctx); e != nil {
		t.Fatal(e)
	}
	first, e := os.ReadFile("legacy/catalog_v1.json")
	if e != nil {
		t.Fatal(e)
	}
	if e = Up(ctx, fresh); e != nil {
		t.Fatal(e)
	}
	want, wantCatalog := schemaFingerprint(ctx, t, fresh), catalogRow(ctx, t, fresh)
	used := map[string]bool{}

	catalogs := []struct {
		name, version, definition, sql string
	}{
		{"no catalog row", "", "", ""}, // accepted only without accounts and contacts
		{"catalog 1", "1", string(first), ""},
		{"catalog 2", "2", current, oldCatalog2},
		{"catalog 3", "3", current, oldCatalog2 + oldCatalog3},
	}
	identities := []struct{ name, sql, rows string }{
		{"no identity tables", "", ""},
		{"users without auth_version", oldIdentityTables, oldIdentityRows},
		{"identity tables", oldIdentityTables + oldAuthVersion, oldIdentityRows + "UPDATE users SET auth_version=7 WHERE tenant_id='first';"},
	}
	for _, c := range catalogs {
		for _, i := range identities {
			t.Run(c.name+", "+i.name, func(t *testing.T) {
				p := testPool(t)
				rows := oldTenantRows
				if c.version != "" {
					rows += oldRecordRows
				}
				if _, e := p.Exec(ctx, oldBaseTables+i.sql+rows+i.rows+c.sql); e != nil {
					t.Fatal(e)
				}
				if c.version != "" {
					if _, e := p.Exec(ctx, "INSERT INTO platform_catalog VALUES(true,$1::text::int,$2::text::jsonb)", c.version, c.definition); e != nil {
						t.Fatal(e)
					}
				}
				before := oldRows(ctx, t, p, i.sql != "")
				if e := Up(ctx, p); e != nil {
					t.Fatal(e)
				}
				for _, line := range fingerprintDiff(want, schemaFingerprint(ctx, t, p)) {
					if allowedUpgradeDifferences[line] == "" {
						t.Errorf("differs from a fresh install: %s", line)
					}
					used[line] = true
				}
				// Later migrations may add columns; every old value stays.
				if after := oldRows(ctx, t, p, i.sql != ""); !jsonSubset(t, before, after) {
					t.Errorf("rows changed:\n%s\n%s", before, after)
				}
				// Migration 1 replaces the catalog row and computes the canonical key.
				if got := catalogRow(ctx, t, p); got != wantCatalog {
					t.Errorf("catalog row %s, want %s", got, wantCatalog)
				}
				if c.version != "" {
					var canonical string
					if e := p.QueryRow(ctx, "SELECT compat_key_canonical FROM accounts WHERE compat_key='KEY'").Scan(&canonical); e != nil || canonical != "key" {
						t.Errorf("canonical key %q %v", canonical, e)
					}
				}
			})
		}
	}
	for line := range allowedUpgradeDifferences {
		if !used[line] {
			t.Errorf("allowed difference matches nothing: %s", line)
		}
	}
}

func catalogRow(ctx context.Context, t *testing.T, p *pgxpool.Pool) (row string) {
	t.Helper()
	if e := p.QueryRow(ctx, "SELECT to_jsonb(c)::text FROM platform_catalog c").Scan(&row); e != nil {
		t.Fatal(e)
	}
	return row
}

// Values that migration 1 cannot carry over stop the upgrade and stay as they are.
func TestOldestSchemaUpgradeRefusals(t *testing.T) {
	ctx := context.Background()
	first, e := os.ReadFile("legacy/catalog_v1.json")
	if e != nil {
		t.Fatal(e)
	}
	for _, c := range []struct{ name, sql, message string }{
		{"text over 80 characters", "UPDATE accounts SET compat_text=repeat('x',81) WHERE tenant_id='first'", "oversized"},
		{"key over 80 characters", "UPDATE accounts SET compat_key=repeat('x',81) WHERE tenant_id='first'", "oversized"},
		{"blank key", "UPDATE accounts SET compat_key='  ' WHERE tenant_id='first'", "blank or invalid"},
		{"colliding keys", "INSERT INTO accounts(tenant_id,id,name,compat_key) VALUES('first','001000000000003AAA','Same key','key')", "colliding"},
		{"records without a catalog row", "DELETE FROM platform_catalog", "catalog missing"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := testPool(t)
			if _, e := p.Exec(ctx, oldBaseTables+oldTenantRows+oldRecordRows); e != nil {
				t.Fatal(e)
			}
			if _, e := p.Exec(ctx, "INSERT INTO platform_catalog VALUES(true,1,$1::text::jsonb)", string(first)); e != nil {
				t.Fatal(e)
			}
			if _, e := p.Exec(ctx, c.sql); e != nil {
				t.Fatal(e)
			}
			before, layout := oldRows(ctx, t, p, false), oldLayout(ctx, t, p)
			if e := Up(ctx, p); e == nil || !strings.Contains(e.Error(), c.message) {
				t.Fatalf("upgrade: %v, want %q", e, c.message)
			}
			if after := oldRows(ctx, t, p, false); after != before {
				t.Errorf("rows changed:\n%s\n%s", before, after)
			}
			if after := oldLayout(ctx, t, p); after != layout {
				t.Errorf("layout changed:\n%s\n%s", layout, after)
			}
		})
	}
}

// oldLayout lists every column outside the system schemas and the catalog row,
// so a migration schema that a refused upgrade left behind shows as well.
func oldLayout(ctx context.Context, t *testing.T, p *pgxpool.Pool) (layout string) {
	t.Helper()
	if e := p.QueryRow(ctx, `SELECT (SELECT string_agg(concat_ws(' ',n.nspname,c.relname,a.attname,format_type(a.atttypid,a.atttypmod)),E'\n' ORDER BY n.nspname,c.relname,a.attnum)
	 FROM pg_attribute a JOIN pg_class c ON c.oid=a.attrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE c.relkind='r' AND a.attnum>0 AND `+userSchemas+`)
	 ||E'\n'||coalesce((SELECT to_jsonb(p)::text FROM platform_catalog p),'no catalog row')`).Scan(&layout); e != nil {
		t.Fatal(e)
	}
	return layout
}

// oldRows returns the rows of the old tables, one JSON array a line.
func oldRows(ctx context.Context, t *testing.T, p *pgxpool.Pool, identity bool) string {
	t.Helper()
	order := map[string]string{}
	for k, v := range oldBaseOrder {
		order[k] = v
	}
	if identity {
		for k, v := range oldIdentityOrder {
			order[k] = v
		}
	}
	tables := make([]string, 0, len(order))
	for k := range order {
		tables = append(tables, k)
	}
	slices.Sort(tables)
	var out []string
	for _, table := range tables {
		var raw string
		if e := p.QueryRow(ctx, "SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY "+order[table]+"),'[]')::text FROM "+table+" t").Scan(&raw); e != nil {
			t.Fatal(e)
		}
		out = append(out, raw)
	}
	return strings.Join(out, "\n")
}

// The comparison names what differs, for each kind of object that guards data.
func TestSchemaFingerprintNamesDifferences(t *testing.T) {
	ctx := context.Background()
	p := testPool(t)
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	want := schemaFingerprint(ctx, t, p)
	if d := fingerprintDiff(want, schemaFingerprint(ctx, t, p)); len(d) != 0 {
		t.Fatalf("same database: %v", d)
	}
	for _, c := range []struct{ sql, name string }{
		{"DROP INDEX contacts_parent", "index CREATE INDEX contacts_parent"},
		{"ALTER TABLE accounts NO FORCE ROW LEVEL SECURITY", "relation accounts"},
		{"GRANT SELECT ON tenants TO PUBLIC", "relation tenants"},
		{"ALTER POLICY tenant_isolation ON accounts USING(true)", "policy accounts"},
		{"REVOKE ALL ON tenants FROM PUBLIC, salescompel_owner, salescompel_records, salescompel_identity", "relation tenants"},
		{"GRANT SELECT(name) ON accounts TO PUBLIC", "column accounts.name"},
		{"GRANT EXECUTE ON FUNCTION sc_setup.create_identity(varchar,text,text) TO PUBLIC", "function sc_setup.create_identity"},
		{"ALTER FUNCTION sc_setup.create_identity(varchar,text,text) SECURITY INVOKER", "function sc_setup.create_identity"},
		{"ALTER TABLE accounts DROP CONSTRAINT accounts_compat_key_pair", "constraint accounts"},
		{"ALTER VIEW sc_setup.organization RESET (security_invoker)", "relation sc_setup.organization"},
		{"ALTER TABLE contacts ALTER COLUMN last_name DROP NOT NULL", "column contacts.last_name"},
		{"ALTER TABLE contacts ADD COLUMN extra text", "column contacts.extra"},
		{"UPDATE sc_control.schema_migrations SET checksum='other' WHERE version=2", "migration {"},
	} {
		tx, e := p.Begin(ctx)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = tx.Exec(ctx, c.sql); e != nil {
			t.Fatal(c.sql, e)
		}
		if e = tx.Commit(ctx); e != nil {
			t.Fatal(e)
		}
		got := schemaFingerprint(ctx, t, p)
		d := fingerprintDiff(want, got)
		if !slices.ContainsFunc(d, func(line string) bool { return strings.HasPrefix(line[2:], c.name) }) {
			t.Errorf("%s: %v", c.sql, d)
		}
		want = got
	}
}
