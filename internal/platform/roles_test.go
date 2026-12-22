package platform

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/url"
	"os"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"testing"
	"time"
)

func TestRuntimeRoleRejectsOwner(t *testing.T) {
	_, e := OpenRuntime(context.Background(), StoreConfig{RecordsURL: os.Getenv("TEST_DATABASE_URL"), IdentityURL: os.Getenv("TEST_DATABASE_URL")})
	if e == nil {
		t.Fatal("accepted owner credentials")
	}
}
func TestRoleSeparation(t *testing.T) {
	ctx := context.Background()
	url := os.Getenv("TEST_DATABASE_URL")
	p, e := pgxpool.New(ctx, url)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	if e = migration.Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	for i, dsn := range limitedURLs(t) {
		q, e := pgxpool.New(ctx, dsn)
		if e != nil {
			t.Fatal(e)
		}
		if i == 0 {
			var n int
			if e = q.QueryRow(ctx, "SELECT count(*) FROM public.accounts").Scan(&n); e != nil || n != 0 {
				t.Fatal("missing-context must see no records", n, e)
			}
			if _, e = q.Exec(ctx, "SELECT password_hash FROM public.users"); e == nil {
				t.Fatal("records can read secrets")
			}
		} else {
			if _, e = q.Exec(ctx, "SELECT * FROM public.accounts"); e == nil {
				t.Fatal("identity can read records")
			}
		}
		q.Close()

	}
}
func limitedURLs(t *testing.T) []string {
	t.Helper()
	r, a := os.Getenv("TEST_RECORDS_URL"), os.Getenv("TEST_IDENTITY_URL")
	if r != "" && a != "" {
		return []string{r, a}
	}
	u, e := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	u.User = url.User("sc_records_login")
	r = u.String()
	u.User = url.User("sc_identity_login")
	return []string{r, u.String()}
}
func TestRuntimeLimitedConnections(t *testing.T) {
	u := limitedURLs(t)
	s, e := OpenRuntime(context.Background(), StoreConfig{u[0], u[1]})
	if e != nil {
		t.Fatal(e)
	}
	s.Close()
}
func TestRLSWithCheck(t *testing.T) {
	s := testStore(t)
	a, b := principals(t, s)
	u := limitedURLs(t)
	p, e := pgxpool.New(context.Background(), u[0])
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	ctx := context.Background()
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", a.Tenant); e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, "INSERT INTO public.accounts(tenant_id,id,name)VALUES($1,'001000000000001AAA','Forbidden')", b.Tenant); e == nil {
		t.Fatal("wrong-tenant INSERT escaped WITH CHECK")
	}
}
func TestRLSOmittedTenantPredicate(t *testing.T) {
	s := testStore(t)
	a, b := principals(t, s)
	ctx := context.Background()
	for _, p := range []Principal{a, b} {
		if _, e := s.Create(ctx, p, "Account", map[string]any{"Name": "RLS row"}); e != nil {
			t.Fatal(e)
		}
	}
	u := limitedURLs(t)
	p, e := pgxpool.New(ctx, u[0])
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", a.Tenant)
	var n int
	var tenant string
	if e = tx.QueryRow(ctx, "SELECT count(*),min(tenant_id) FROM public.accounts").Scan(&n, &tenant); e != nil || n != 1 || tenant != a.Tenant {
		t.Fatal("omitted predicate leaked records", n, tenant, e)
	}
	var metadataCount int
	var metadataTenant string
	if e = tx.QueryRow(ctx, "SELECT count(*),min(tenant_id) FROM sc_catalog.objects").Scan(&metadataCount, &metadataTenant); e != nil || metadataCount != len(metadata.StandardObjects()) || metadataTenant != a.Tenant {
		t.Fatal("metadata RLS leaked definitions", metadataCount, metadataTenant, e)
	}
	if _, e = tx.Exec(ctx, "UPDATE public.accounts SET tenant_id=$1", b.Tenant); e == nil {
		t.Fatal("tenant-changing UPDATE escaped WITH CHECK")
	}
}
func TestRuntimeRejectsUnexpectedIdentityGrant(t *testing.T) {
	s := testStore(t)
	u := limitedURLs(t)
	cfg, e := pgxpool.ParseConfig(u[0])
	if e != nil {
		t.Fatal(e)
	}
	role := pgx.Identifier{cfg.ConnConfig.User}.Sanitize()
	ctx := context.Background()
	if _, e = s.pool.Exec(ctx, "GRANT SELECT ON public.oauth_access_tokens TO "+role); e != nil {
		t.Fatal(e)
	}
	defer s.pool.Exec(ctx, "REVOKE SELECT ON public.oauth_access_tokens FROM "+role)
	runtime, e := OpenRuntime(ctx, StoreConfig{u[0], u[1]})
	if e == nil {
		runtime.Close()
		t.Fatal("accepted an extra credential-table grant")
	}
}
func TestRuntimeRejectsStartupRoleMask(t *testing.T) {
	u := limitedURLs(t)
	owner, e := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	q := owner.Query()
	q.Set("role", "salescompel_records")
	owner.RawQuery = q.Encode()
	s, e := OpenRuntime(context.Background(), StoreConfig{owner.String(), u[1]})
	if e == nil {
		s.Close()
		t.Fatal("startup role hid privileged session_user")
	}
}
func TestRuntimeRejectsColumnSecretGrant(t *testing.T) {
	s := testStore(t)
	u := limitedURLs(t)
	cfg, e := pgxpool.ParseConfig(u[0])
	if e != nil {
		t.Fatal(e)
	}
	role := pgx.Identifier{cfg.ConnConfig.User}.Sanitize()
	ctx := context.Background()
	if _, e = s.pool.Exec(ctx, "GRANT SELECT(password_hash) ON public.users TO "+role); e != nil {
		t.Fatal(e)
	}
	defer s.pool.Exec(ctx, "REVOKE SELECT(password_hash) ON public.users FROM "+role)
	runtime, e := OpenRuntime(ctx, StoreConfig{u[0], u[1]})
	if e == nil {
		runtime.Close()
		t.Fatal("column credential grant escaped role checks")
	}
}
func TestRuntimeRejectsPrivilegedBuiltinRole(t *testing.T) {
	s := testStore(t)
	urls := limitedURLs(t)
	cfg, e := pgxpool.ParseConfig(urls[0])
	if e != nil {
		t.Fatal(e)
	}
	role := pgx.Identifier{cfg.ConnConfig.User}.Sanitize()
	ctx := context.Background()
	if _, e = s.pool.Exec(ctx, "GRANT pg_execute_server_program TO "+role); e != nil {
		t.Fatal(e)
	}
	defer s.pool.Exec(ctx, "REVOKE pg_execute_server_program FROM "+role)
	runtime, e := OpenRuntime(ctx, StoreConfig{urls[0], urls[1]})
	if e == nil {
		runtime.Close()
		t.Fatal("accepted operating-system program execution privilege")
	}
}
func TestOAuthRuntimeConfidentialIssuance(t *testing.T) {
	owner := testStore(t)
	p, _ := principals(t, owner)
	ctx := context.Background()
	now := time.Now()
	username := p.Tenant + "@example.invalid"
	if _, e := owner.CreateUser(ctx, p.Tenant, username, "synthetic-private-password", "admin"); e != nil {
		t.Fatal(e)
	}
	user, e := owner.VerifyLogin(ctx, username, "synthetic-private-password", now)
	if e != nil {
		t.Fatal(e)
	}
	client, _, e := owner.CreateApp(ctx, AppInput{Tenant: p.Tenant, Name: "Runtime app", Grants: []string{"client_credentials"}, Scopes: []string{"api"}, RunAs: username}, now)
	if e != nil {
		t.Fatal(e)
	}
	urls := limitedURLs(t)
	runtime, e := OpenRuntime(ctx, StoreConfig{urls[0], urls[1]})
	if e != nil {
		t.Fatal(e)
	}
	defer runtime.Close()
	tokens, e := runtime.IssueTokens(ctx, TokenGrant{ClientID: client, User: user, Scope: "api"}, now, time.Hour)
	if e != nil || tokens.Access == "" {
		t.Fatalf("restricted identity role could not issue confidential-app tokens: %v", e)
	}
}
func TestRuntimeRejectsAppSecurityColumnGrant(t *testing.T) {
	owner := testStore(t)
	urls := limitedURLs(t)
	cfg, e := pgxpool.ParseConfig(urls[1])
	if e != nil {
		t.Fatal(e)
	}
	role := pgx.Identifier{cfg.ConnConfig.User}.Sanitize()
	ctx := context.Background()
	if _, e = owner.pool.Exec(ctx, "GRANT UPDATE(active) ON public.oauth_apps TO "+role); e != nil {
		t.Fatal(e)
	}
	defer owner.pool.Exec(ctx, "REVOKE UPDATE(active) ON public.oauth_apps FROM "+role)
	runtime, e := OpenRuntime(ctx, StoreConfig{urls[0], urls[1]})
	if e == nil {
		runtime.Close()
		t.Fatal("accepted app security write beyond the lock column")
	}
}

