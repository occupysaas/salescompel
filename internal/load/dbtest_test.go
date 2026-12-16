package load

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/bundle"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/policy"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

// testTenant is a committed tenant with one active System Administrator, the
// user a load acts as. Every name is synthetic.
type testTenant struct {
	t      *testing.T
	ctx    context.Context
	pool   *pgxpool.Pool
	tenant string
	admin  string // user ID
	login  string // username
	// unlocks are the run locks loader took; unlockAll releases them.
	unlocks []func()
}

func (tt *testTenant) unlockAll() {
	for _, u := range tt.unlocks {
		u()
	}
}

func sfID(base string) string { return base + recordid.Checksum(base) }

func newTestTenant(t *testing.T) *testTenant {
	t.Helper()
	if testing.Short() {
		t.Skip("database test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = migration.Up(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tt := &testTenant{t: t, ctx: ctx, pool: pool, tenant: fmt.Sprintf("load-%d", time.Now().UnixNano())}
	tt.login = tt.tenant + ".admin@example.invalid"
	id, err := recordid.New("005")
	if err != nil {
		t.Fatal(err)
	}
	tt.admin = id
	tt.exec("INSERT INTO tenants(id) VALUES($1)", tt.tenant)
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM tenants WHERE id=$1", tt.tenant) })
	tt.inTx(func(tx pgx.Tx) {
		if _, err := metadata.SeedTenant(ctx, tx, tt.tenant); err != nil {
			t.Fatal(err)
		}
	})
	tt.addUser(tt.admin, tt.login, tt.login, "System Administrator", true)
	return tt
}

func (tt *testTenant) exec(sql string, args ...any) {
	tt.t.Helper()
	if _, err := tt.pool.Exec(tt.ctx, sql, args...); err != nil {
		tt.t.Fatal(sql, err)
	}
}

func (tt *testTenant) inTx(fn func(tx pgx.Tx)) {
	tt.t.Helper()
	tx, err := tt.pool.Begin(tt.ctx)
	if err != nil {
		tt.t.Fatal(err)
	}
	defer tx.Rollback(tt.ctx)
	if _, err = tx.Exec(tt.ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tt.tenant); err != nil {
		tt.t.Fatal(err)
	}
	fn(tx)
	if err = tx.Commit(tt.ctx); err != nil {
		tt.t.Fatal(err)
	}
}

// addUser inserts a user directly, as provisioning would.
func (tt *testTenant) addUser(id, username, email, profile string, active bool) {
	tt.t.Helper()
	tt.exec("INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,$2,$3::text,lower($3::text),'','restricted')", id, tt.tenant, username)
	tt.exec(`INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key,is_active)
		SELECT $1,$2,$3::text,lower($3::text),'User','usr',$4,id,'America/Los_Angeles','en_US','en_US','UTF-8',$6 FROM sc_setup.profiles WHERE tenant_id=$2 AND name=$5`,
		id, tt.tenant, username, email, profile, active)
	tt.exec(`INSERT INTO sc_setup.permission_set_assignments(id,tenant_id,assignee_id,permission_set_id)
		SELECT $1,tenant_id,$3,permission_set_id FROM sc_setup.profiles WHERE tenant_id=$2 AND name=$4`, tt.newID("0Pa"), tt.tenant, id, profile)
}

func (tt *testTenant) count(sql string, args ...any) int {
	tt.t.Helper()
	var n int
	if err := tt.pool.QueryRow(tt.ctx, sql, append([]any{tt.tenant}, args...)...).Scan(&n); err != nil {
		tt.t.Fatal(sql, err)
	}
	return n
}

func (tt *testTenant) text(sql string, args ...any) string {
	tt.t.Helper()
	var s string
	if err := tt.pool.QueryRow(tt.ctx, sql, append([]any{tt.tenant}, args...)...).Scan(&s); err != nil {
		tt.t.Fatal(sql, err)
	}
	return s
}

// testBinder is the platform's job in tests: a records transaction for a
// load-mode principal, with permissions loaded for its user.
type testBinder struct{ pool *pgxpool.Pool }

func (b testBinder) Within(ctx context.Context, p policy.Principal, fn func(tx pgx.Tx, ops *records.Tx) error) error {
	e := policy.ExecutionContext{Principal: p, APIVersion: "65.0", PrivilegeMode: "user", SharingMode: "tenant"}
	return records.WithTenantTx(ctx, b.pool, e, func(tx pgx.Tx) error {
		catalog, err := metadata.Load(ctx, tx, p.Tenant)
		if err != nil {
			return err
		}
		perms, _, err := policy.LoadPermissions(ctx, tx, p.Tenant, p.User)
		if err != nil {
			return err
		}
		e.Principal.Perms, e.Principal.Catalog = perms, &catalog
		ops := records.Bind(tx, e, catalog)
		if err := fn(tx, ops); err != nil {
			return err
		}
		return ops.EndUnit(ctx)
	})
}

// writeCSVs writes name -> CSV text files into a new folder and opens it.
func writeCSVs(t *testing.T, files map[string]string) (*bundle.Input, string) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.TrimLeft(body, "\n")), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	in, err := bundle.Open([]string{dir}, bundle.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close() })
	return in, dir
}

// openTestRun starts a run for in and a loader over it.
func (tt *testTenant) loader(in *bundle.Input, hash string, opts Options) *Loader {
	tt.t.Helper()
	opts.Tenant = tt.tenant
	if opts.ActingUser == "" {
		opts.ActingUser = tt.login
	}
	l := New(tt.pool, testBinder{tt.pool}, opts)
	l.in = in
	run, unlock, err := OpenRun(tt.ctx, tt.pool, tt.tenant, hash, sfID("00D000000000001"), opts.ActingUser, opts)
	if err != nil {
		tt.t.Fatal(err)
	}
	tt.unlocks = append(tt.unlocks, unlock)
	tt.t.Cleanup(unlock)
	l.run = run
	return l
}
