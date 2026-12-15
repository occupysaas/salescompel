package rollup_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/contract"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
	"salescompel/internal/rollup"
	"salescompel/internal/validation"
)

func TestRollupJobRunsToEnd(t *testing.T) {
	pool := jobDB(t)
	f := newJobTenant(t, pool, "runs", 450, defaultAmounts)
	count := f.rollup("Count__c", "count", "")
	batches := 0
	defer rollup.SetAfterBatch(func() { batches++ })()
	if err := rollup.RunToEnd(f.ctx, pool, f.tenant, count.ID); err != nil {
		t.Fatal(err)
	}
	if batches != 3 {
		t.Errorf("%d batches for 450 masters, want 3", batches)
	}
	f.check(count, 1, 450, f.count)
	if j := f.onlyJob(count); j.status != "Done" || j.last() != f.id(450) {
		t.Errorf("job %q at %q, want Done at %q", j.status, j.last(), f.id(450))
	}
}

func TestRollupJobResume(t *testing.T) {
	pool := jobDB(t)
	f := newJobTenant(t, pool, "resume", 450, defaultAmounts)
	count := f.rollup("Count__c", "count", "")
	if ran, err := rollup.RunBatch(f.ctx, pool, f.tenant); err != nil || !ran {
		t.Fatalf("RunBatch ran %v: %v", ran, err)
	}
	if j := f.onlyJob(count); j.status != "Running" || j.last() != f.id(200) {
		t.Fatalf("job %q at %q after one batch, want Running at %q", j.status, j.last(), f.id(200))
	}
	f.set(count, 1, "999")
	if err := rollup.ResetRunning(f.ctx, pool); err != nil {
		t.Fatal(err)
	}
	if j := f.onlyJob(count); j.status != "Pending" || j.last() != f.id(200) {
		t.Fatalf("job %q at %q after ResetRunning, want Pending at %q", j.status, j.last(), f.id(200))
	}
	if err := rollup.RunToEnd(f.ctx, pool, f.tenant, count.ID); err != nil {
		t.Fatal(err)
	}
	if v := f.value(count, 1); v != "999" {
		t.Errorf("master 1 reads %q: the job did not resume after its saved id", v)
	}
	f.check(count, 2, 450, f.count)
	if j := f.onlyJob(count); j.status != "Done" {
		t.Errorf("job %q, want Done", j.status)
	}
}

func TestRollupJobSuperseded(t *testing.T) {
	pool := jobDB(t)
	f := newJobTenant(t, pool, "superseded", 450, defaultAmounts)
	count := f.rollup("Count__c", "count", "")
	if ran, err := rollup.RunBatch(f.ctx, pool, f.tenant); err != nil || !ran {
		t.Fatalf("RunBatch ran %v: %v", ran, err)
	}
	first := f.onlyJob(count)
	// As if the field had changed since the first job was queued.
	f.exec("UPDATE sc_setup.rollup_jobs SET definition=$3::jsonb WHERE tenant_id=$1 AND id=$2", f.tenant, first.id,
		`{"detail":"Detail__c","foreignKey":"Master__c","operation":"sum","field":"Amount__c"}`)
	var second string
	f.scoped(func(tx pgx.Tx) error {
		var err error
		second, err = metadata.QueueRollupJobTx(f.ctx, tx, f.tenant, count)
		return err
	})
	f.set(count, 1, "999")
	f.set(count, 300, "999")
	batches := 0
	defer rollup.SetAfterBatch(func() { batches++ })()
	if err := rollup.RunToEnd(f.ctx, pool, f.tenant, count.ID); err != nil {
		t.Fatal(err)
	}
	if batches != 3 {
		t.Errorf("%d batches, want 3: the second job's only", batches)
	}
	jobs := f.jobs(count)
	if len(jobs) != 2 || jobs[0].id != first.id || jobs[1].id != second {
		t.Fatalf("jobs %+v", jobs)
	}
	if jobs[0].status != "Done" || jobs[0].last() != f.id(200) {
		t.Errorf("first job %q at %q, want Done at %q", jobs[0].status, jobs[0].last(), f.id(200))
	}
	if jobs[1].status != "Done" || jobs[1].last() != f.id(450) {
		t.Errorf("second job %q at %q, want Done at %q", jobs[1].status, jobs[1].last(), f.id(450))
	}
	f.check(count, 1, 450, f.count)
}

