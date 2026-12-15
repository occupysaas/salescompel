package metadeploy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/recordid"
)

// The worker's turns span every tenant of the database, and other packages'
// tests leave open roll-up jobs behind in the shared test database. So each
// test here runs on a fresh, migrated database of its own that holds only
// its tenant, and the order of the turns it checks is deterministic. Its own
// database also keeps Run's session lock apart from any other test's.

// rwDeadline is a wait that only a hang reaches; no test measures time.
const rwDeadline = 30 * time.Second

// rwFixture is one tenant on a fresh database with Master__c, Detail__c (a
// master-detail field Master__c) and masters masters, numbered from 1.
type rwFixture struct {
	fixture
	master metadata.Object
	rollup metadata.Field // Count__c, the roll-up whose jobs the tests follow
}

// rwSetup builds the fixture and creates the roll-up Count__c on Master__c,
// which queues its job.
func rwSetup(t *testing.T, masters int) rwFixture {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	root, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("metadeploy_rollup_%d", time.Now().UnixNano())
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
	f := rwFixture{fixture: fixture{&Engine{Pool: pool}, "rollupworker", t, ctx}}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "insert into tenants(id) values($1)", f.tenant); err != nil {
			return err
		}
		_, err := metadata.SeedTenant(ctx, tx, f.tenant)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = metadata.OwnerTx(ctx, pool, f.tenant, func(tx pgx.Tx) error {
		var err error
		if f.master, err = metadata.CreateObjectTx(ctx, tx, f.tenant, metadata.ObjectInput{Name: "Master__c", Label: "Master", PluralLabel: "Masters"}); err != nil {
			return err
		}
		if _, err = metadata.CreateObjectTx(ctx, tx, f.tenant, metadata.ObjectInput{Name: "Detail__c", Label: "Detail", PluralLabel: "Details"}); err != nil {
			return err
		}
		_, err = metadata.CreateFieldTx(ctx, tx, f.tenant, metadata.FieldInput{Object: "Detail__c", Name: "Master__c", Label: "Master", Type: "MasterDetail", ReferenceTo: "Master__c"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var ids, names []string
	for i := 1; i <= masters; i++ {
		ids, names = append(ids, f.masterID(i)), append(names, fmt.Sprintf("m%d", i))
	}
	f.rwScoped(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO "+f.master.TableSQL()+"(tenant_id,id,name,owner_id) SELECT $1,u.id,u.name,'005000000000001AAA' FROM unnest($2::text[],$3::text[]) AS u(id,name)", f.tenant, ids, names)
		return err
	})
	err = metadata.OwnerTx(ctx, pool, f.tenant, func(tx pgx.Tx) error {
		var err error
		f.rollup, err = metadata.CreateFieldTx(ctx, tx, f.tenant, metadata.FieldInput{Object: "Master__c", Name: "Count__c", Label: "Count", Type: "RollupSummary",
			Summary: &metadata.Summary{Detail: "Detail__c", ForeignKey: "Master__c", Operation: "count"}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// masterID is the id of master number i; ids sort by i in byte order.
func (f rwFixture) masterID(i int) string {
	base := f.master.Prefix + fmt.Sprintf("%012d", i)
	return base + recordid.Checksum(base)
}

// rwScoped runs fn in a transaction with the fixture's tenant set.
func (f rwFixture) rwScoped(fn func(pgx.Tx) error) {
	f.t.Helper()
	if err := f.scoped(f.ctx, f.tenant, fn); err != nil {
		f.t.Fatal(err)
	}
}

// rwJob is one row of sc_setup.rollup_jobs; last is "" when no position is saved.
type rwJob struct{ id, status, last string }

// rwJobs lists the roll-up field's job rows, oldest first.
func (f rwFixture) rwJobs() []rwJob {
	f.t.Helper()
	var out []rwJob
	f.rwScoped(func(tx pgx.Tx) error {
		rows, err := tx.Query(f.ctx, "SELECT id,status,coalesce(last_id,'') FROM sc_setup.rollup_jobs WHERE tenant_id=$1 AND field_id=$2 ORDER BY created_at,id", f.tenant, f.rollup.ID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (rwJob, error) {
			var j rwJob
			return j, r.Scan(&j.id, &j.status, &j.last)
		})
		return err
	})
	return out
}

// rwLatest returns the field's newest job row.
func (f rwFixture) rwLatest() rwJob {
	f.t.Helper()
	jobs := f.rwJobs()
	if len(jobs) == 0 {
		f.t.Fatal("no roll-up job")
	}
	return jobs[len(jobs)-1]
}

// rwExpect fails unless the newest job has status and last.
func (f rwFixture) rwExpect(step, status, last string) {
	f.t.Helper()
	if j := f.rwLatest(); j.status != status || j.last != last {
		f.t.Fatalf("%s: roll-up job %+v, want status %s, last %q", step, j, status, last)
	}
}

// rwQueue queues another job for the roll-up field.
func (f rwFixture) rwQueue() {
	f.t.Helper()
	err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		_, err := metadata.QueueRollupJobTx(f.ctx, tx, f.tenant, f.rollup)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

// rwDeploy queues a deploy of the fixture object and returns its id.
func (f rwFixture) rwDeploy() string {
	f.t.Helper()
	id, err := StartDeploy(f.ctx, f.Pool, f.tenant, "fixture", objectZip(f.t), mdapi.DeployOptions{})
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

// rwDeployStatus reads a deploy job's status.
func (f rwFixture) rwDeployStatus(id string) string {
	f.t.Helper()
	r, err := DeployStatus(f.ctx, f.Pool, f.tenant, id, false)
	if err != nil {
		f.t.Fatal(err)
	}
	return r.Status
}

// rwTurn runs RunOnce and fails unless it reports want.
func (f rwFixture) rwTurn(step string, want bool) {
	f.t.Helper()
	if ran, err := f.RunOnce(f.ctx); ran != want || err != nil {
		f.t.Fatalf("%s: RunOnce = %v, %v; want %v", step, ran, err, want)
	}
}

// rwStartRun starts Run in a goroutine and returns a function that cancels
// it and waits for it to return. The same function runs at cleanup, before
// the database is dropped, if the test ends early.
func (f rwFixture) rwStartRun() func() {
	ctx, cancel := context.WithCancel(f.ctx)
	result := make(chan error, 1)
	go func() { result <- f.Run(ctx) }()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			select {
			case err := <-result:
				if !errors.Is(err, context.Canceled) {
					f.t.Errorf("Run returned %v, want context.Canceled", err)
				}
			case <-time.After(rwDeadline):
				f.t.Error("Run did not return within 30 seconds of its cancel")
			}
		})
	}
	f.t.Cleanup(stop)
	return stop
}

// rwWait polls cond every 50 ms until it holds; the deadline only a hang reaches.
func (f rwFixture) rwWait(what string, cond func() bool) {
	f.t.Helper()
	deadline := time.Now().Add(rwDeadline)
	for !cond() {
		if time.Now().After(deadline) {
			f.t.Fatalf("%s did not happen within 30 seconds", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestRollupWorkerRotation(t *testing.T) {
	f := rwSetup(t, 250) // more than rollup.BatchSize (200): two batches
	first := f.masterID(200)

	// A pending deploy and a two-batch job: deploy, batch, batch.
	d1 := f.rwDeploy()
	f.rwExpect("before", "Pending", "")
	f.rwTurn("turn 1", true)
	if s := f.rwDeployStatus(d1); s != "Succeeded" {
		t.Fatalf("turn 1: deploy %s, want Succeeded", s)
	}
	f.rwExpect("turn 1", "Pending", "")
	f.rwTurn("turn 2", true)
	f.rwExpect("turn 2", "Running", first)
	f.rwTurn("turn 3", true)
	f.rwExpect("turn 3", "Done", f.masterID(250))
	f.rwTurn("turn 4", false)

	// A second deploy queued after the first turn: deploy, batch, deploy, batch.
	f.rwQueue()
	d2 := f.rwDeploy()
	f.rwTurn("turn 5", true)
	if s := f.rwDeployStatus(d2); s == "Pending" || s == "InProgress" {
		t.Fatalf("turn 5: deploy %s, want it run", s)
	}
	f.rwExpect("turn 5", "Pending", "")
	d3 := f.rwDeploy()
	f.rwTurn("turn 6", true)
	f.rwExpect("turn 6", "Running", first)
	if s := f.rwDeployStatus(d3); s != "Pending" {
		t.Fatalf("turn 6: deploy %s, want Pending", s)
	}
	f.rwTurn("turn 7", true)
	if s := f.rwDeployStatus(d3); s == "Pending" || s == "InProgress" {
		t.Fatalf("turn 7: deploy %s, want it run", s)
	}
	f.rwExpect("turn 7", "Running", first)
	f.rwTurn("turn 8", true)
	f.rwExpect("turn 8", "Done", f.masterID(250))
	f.rwTurn("turn 9", false)
}

func TestRollupWorkerResetsRunning(t *testing.T) {
	f := rwSetup(t, 3)
	job := f.rwLatest()
	f.rwScoped(func(tx pgx.Tx) error {
		_, err := tx.Exec(f.ctx, "UPDATE sc_setup.rollup_jobs SET status='Running' WHERE tenant_id=$1 AND id=$2", f.tenant, job.id)
		return err
	})
	// A Running job is open, so a batch would take it and end it Done with or
	// without the reset. A KEY SHARE lock on the row keeps batches away (they
	// take jobs FOR UPDATE SKIP LOCKED) but lets ResetRunning's update through,
	// which changes no key column. So the job can only become Pending by the
	// reset at startup.
	hold, err := f.Pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Rollback(context.Background())
	if _, err = hold.Exec(f.ctx, "select set_config('salescompel.tenant_id',$1,true)", f.tenant); err != nil {
		t.Fatal(err)
	}
	if _, err = hold.Exec(f.ctx, "SELECT id FROM sc_setup.rollup_jobs WHERE tenant_id=$1 AND id=$2 FOR KEY SHARE", f.tenant, job.id); err != nil {
		t.Fatal(err)
	}
	stop := f.rwStartRun()
	f.rwWait("the reset of the Running job", func() bool { return f.rwLatest().status == "Pending" })
	if err = hold.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	// Released, the job resumes and ends.
	f.rwWait("the resumed job's end", func() bool { return f.rwLatest().status == "Done" })
	stop()
}

func TestRollupWorkerTenantOnly(t *testing.T) {
	f := rwSetup(t, 3)
	f.rwExpect("before", "Pending", "")
	if ran, err := f.RunOnceTenant(f.ctx, f.tenant); ran || err != nil {
		t.Fatalf("RunOnceTenant = %v, %v; want false with no deploy pending", ran, err)
	}
	f.rwExpect("after RunOnceTenant", "Pending", "")
	// The job was open all along: RunOnce runs it.
	f.rwTurn("RunOnce", true)
	f.rwExpect("after RunOnce", "Done", f.masterID(3))
}

func TestRollupWorkerDeployOnly(t *testing.T) {
	f := rwSetup(t, 3)
	id := f.rwDeploy()
	if ran, err := f.RunOnceDeploy(f.ctx); !ran || err != nil {
		t.Fatalf("RunOnceDeploy = %v, %v; want true", ran, err)
	}
	if s := f.rwDeployStatus(id); s != "Succeeded" {
		t.Fatalf("deploy %s, want Succeeded", s)
	}
	f.rwExpect("after the deploy", "Pending", "")
	if ran, err := f.RunOnceDeploy(f.ctx); ran || err != nil {
		t.Fatalf("second RunOnceDeploy = %v, %v; want false", ran, err)
	}
	f.rwExpect("after the second call", "Pending", "")
	// The job was open all along: RunOnce runs it.
	f.rwTurn("RunOnce", true)
	f.rwExpect("after RunOnce", "Done", f.masterID(3))
}

func TestRollupWorkerCleansDone(t *testing.T) {
	f := rwSetup(t, 3)
	f.rwQueue()
	jobs := f.rwJobs()
	if len(jobs) != 2 {
		t.Fatalf("%d jobs, want 2", len(jobs))
	}
	old, recent := jobs[0].id, jobs[1].id
	f.rwScoped(func(tx pgx.Tx) error {
		_, err := tx.Exec(f.ctx, `UPDATE sc_setup.rollup_jobs SET status='Done', updated_at=now()-CASE WHEN id=$2 THEN interval '31 days' ELSE interval '1 day' END
 WHERE tenant_id=$1 AND id IN ($2,$3)`, f.tenant, old, recent)
		return err
	})
	stop := f.rwStartRun()
	f.rwWait("the delete of the old Done job", func() bool {
		for _, j := range f.rwJobs() {
			if j.id == old {
				return false
			}
		}
		return true
	})
	stop()
	if jobs = f.rwJobs(); len(jobs) != 1 || jobs[0].id != recent || jobs[0].status != "Done" {
		t.Fatalf("jobs %+v, want only the recent Done job %s", jobs, recent)
	}
}
