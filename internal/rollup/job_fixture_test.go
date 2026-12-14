package rollup_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

// jobDB returns a pool on a fresh, migrated database that is dropped when
// the test ends, so the job's tenant loops see only the test's tenants.
func jobDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	root, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("rollup_job_%d", time.Now().UnixNano())
	if _, err = root.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		root.Close()
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = root.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		root.Close()
	})
	if err = migration.Up(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

// jobFixture is one tenant with Master__c and Detail__c (a master-detail
// field Master__c and a Number(18,0) field Amount__c), loaded by SQL.
type jobFixture struct {
	t              *testing.T
	ctx            context.Context
	pool           *pgxpool.Pool
	tenant, user   string
	master, detail metadata.Object
	amounts        func(i int) []string
	details        map[int][]string // master number → its detail ids
}

// defaultAmounts gives master i (i%3)+1 details, each with Amount__c i.
func defaultAmounts(i int) []string {
	out := make([]string, i%3+1)
	for k := range out {
		out[k] = strconv.Itoa(i)
	}
	return out
}

// jobID builds a valid record id of prefix whose number part is n, so ids
// of one prefix sort by n in byte order.
func jobID(prefix string, n int) string {
	base := prefix + fmt.Sprintf("%012d", n)
	return base + recordid.Checksum(base)
}

// newJobTenant seeds tenant with masters masters (numbered from 1) and the
// details amounts gives each, before any roll-up exists.
func newJobTenant(t *testing.T, pool *pgxpool.Pool, tenant string, masters int, amounts func(int) []string) *jobFixture {
	t.Helper()
	ctx := t.Context()
	f := &jobFixture{t: t, ctx: ctx, pool: pool, tenant: tenant, amounts: amounts, details: map[int][]string{}}
	var err error
	if f.user, err = recordid.New("005"); err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", tenant); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			return err
		}
		if _, err := metadata.SeedTenant(ctx, tx, tenant); err != nil {
			return err
		}
		mail := strings.ToLower(tenant) + "@example.invalid" // username_canonical is lower case
		if _, err := tx.Exec(ctx, "INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,$2,$3,$3,'','restricted')", f.user, tenant, mail); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key)
			SELECT $1,$2,$3,$3,'User','user',$3,id,'America/Los_Angeles','en_US','en_US','UTF-8' FROM sc_setup.profiles WHERE tenant_id=$2 AND name='System Administrator'`, f.user, tenant, mail)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var fk, amount metadata.Field
	err = metadata.OwnerTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		var err error
		if f.master, err = metadata.CreateObjectTx(ctx, tx, tenant, metadata.ObjectInput{Name: "Master__c", Label: "Master", PluralLabel: "Masters"}); err != nil {
			return err
		}
		if f.detail, err = metadata.CreateObjectTx(ctx, tx, tenant, metadata.ObjectInput{Name: "Detail__c", Label: "Detail", PluralLabel: "Details"}); err != nil {
			return err
		}
		if fk, err = metadata.CreateFieldTx(ctx, tx, tenant, metadata.FieldInput{Object: "Detail__c", Name: "Master__c", Label: "Master", Type: "MasterDetail", ReferenceTo: "Master__c"}); err != nil {
			return err
		}
		amount, err = metadata.CreateFieldTx(ctx, tx, tenant, metadata.FieldInput{Object: "Detail__c", Name: "Amount__c", Label: "Amount", Type: "Number", Precision: 18})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var mids, mnames, dids, dnames, dmasters, damounts []string
	n := 0
	for i := 1; i <= masters; i++ {
		mids, mnames = append(mids, f.id(i)), append(mnames, fmt.Sprintf("m%d", i))
		for _, a := range amounts(i) {
			n++
			id := jobID(f.detail.Prefix, n)
			f.details[i] = append(f.details[i], id)
			dids, dnames, dmasters, damounts = append(dids, id), append(dnames, fmt.Sprintf("d%d", n)), append(dmasters, f.id(i)), append(damounts, a)
		}
	}
	f.scoped(func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO "+f.master.TableSQL()+"(tenant_id,id,name,owner_id) SELECT $1,u.id,u.name,$4 FROM unnest($2::text[],$3::text[]) AS u(id,name)",
			tenant, mids, mnames, f.user); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO "+f.detail.TableSQL()+"(tenant_id,id,name,"+pgx.Identifier{fk.Column}.Sanitize()+","+pgx.Identifier{amount.Column}.Sanitize()+
			") SELECT $1,u.id,u.name,u.m,u.a::numeric FROM unnest($2::text[],$3::text[],$4::text[],$5::text[]) AS u(id,name,m,a)", tenant, dids, dnames, dmasters, damounts)
		return err
	})
	return f
}

// id is the id of master number i.
func (f *jobFixture) id(i int) string { return jobID(f.master.Prefix, i) }

// scoped runs fn in a transaction with the fixture's tenant set.
func (f *jobFixture) scoped(fn func(pgx.Tx) error) {
	f.t.Helper()
	err := pgx.BeginFunc(f.ctx, f.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(f.ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", f.tenant); err != nil {
			return err
		}
		return fn(tx)
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

// exec runs one statement as the owner of the test database.
func (f *jobFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.ctx, sql, args...); err != nil {
		f.t.Fatal(sql, err)
	}
}

// rollup creates the roll-up name on Master__c over Detail__c, which queues
// its job.
func (f *jobFixture) rollup(name, op, field string) metadata.Field {
	f.t.Helper()
	var out metadata.Field
	err := metadata.OwnerTx(f.ctx, f.pool, f.tenant, func(tx pgx.Tx) error {
		var err error
		out, err = metadata.CreateFieldTx(f.ctx, tx, f.tenant, metadata.FieldInput{Object: "Master__c", Name: name, Label: name[:len(name)-3], Type: "RollupSummary",
			Summary: &metadata.Summary{Detail: "Detail__c", ForeignKey: "Master__c", Operation: op, Field: field}})
		return err
	})
	if err != nil {
		f.t.Fatal(name, err)
	}
	return out
}

// values reads field of every master, keyed by master id.
func (f *jobFixture) values(field metadata.Field) map[string]string {
	f.t.Helper()
	rows, err := f.pool.Query(f.ctx, "SELECT id, coalesce("+pgx.Identifier{field.Column}.Sanitize()+"::text,'') FROM "+f.master.TableSQL()+" WHERE tenant_id=$1", f.tenant)
	if err != nil {
		f.t.Fatal(err)
	}
	out := map[string]string{}
	var id, v string
	if _, err = pgx.ForEachRow(rows, []any{&id, &v}, func() error { out[id] = v; return nil }); err != nil {
		f.t.Fatal(err)
	}
	return out
}

// value reads field of master number i.
func (f *jobFixture) value(field metadata.Field, i int) string {
	f.t.Helper()
	return f.values(field)[f.id(i)]
}

// set drifts field of master number i to v by a direct owner update.
func (f *jobFixture) set(field metadata.Field, i int, v string) {
	f.t.Helper()
	f.exec("UPDATE "+f.master.TableSQL()+" SET "+pgx.Identifier{field.Column}.Sanitize()+"=$3::numeric WHERE tenant_id=$1 AND id=$2", f.tenant, f.id(i), v)
}

// count is master i's detail count; sum is the sum of its amounts.
func (f *jobFixture) count(i int) string { return strconv.Itoa(len(f.amounts(i))) }
func (f *jobFixture) sum(i int) string {
	total := new(big.Int)
	for _, a := range f.amounts(i) {
		v, ok := new(big.Int).SetString(a, 10)
		if !ok {
			f.t.Fatalf("amount %q", a)
		}
		total.Add(total, v)
	}
	return total.String()
}

// check compares field of masters from..to with want.
func (f *jobFixture) check(field metadata.Field, from, to int, want func(int) string) {
	f.t.Helper()
	got := f.values(field)
	for i := from; i <= to; i++ {
		if w := want(i); got[f.id(i)] != w {
			f.t.Errorf("%s of master %d is %q, want %q", field.Name, i, got[f.id(i)], w)
		}
	}
}

// jobRow is one row of sc_setup.rollup_jobs.
type jobRow struct {
	id, status, err string
	lastID          *string
}

// last is the saved position, "" when none is saved.
func (r jobRow) last() string {
	if r.lastID == nil {
		return ""
	}
	return *r.lastID
}

// jobs lists field's job rows, oldest first.
func (f *jobFixture) jobs(field metadata.Field) []jobRow {
	f.t.Helper()
	rows, err := f.pool.Query(f.ctx, "SELECT id,status,coalesce(error,''),last_id FROM sc_setup.rollup_jobs WHERE tenant_id=$1 AND field_id=$2 ORDER BY created_at,id", f.tenant, field.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (jobRow, error) {
		var j jobRow
		return j, r.Scan(&j.id, &j.status, &j.err, &j.lastID)
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

// onlyJob returns field's single job row.
func (f *jobFixture) onlyJob(field metadata.Field) jobRow {
	f.t.Helper()
	jobs := f.jobs(field)
	if len(jobs) != 1 {
		f.t.Fatalf("%s has %d jobs, want 1: %+v", field.Name, len(jobs), jobs)
	}
	return jobs[0]
}

// createDetail creates a detail of master number i through the records
// service as an administrator, so the write calculates the roll-ups.
func (f *jobFixture) createDetail(ctx context.Context, i int) error {
	e, err := policy.ForAPI(records.Principal{Tenant: f.tenant, User: f.user, Perms: policytest.Admin()}, "65.0")
	if err != nil {
		return err
	}
	return records.Service{Pool: f.pool}.Within(ctx, e, func(tx *records.Tx) error {
		_, err := tx.Create(ctx, "Detail__c", map[string]any{"Name": "written", "Master__c": f.id(i), "Amount__c": json.Number("1")})
		return err
	})
}

// updateMaster renames master number i through the records service as an
// administrator.
func (f *jobFixture) updateMaster(ctx context.Context, i int, name string) error {
	e, err := policy.ForAPI(records.Principal{Tenant: f.tenant, User: f.user, Perms: policytest.Admin()}, "65.0")
	if err != nil {
		return err
	}
	return records.Service{Pool: f.pool}.Within(ctx, e, func(tx *records.Tx) error {
		return tx.Update(ctx, "Master__c", f.id(i), map[string]any{"Name": name})
	})
}

// waitLock waits until some session of the test database waits on a lock.
// The deadline is one only a hang reaches.
func waitLock(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		var n int
		if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'").Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no session waited on a lock within 30 seconds")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