func TestRollupJobFailed(t *testing.T) {
	pool := jobDB(t)
	amounts := func(i int) []string {
		if i == 1 {
			return []string{"900000000000000000", "900000000000000000"}
		}
		return []string{"7"}
	}
	f := newJobTenant(t, pool, "failed", 3, amounts)
	sum := f.rollup("Sum__c", "sum", "Amount__c")
	count := f.rollup("Count__c", "count", "")
	if err := rollup.RunToEnd(f.ctx, pool, f.tenant, sum.ID); err == nil {
		t.Fatal("RunToEnd of an overflowing sum returned no error")
	}
	if j := f.onlyJob(sum); j.status != "Failed" || j.err == "" {
		t.Errorf("sum job %q with error %q, want Failed with its text", j.status, j.err)
	}
	status, err := rollup.Status(f.ctx, pool, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	if status[sum.ID] != "failed" {
		t.Errorf("status of the sum %q, want failed", status[sum.ID])
	}
	if err = rollup.RunToEnd(f.ctx, pool, f.tenant, count.ID); err != nil {
		t.Fatal(err)
	}
	if j := f.onlyJob(count); j.status != "Done" {
		t.Errorf("count job %q, want Done", j.status)
	}
	f.check(count, 1, 3, f.count)
	f.exec("DELETE FROM "+f.detail.TableSQL()+" WHERE tenant_id=$1 AND id=$2", f.tenant, f.details[1][0])
	if err = rollup.Recalculate(f.ctx, pool, f.tenant, "master__c", "SUM__C"); err != nil {
		t.Fatal(err)
	}
	if status, err = rollup.Status(f.ctx, pool, f.tenant); err != nil {
		t.Fatal(err)
	}
	if len(status) != 0 {
		t.Errorf("status after the repair %v, want none", status)
	}
	want := map[int]string{1: "900000000000000000", 2: "7", 3: "7"}
	f.check(sum, 1, 3, func(i int) string { return want[i] })
}

func TestRollupJobRetriesPassingError(t *testing.T) {
	pool := jobDB(t)
	f := newJobTenant(t, pool, "passing", 5, defaultAmounts)
	count := f.rollup("Count__c", "count", "")
	faults := 1
	defer rollup.SetBatchFault(func() error {
		if faults > 0 {
			faults--
			return &pgconn.PgError{Code: "40P01"}
		}
		return nil
	})()
	if ran, err := rollup.RunBatch(f.ctx, pool, f.tenant); err != nil || !ran {
		t.Fatalf("RunBatch ran %v: %v", ran, err)
	}
	if j := f.onlyJob(count); j.status != "Pending" || j.lastID != nil {
		t.Fatalf("job %q at %v after a deadlock, want Pending with no position", j.status, j.lastID)
	}
	faults = 1
	if err := rollup.RunToEnd(f.ctx, pool, f.tenant, count.ID); err != nil {
		t.Fatal(err)
	}
	if faults != 0 {
		t.Fatal("the fault was not reached")
	}
	if j := f.onlyJob(count); j.status != "Done" {
		t.Errorf("job %q, want Done", j.status)
	}
	f.check(count, 1, 5, f.count)
}

func TestRollupJobCleanDone(t *testing.T) {
	pool := jobDB(t)
	var fixtures []*jobFixture
	for _, tenant := range []string{"cleanA", "cleanB"} {
		f := newJobTenant(t, pool, tenant, 1, defaultAmounts)
		count := f.rollup("Count__c", "count", "")
		f.exec("DELETE FROM sc_setup.rollup_jobs WHERE tenant_id=$1", tenant)
		for _, r := range []struct{ id, status, age string }{
			{"done-old", "Done", "31 days"}, {"done-new", "Done", "0 days"}, {"failed-old", "Failed", "31 days"}, {"pending-old", "Pending", "31 days"},
		} {
			f.exec("INSERT INTO sc_setup.rollup_jobs(tenant_id,id,field_id,definition,status,created_at,updated_at) VALUES($1,$2,$3,'{}'::jsonb,$4,now()-$5::interval,now()-$5::interval)",
				tenant, r.id, count.ID, r.status, r.age)
		}
		fixtures = append(fixtures, f)
	}
	if err := rollup.CleanDone(t.Context(), pool, time.Now().Add(-30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, f := range fixtures {
		rows, err := pool.Query(f.ctx, "SELECT id FROM sc_setup.rollup_jobs WHERE tenant_id=$1 ORDER BY id", f.tenant)
		if err != nil {
			t.Fatal(err)
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(ids)
		if want := []string{"done-new", "failed-old", "pending-old"}; !reflect.DeepEqual(ids, want) {
			t.Errorf("%s keeps %v, want %v", f.tenant, ids, want)
		}
	}
}

func TestRollupJobTenantRotation(t *testing.T) {
	pool := jobDB(t)
	one := func(i int) []string { return []string{"1"} }
	// Byte order puts "rotB" before "rota"; the test database's en_US
	// collation puts it after, so the rotation must not follow the collation.
	a := newJobTenant(t, pool, "rotB", 201, one)
	b := newJobTenant(t, pool, "rota", 201, one)
	ca := a.rollup("Count__c", "count", "")
	cb := b.rollup("Count__c", "count", "")
	for _, step := range []struct{ after, want string }{{"", "rotB"}, {"rotB", "rota"}, {"rota", "rotB"}} {
		got, ran, err := rollup.RunNext(t.Context(), pool, step.after)
		if err != nil || !ran || got != step.want {
			t.Fatalf("RunNext(%q) = %q, %v, %v; want %q", step.after, got, ran, err, step.want)
		}
	}
	if j := a.onlyJob(ca); j.status != "Done" {
		t.Errorf("rotB job %q after two batches, want Done", j.status)
	}
	if j := b.onlyJob(cb); j.status != "Running" {
		t.Errorf("rota job %q after one batch, want Running", j.status)
	}
	a.exec("UPDATE sc_setup.rollup_jobs SET status='Running' WHERE tenant_id IN ('rotB','rota')")
	if err := rollup.ResetRunning(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	for _, j := range []jobRow{a.onlyJob(ca), b.onlyJob(cb)} {
		if j.status != "Pending" {
			t.Errorf("job %s %q after ResetRunning, want Pending", j.id, j.status)
		}
	}
}

func TestRollupJobSkipsMasterRule(t *testing.T) {
	pool := jobDB(t)
	f := newJobTenant(t, pool, "rule", 3, defaultAmounts)
	count := f.rollup("Count__c", "count", "")
	var problems []formula.Problem
	err := metadata.OwnerTx(f.ctx, pool, f.tenant, func(tx pgx.Tx) error {
		snapshot, err := metadata.Load(f.ctx, tx, f.tenant)
		if err != nil {
			return err
		}
		problems, err = validation.Save(f.ctx, tx, &snapshot, f.tenant, f.user, validation.Rule{Object: "Master__c", Name: "Count_Limit",
			Formula: "Count__c > 1", Message: "Too many details", Active: true})
		return err
	})
	if err != nil || len(problems) > 0 {
		t.Fatalf("save the rule: %v, problems %+v", err, problems)
	}
	if err = rollup.RunToEnd(f.ctx, pool, f.tenant, count.ID); err != nil {
		t.Fatal(err)
	}
	if j := f.onlyJob(count); j.status != "Done" {
		t.Errorf("job %q, want Done", j.status)
	}
	f.check(count, 1, 3, f.count)
	// The rule is active: master 2 (three details) now breaks it on its own
	// update.
	var api *contract.APIError
	if err = f.updateMaster(f.ctx, 2, "renamed"); !errors.As(err, &api) || api.Code != contract.ValidationException {
		t.Errorf("update of a master that breaks the rule: %v", err)
	}
}

func TestRollupJobStatus(t *testing.T) {
	pool := jobDB(t)
	f := newJobTenant(t, pool, "status", 1, defaultAmounts)
	pending := f.rollup("Pend__c", "count", "")
	running := f.rollup("Run__c", "count", "")
	done := f.rollup("Done__c", "count", "")
	failed := f.rollup("Fail__c", "count", "")
	f.exec("DELETE FROM sc_setup.rollup_jobs WHERE tenant_id=$1", f.tenant)
	rows := []struct {
		field  metadata.Field
		status string
	}{
		{pending, "Pending"}, {running, "Running"}, {running, "Failed"}, {done, "Done"}, {failed, "Failed"}, {failed, "Done"},
	}
	for i, r := range rows {
		f.exec("INSERT INTO sc_setup.rollup_jobs(tenant_id,id,field_id,definition,status) VALUES($1,$2,$3,'{}'::jsonb,$4)", f.tenant, "job"+string(rune('a'+i)), r.field.ID, r.status)
	}
	var got map[string]string
	f.scoped(func(tx pgx.Tx) error {
		var err error
		got, err = rollup.Status(f.ctx, tx, f.tenant)
		return err
	})
	want := map[string]string{pending.ID: "calculating", running.ID: "calculating", failed.ID: "failed"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("status %v, want %v", got, want)
	}
}

func TestRollupJobPassingErrorLimit(t *testing.T) {
	pool := jobDB(t)
	f := newJobTenant(t, pool, "passlimit", 3, defaultAmounts)
	count := f.rollup("Count__c", "count", "")
	tries := 0
	defer rollup.SetBatchFault(func() error {
		tries++
		return &pgconn.PgError{Code: "40P01"}
	})()
	err := rollup.RunToEnd(f.ctx, pool, f.tenant, count.ID)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "40P01" {
		t.Fatalf("RunToEnd returned %v, want the deadlock", err)
	}
	if tries != 5 {
		t.Errorf("RunToEnd tried %d times, want 5", tries)
	}
	if j := f.onlyJob(count); j.status != "Pending" || j.lastID != nil || j.err != "" {
		t.Errorf("job %+v after passing errors, want Pending with no position and no error", j)
	}
}

func TestRollupJobRunBatchFailed(t *testing.T) {
	pool := jobDB(t)
	f := newJobTenant(t, pool, "batchfail", 3, defaultAmounts)
	count := f.rollup("Count__c", "count", "")
	defer rollup.SetBatchFault(func() error { return errors.New("batch broke") })()
	if ran, err := rollup.RunBatch(f.ctx, pool, f.tenant); err != nil || !ran {
		t.Fatalf("RunBatch ran %v: %v", ran, err)
	}
	if j := f.onlyJob(count); j.status != "Failed" || j.err != "batch broke" || j.lastID != nil {
		t.Errorf("job %+v, want Failed with the batch's error", j)
	}
	tx, err := pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	status, err := rollup.Status(f.ctx, tx, f.tenant)
	if err != nil || status[count.ID] != "failed" {
		t.Errorf("Status %v: %v, want failed", status, err)
	}
	if ran, err := rollup.RunBatch(f.ctx, pool, f.tenant); err != nil || ran {
		t.Errorf("RunBatch after the failure ran %v: %v, want no open job", ran, err)
	}
}
