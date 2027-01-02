package schedule

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
	"salescompel/internal/records"
	"salescompel/internal/soql"
)

const taskStep = "<recordCreates><name>Step</name><inputAssignments><field>Subject</field><value><elementReference>$Record.Name</elementReference></value></inputAssignments><object>Task</object></recordCreates>"
const timed = "<name>Later</name><timeSource>RecordTriggerEvent</timeSource><offsetNumber>0</offsetNumber><offsetUnit>Minutes</offsetUnit>"

type fixture struct {
	t            *testing.T
	w            Worker
	pool         *pgxpool.Pool
	tenant, user string
	now          time.Time
	units        atomic.Int32
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func probe(t *testing.T, path, step string) *fixture {
	return probeTenant(t, fmt.Sprintf("schedule-%d", time.Now().UnixNano()), "005000000000051AAA", path, step)
}
func probeTenant(t *testing.T, tenant, user, path, step string) *fixture {
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(pool.Close)
	must(t, migration.Up(ctx, pool))
	f := &fixture{t: t, pool: pool, user: user, tenant: tenant, now: time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC)}
	runtime, err := pgxpool.New(ctx, os.Getenv("TEST_RECORDS_URL"))
	must(t, err)
	t.Cleanup(runtime.Close)
	f.w = Worker{Pool: runtime, Records: f, Now: func() time.Time { return f.now }, TenantScope: f.tenant}
	_, err = pool.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", f.tenant)
	must(t, err)
	t.Cleanup(func() {
		_, e := pool.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", f.tenant)
		must(t, e)
	})
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, e := metadata.SeedTenant(ctx, tx, f.tenant)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, "INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,$2,$3,$3,'','restricted')", f.user, f.tenant, f.tenant+"@example.invalid")
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key)
 SELECT $1,$2,$3,$3,'User','std',$3,id,'UTC','en_US','en_US','UTF-8' FROM sc_setup.profiles WHERE tenant_id=$2 AND name='System Administrator'`, f.user, f.tenant, f.tenant+"@example.invalid")
		return e
	})
	must(t, err)
	f.activate(path, step)
	return f
}
func (f *fixture) Within(ctx context.Context, tenant, user string, fn func(*records.Tx) error) error {
	f.units.Add(1)
	return f.bind(ctx, f.w.Pool, tenant, user, fn)
}
func (f *fixture) bind(ctx context.Context, pool *pgxpool.Pool, tenant, user string, fn func(*records.Tx) error) error {
	return bindUser(ctx, pool, tenant, user, pool == f.pool, fn)
}
func bindUser(ctx context.Context, pool *pgxpool.Pool, tenant, user string, admin bool, fn func(*records.Tx) error) error {
	ex, e := policy.ForAPI(policy.Principal{Tenant: tenant, User: user}, "65.0")
	if e != nil {
		return e
	}
	return records.WithTenantTx(ctx, pool, ex, func(tx pgx.Tx) error {
		c, e := metadata.Load(ctx, tx, tenant)
		if e != nil {
			return e
		}
		p := ex.Principal
		var zone string
		e = tx.QueryRow(ctx, "SELECT profile_id,time_zone_sid_key FROM sc_setup.users WHERE tenant_id=$1 AND id=$2 AND is_active", tenant, user).Scan(&p.ProfileID, &zone)
		if e != nil {
			return e
		}
		p.Location, e = time.LoadLocation(zone)
		if e != nil {
			return e
		}
		p.Perms, _, e = policy.LoadPermissions(ctx, tx, tenant, user)
		if e != nil {
			return e
		}
		if admin {
			p.Perms = policytest.Admin()
		}
		resolved, e := policy.ForAPI(p, "65.0")
		if e != nil {
			return e
		}
		return fn(records.Bind(tx, resolved, c))
	})
}
func (f *fixture) use(fn func(*records.Tx) error) {
	f.t.Helper()
	must(f.t, f.bind(f.t.Context(), f.pool, f.tenant, f.user, fn))
}
func (f *fixture) activate(path, step string) {
	f.activateNamed("Probe", path, step)
}
func (f *fixture) activateNamed(name, path, step string) {
	f.activateOn("Account", name, path, step)
}
func (f *fixture) activateOn(object, name, path, step string) {
	ctx := f.t.Context()
	op := "Create"
	if strings.Contains(path, "AsyncAfterCommit") {
		op = "CreateAndUpdate"
	}
	xml := "<Flow><label>Probe</label><processType>AutoLaunchedFlow</processType><start><object>" + object + "</object><triggerType>RecordAfterSave</triggerType><recordTriggerType>" + op + "</recordTriggerType><scheduledPaths>" + path + "<connector><targetReference>Step</targetReference></connector></scheduledPaths></start>" + step + "</Flow>"
	f.use(func(tx *records.Tx) error {
		_, a := tx.Automation(ctx)
		db := a.FlowTx()
		n, _, e := flow.AddVersion(ctx, db, name, []byte(xml), f.user)
		if e != nil {
			return e
		}
		r, e := flow.Activate(ctx, db, name, n)
		if e == nil && !r.Supported {
			return fmt.Errorf("%v", r)
		}
		return e
	})
}
func (f *fixture) seed(names ...string) string {
	var ids []string
	f.use(func(tx *records.Tx) error {
		for _, name := range names {
			id, e := tx.Create(f.t.Context(), "Account", map[string]any{"Name": name})
			if e != nil {
				return e
			}
			ids = append(ids, id)
		}
		// Put the queued saves on the fixture clock before the worker starts.
		_, a := tx.Automation(f.t.Context())
		_, err := a.FlowTx().Exec(f.t.Context(), "UPDATE sc_flow.scheduled_items SET due_at=$3 WHERE tenant_id=$1 AND record_id=ANY($2)", f.tenant, ids, f.now)
		return err
	})
	return ids[len(ids)-1]
}
func (f *fixture) turn(want bool) {
	f.t.Helper()
	did, e := f.w.RunOnce(f.t.Context())
	must(f.t, e)
	if did != want {
		f.t.Fatalf("did work = %v", did)
	}
}
func (f *fixture) sql(q string, args ...any) {
	_, e := f.pool.Exec(f.t.Context(), q, append([]any{f.tenant}, args...)...)
	must(f.t, e)
}
func (f *fixture) count(state string, want int) {
	f.t.Helper()
	var n int
	e := f.pool.QueryRow(f.t.Context(), "SELECT count(*) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND ($2='' OR state=$2)", f.tenant, state).Scan(&n)
	must(f.t, e)
	if n != want {
		f.t.Fatalf("%q items = %d, want %d", state, n, want)
	}
}
func (f *fixture) tasks(n int, subject string) {
	f.t.Helper()
	f.use(func(tx *records.Tx) error {
		rs, e := tx.Query(f.t.Context(), "SELECT Subject FROM Task", soql.Options{})
		if e == nil && (rs.TotalSize != n || subject != "" && rs.Records[0]["Subject"] != subject) {
			return fmt.Errorf("tasks = %v", rs.Records)
		}
		return e
	})
}

func TestSchedulerRunsDuePathItem(t *testing.T) {
	f := probe(t, timed, taskStep)
	id := f.seed("old")
	f.use(func(tx *records.Tx) error {
		return tx.Update(t.Context(), "Account", id, map[string]any{"Name": "current"})
	})
	f.turn(true)
	f.tasks(1, "current")
	f.count("", 0)
}
func TestSchedulerSkipsNotDue(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.seed("one")
	f.now = time.Unix(0, 0)
	f.turn(false)
	f.count("pending", 1)
}
func TestSchedulerBatches(t *testing.T) {
	f := probe(t, timed, taskStep)
	for range 5 {
		names := make([]string, 50)
		for i := range names {
			names[i] = "batch"
		}
		f.seed(names...)
	}
	f.units.Store(0)
	f.turn(true)
	if n := f.units.Load(); n != 2 {
		t.Fatal(n)
	}
	f.tasks(250, "")
}

const contactStep = "<recordCreates><name>Step</name><inputAssignments><field>LastName</field><value><elementReference>$Record.Description</elementReference></value></inputAssignments><object>Contact</object></recordCreates>"

func TestSchedulerItemFaultIsolated(t *testing.T) {
	f := probe(t, timed, contactStep)
	f.seed("bad")
	id := f.seed("good")
	f.use(func(tx *records.Tx) error {
		return tx.Update(t.Context(), "Account", id, map[string]any{"Description": "ok"})
	})
	f.turn(true)
	f.count("pending", 1)
	f.use(func(tx *records.Tx) error {
		rs, e := tx.Query(t.Context(), "SELECT LastName FROM Contact", soql.Options{})
		if e == nil && rs.TotalSize != 1 {
			return fmt.Errorf("contacts %d", rs.TotalSize)
		}
		return e
	})
}
func TestSchedulerRetriesFailedItem(t *testing.T) {
	f := probe(t, timed, contactStep)
	f.seed("bad")
	for _, minutes := range []int{15, 30, 60, 120, 240} {
		f.turn(true)
		var due time.Time
		var msg string
		must(t, f.pool.QueryRow(t.Context(), "SELECT due_at,last_error FROM sc_flow.scheduled_items WHERE tenant_id=$1", f.tenant).Scan(&due, &msg))
		if !due.Equal(f.now.Add(time.Duration(minutes)*time.Minute)) || msg == "" {
			t.Fatal(due, msg)
		}
		f.turn(false)
		f.now = due
	}
	f.turn(true)
	f.count("failed", 1)
}
func TestSchedulerReclaimsExpiredLease(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.seed("expired", "exhausted")
	f.sql("UPDATE sc_flow.scheduled_items SET state='running',lease_until=$2,reclaims=CASE WHEN id=(SELECT min(id) FROM sc_flow.scheduled_items WHERE tenant_id=$1) THEN 10 ELSE 0 END WHERE tenant_id=$1", f.now)
	f.turn(true)
	f.count("failed", 1)
	f.tasks(1, "")
}
func TestSchedulerTwoWorkersRunOnce(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.seed("once")
	second := f.w
	second.Now = func() time.Time { return f.now.Add(3 * time.Minute) }
	// Try reclaim from another connection after the first worker has written
	// the Task but before its record and queue changes have committed.
	f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, run func(*records.Tx) error) error {
		return f.Within(ctx, tenant, user, func(tx *records.Tx) error {
			if err := run(tx); err != nil {
				return err
			}
			did, err := second.RunOnce(ctx)
			if did {
				return fmt.Errorf("reclaimed a locked item")
			}
			return err
		})
	})
	f.turn(true)
	f.tasks(1, "once")
}
func TestDueItemRecordGone(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.seed("gone")
	f.sql("UPDATE sc_flow.scheduled_items SET record_id='001000000000001AAA' WHERE tenant_id=$1")
	f.turn(true)
	f.count("", 0)
	f.tasks(0, "")
}
func TestDueItemInactiveVersion(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.seed("gone")
	f.sql("UPDATE sc_catalog.flow_definitions SET active_version=NULL WHERE tenant_id=$1")
	f.turn(true)
	f.count("", 0)
	f.tasks(0, "")
}
func TestDueItemRunsActiveVersion(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.seed("v1")
	f.activate(timed, strings.Replace(taskStep, "<elementReference>$Record.Name</elementReference>", "<stringValue>v2</stringValue>", 1))
	f.turn(true)
	f.tasks(1, "v2")
}
func TestSchedulerSelfReschedulingAsyncPath(t *testing.T) {
	f := probe(t, "<pathType>AsyncAfterCommit</pathType>", "<recordUpdates><name>Step</name><inputReference>$Record</inputReference><inputAssignments><field>Description</field><value><stringValue>again</stringValue></value></inputAssignments></recordUpdates>")
	f.seed("again")
	f.turn(true)
	var msg string
	must(t, f.pool.QueryRow(t.Context(), "SELECT last_error FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND state='pending' AND attempts=1", f.tenant).Scan(&msg))
	if !strings.Contains(msg, "SELF_RESCHEDULING_ASYNC_PATH") {
		t.Fatal(msg)
	}
}
func TestSchedulerLimitFailsBatch(t *testing.T) {
	var nodes strings.Builder
	for i := 0; i < 101; i++ {
		name := fmt.Sprintf("Q%d", i)
		if i == 0 {
			name = "Step"
		}
		next := ""
		if i < 100 {
			next = fmt.Sprintf("<connector><targetReference>Q%d</targetReference></connector>", i+1)
		}
		fmt.Fprintf(&nodes, "<recordLookups><name>%s</name>%s<object>Account</object><getFirstRecordOnly>true</getFirstRecordOnly><storeOutputAutomatically>true</storeOutputAutomatically></recordLookups>", name, next)
	}
	f := probe(t, timed, nodes.String())
	f.seed("one", "two")
	f.turn(true)
	f.count("pending", 2)
	var n int
	must(t, f.pool.QueryRow(t.Context(), "SELECT count(*) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND attempts=1 AND last_error LIKE '%Limit Exceeded%'", f.tenant).Scan(&n))
	if n != 2 {
		t.Fatal(n)
	}
}

type withinFunc func(context.Context, string, string, func(*records.Tx) error) error

func (fn withinFunc) Within(ctx context.Context, tenant, user string, run func(*records.Tx) error) error {
	return fn(ctx, tenant, user, run)
}

func TestSchedulerReleasesLeaseAfterStorageFailure(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.seed("one")
	f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, run func(*records.Tx) error) error {
		// A second save queues the same path while the first interview holds a lease.
		f.sql(`INSERT INTO sc_flow.scheduled_items(tenant_id,id,definition_id,version_id,path_name,record_id,kind,run_as,due_at)
 SELECT tenant_id,'newer',definition_id,version_id,path_name,record_id,kind,run_as,due_at FROM sc_flow.scheduled_items WHERE tenant_id=$1`)
		return f.Within(ctx, tenant, user, func(tx *records.Tx) error {
			if err := run(tx); err != nil {
				return err
			}
			return fmt.Errorf("storage failed")
		})
	})
	did, err := f.w.RunOnce(t.Context())
	if !did || err == nil || err.Error() != "storage failed" {
		t.Fatal(did, err)
	}
	f.count("pending", 2)
	f.tasks(0, "")
	// The released item backs off a minute and counts a reclaim; the newer save is untouched.
	var n int
	must(t, f.pool.QueryRow(t.Context(), `SELECT count(*) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND lease_owner IS NULL AND lease_until IS NULL AND attempts=0
 AND (id='newer' AND reclaims=0 AND last_error IS NULL AND due_at=$2 OR id<>'newer' AND reclaims=1 AND last_error LIKE '%storage failed%' AND due_at=$3)`, f.tenant, f.now, f.now.Add(time.Minute)).Scan(&n))
	if n != 2 {
		t.Fatal(n)
	}
	f.w.Records = f
	f.turn(true)
	f.tasks(1, "")
	f.turn(false)
	f.now = f.now.Add(time.Minute)
	f.turn(true)
	f.tasks(2, "")
}
func TestSchedulerFallsBackToDeployer(t *testing.T) {
	f := probe(t, timed, taskStep)
	const active = "005000000000052AAA"
	const inactive = "005000000000053AAA"
	const missing = "005000000000054AAA"
	for _, id := range []string{active, inactive} {
		f.sql("INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($2,$1,$3,$3,'','restricted')", id, strings.ToLower(id)+f.tenant+"@example.invalid")
		f.sql(`INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key,is_active)
 SELECT $2,$1,$3,$3,'User','std',$3,profile_id,'UTC','en_US','en_US','UTF-8',$4 FROM sc_setup.users WHERE tenant_id=$1 AND id=$5`, id, strings.ToLower(id)+f.tenant+"@example.invalid", id == active, f.user)
	}
	for _, id := range []string{active, inactive, missing} {
		record := f.seed(id)
		f.sql("UPDATE sc_flow.scheduled_items SET run_as=$2 WHERE tenant_id=$1 AND record_id=$3", id, record)
	}
	f.units.Store(0)
	f.turn(true)
	if f.units.Load() != 3 {
		t.Fatal("different queued users shared a unit")
	}
	f.use(func(tx *records.Tx) error {
		rs, e := tx.Query(t.Context(), "SELECT Subject,CreatedById FROM Task", soql.Options{})
		if e != nil {
			return e
		}
		if rs.TotalSize != 3 {
			return fmt.Errorf("got %d Tasks", rs.TotalSize)
		}
		for _, row := range rs.Records {
			want := f.user
			if row["Subject"] == active {
				want = active
			}
			if row["CreatedById"] != want {
				return fmt.Errorf("task %v, want creator %s", row, want)
			}
		}
		return nil
	})
}
func TestSchedulerDropsMissingPath(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.seed("old")
	f.activate(strings.Replace(timed, "Later", "New", 1), taskStep)
	f.turn(true)
	f.count("", 0)
	f.tasks(0, "")
}