// Plan 33: the records login executes only the two identity functions, and
// the identity login reads only the four token-check User columns.
func TestRuntimeRejectsExtraSetupGrants(t *testing.T) {
	owner := testStore(t)
	urls := limitedURLs(t)
	ctx := context.Background()
	login := func(dsn string) string {
		cfg, e := pgxpool.ParseConfig(dsn)
		if e != nil {
			t.Fatal(e)
		}
		return pgx.Identifier{cfg.ConnConfig.User}.Sanitize()
	}
	records, identity := login(urls[0]), login(urls[1])
	for _, c := range []struct{ grant, revoke string }{
		{"GRANT EXECUTE ON FUNCTION sc_setup.id_checksum(text) TO " + records, "REVOKE EXECUTE ON FUNCTION sc_setup.id_checksum(text) FROM " + records},
		{"GRANT EXECUTE ON FUNCTION sc_setup.create_identity(varchar,text,text) TO " + identity, "REVOKE EXECUTE ON FUNCTION sc_setup.create_identity(varchar,text,text) FROM " + identity},
		{"GRANT SELECT(username) ON sc_setup.users TO " + identity, "REVOKE SELECT(username) ON sc_setup.users FROM " + identity},
		{"GRANT SELECT ON sc_setup.profiles TO " + identity, "REVOKE SELECT ON sc_setup.profiles FROM " + identity},
		{"GRANT SELECT ON sc_setup.organization TO " + identity, "REVOKE SELECT ON sc_setup.organization FROM " + identity},
		{"GRANT UPDATE ON sc_setup.organization TO " + records, "REVOKE UPDATE ON sc_setup.organization FROM " + records},
		{"GRANT UPDATE ON public.opportunity_history TO " + records, "REVOKE UPDATE ON public.opportunity_history FROM " + records},
		{"GRANT DELETE ON public.opportunity_history TO " + records, "REVOKE DELETE ON public.opportunity_history FROM " + records},
		{"GRANT INSERT ON sc_setup.opportunity_stages TO " + records, "REVOKE INSERT ON sc_setup.opportunity_stages FROM " + records},
		{"GRANT INSERT ON sc_setup.lead_statuses TO " + records, "REVOKE INSERT ON sc_setup.lead_statuses FROM " + records},
		{"GRANT SELECT ON public.leads TO " + identity, "REVOKE SELECT ON public.leads FROM " + identity},
		{"GRANT SELECT ON public.opportunities TO " + identity, "REVOKE SELECT ON public.opportunities FROM " + identity},
		{"GRANT SELECT ON public.opportunity_line_items TO " + identity, "REVOKE SELECT ON public.opportunity_line_items FROM " + identity},
		// Old-ID lookups need only four columns of the load map (Plan 84).
		{"GRANT SELECT(source_org) ON sc_load.id_map TO " + records, "REVOKE SELECT(source_org) ON sc_load.id_map FROM " + records},
		{"GRANT SELECT ON sc_load.id_map TO " + records, "REVOKE SELECT ON sc_load.id_map FROM " + records},
		// A view running as its owner would bypass the settings table's RLS.
		{"ALTER VIEW sc_setup.organization SET (security_invoker=false)", "ALTER VIEW sc_setup.organization SET (security_invoker=true)"},
	} {
		if _, e := owner.pool.Exec(ctx, c.grant); e != nil {
			t.Fatal(e)
		}
		runtime, e := OpenRuntime(ctx, StoreConfig{urls[0], urls[1]})
		if _, re := owner.pool.Exec(ctx, c.revoke); re != nil {
			t.Fatal(re)
		}
		if e == nil {
			runtime.Close()
			t.Fatalf("accepted %s", c.grant)
		}
	}
	runtime, e := OpenRuntime(ctx, StoreConfig{urls[0], urls[1]})
	if e != nil {
		t.Fatalf("exact setup grants refused: %v", e)
	}
	runtime.Close()
}

// Plan 71: the flow tables hold scheduled work, the run log and unsent email.
func TestRuntimeRejectsUnsafeFlowTables(t *testing.T) {
	owner := testStore(t)
	urls := limitedURLs(t)
	ctx := context.Background()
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
	type change struct {
		do, undo string
		refused  [2]bool // the records login, the identity login
	}
	changes := []change{
		{"GRANT CREATE ON SCHEMA sc_flow TO " + logins[0], "REVOKE CREATE ON SCHEMA sc_flow FROM " + logins[0], [2]bool{true, false}},
		{"GRANT CREATE ON SCHEMA sc_flow TO " + logins[1], "REVOKE CREATE ON SCHEMA sc_flow FROM " + logins[1], [2]bool{false, true}},
	}
	for _, name := range []string{"scheduled_items", "interview_failures", "email_outbox", "settings", "email_settings", "email_bounce_tokens", "list_emails", "list_email_recipients"} {
		table := "sc_flow." + name
		changes = append(changes,
			change{"ALTER TABLE " + table + " NO FORCE ROW LEVEL SECURITY", "ALTER TABLE " + table + " FORCE ROW LEVEL SECURITY", [2]bool{true, true}},
			change{"GRANT SELECT ON " + table + " TO " + logins[1], "REVOKE SELECT ON " + table + " FROM " + logins[1], [2]bool{false, true}},
			change{"GRANT TRUNCATE ON " + table + " TO " + logins[0], "REVOKE TRUNCATE ON " + table + " FROM " + logins[0], [2]bool{true, false}},
		)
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
