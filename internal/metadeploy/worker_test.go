package metadeploy

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"salescompel/internal/mdapi"
	"strings"
	"testing"
	"time"
)

func TestDeployJobLifecycle(t *testing.T) {
	f := setup(t)
	p, e := pgxpool.New(f.ctx, os.Getenv("TEST_RECORDS_URL"))
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	tx, e := p.Begin(f.ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(f.ctx)
	if _, e = tx.Exec(f.ctx, "select set_config('salescompel.tenant_id',$1,true)", f.tenant); e != nil {
		t.Fatal(e)
	}
	id, e := StartDeploy(f.ctx, tx, f.tenant, "fixture", objectZip(t), mdapi.DeployOptions{})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = DeployStatus(f.ctx, tx, "elsewhere", id, true); !errors.Is(e, ErrNotFound) {
		t.Fatal(e)
	}
	r, e := DeployStatus(f.ctx, tx, f.tenant, id, true)
	if e != nil || r.Status != "Pending" {
		t.Fatal(r, e)
	}
	if e = tx.Commit(f.ctx); e != nil {
		t.Fatal(e)
	}
	original := appliers["CustomObject"]
	defer RegisterApplier("CustomObject", original)
	RegisterApplier("CustomObject", validator(func(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
		r, e := DeployStatus(ctx, f.Pool, f.tenant, id, true)
		if e != nil || r.StateDetail != "Processing Type: CustomObject" || r.Status != "InProgress" || r.Details.ComponentSuccesses == nil || r.Details.ComponentFailures == nil {
			t.Fatal(r, e)
		}
		return original.Validate(ctx, s, c)
	}))
	if ran, e := f.RunOnceDeploy(f.ctx); !ran || e != nil {
		t.Fatal(ran, e)
	}
	r, e = DeployStatus(f.ctx, f.Pool, f.tenant, id, true)
	if e != nil || !r.Success {
		t.Fatal(r, e)
	}
	if _, e = f.Pool.Exec(f.ctx, "update sc_setup.metadata_jobs set status='InProgress' where tenant_id=$1 and id=$2", f.tenant, id); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(f.ctx, 2*time.Second)
	defer cancel()
	if err := f.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	r, e = DeployStatus(f.ctx, f.Pool, f.tenant, id, true)
	if e != nil || r.Status != "Failed" || r.ErrorMessage != "The deployment was interrupted" {
		t.Fatal(r, e)
	}
}
func TestDeployConcurrentTenants(t *testing.T) {
	a := setup(t)
	b := setup(t)
	var fields strings.Builder
	for i := 0; i < 50; i++ {
		fields.WriteString(fieldXML(fmt.Sprintf("Column%d__c", i), "Text", "<length>80</length>"))
	}
	az := archive(t, map[string]string{"objects/Many__c.object": "<CustomObject><label>Many</label><pluralLabel>Many</pluralLabel>" + fields.String() + "</CustomObject>"})
	bz := archive(t, map[string]string{"objects/Account.object": "<CustomObject>" + fieldXML("Other__c", "Text", "<length>80</length>") + "</CustomObject>"})
	aid, e := StartDeploy(a.ctx, a.Pool, a.tenant, "fixture", az, mdapi.DeployOptions{})
	if e != nil {
		t.Fatal(e)
	}
	bid, e := StartDeploy(b.ctx, b.Pool, b.tenant, "fixture", bz, mdapi.DeployOptions{})
	if e != nil {
		t.Fatal(e)
	}
	writer, e := pgxpool.New(b.ctx, os.Getenv("TEST_RECORDS_URL"))
	if e != nil {
		t.Fatal(e)
	}
	defer writer.Close()
	type write struct{ start, end time.Time }
	type measurement struct {
		writes []write
		err    error
	}
	stop := make(chan struct{})
	done := make(chan measurement, 1)
	go func() {
		var m measurement
		for i := 0; ; i++ {
			select {
			case <-stop:
				done <- m
				return
			default:
			}
			w := write{start: time.Now()}
			err := pgx.BeginFunc(b.ctx, writer, func(tx pgx.Tx) error {
				if _, err := tx.Exec(b.ctx, "select set_config('salescompel.tenant_id',$1,true),pg_advisory_xact_lock_shared(739102)", b.tenant); err != nil {
					return err
				}
				_, err := tx.Exec(b.ctx, "insert into accounts(tenant_id,id,name,owner_id) values($1,$2,'Account','005000000000001AAA')", b.tenant, fmt.Sprintf("001%012dAAA", i))
				return err
			})
			w.end = time.Now()
			m.writes = append(m.writes, w)
			if err != nil {
				m.err = err
				done <- m
				return
			}
		}
	}()
	cfg := a.Pool.Config()
	timer := &ownerTimer{}
	cfg.ConnConfig.Tracer = timer
	measured, err := pgxpool.NewWithConfig(a.ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer measured.Close()
	a.Engine = &Engine{Pool: measured}
	time.Sleep(100 * time.Millisecond) // B is already writing when A starts
	ran, e := a.RunOnceDeploy(a.ctx)
	close(stop)
	m := <-done
	if !ran || e != nil {
		t.Fatal(ran, e)
	}
	if ran, e = b.RunOnceDeploy(b.ctx); !ran || e != nil {
		t.Fatal(ran, e)
	}
	held := timer.released.Sub(timer.acquired)
	// The 5 s ceilings are opt-in (TIMING_TESTS=1): a slow runner can only
	// stretch the hold, never break the lock's correctness checked here.
	timing := os.Getenv("TIMING_TESTS") == "1"
	if timer.locks != 1 || timer.acquired.IsZero() || held <= 0 || (timing && held >= 5*time.Second) || m.err != nil {
		t.Fatal("locks", timer.locks, "held", held, m.err)
	}
	// The exclusive catalog lock is one span. Writes that started before it
	// finished at once; a write in flight when it was taken waited for the
	// release (at least half the hold) and then finished, within the ceiling.
	// Writes are serial, so one write spans the lock.
	before, during := 0, 0
	for _, w := range m.writes {
		if timing && w.end.Sub(w.start) >= 5*time.Second {
			t.Fatal("write took", w.end.Sub(w.start))
		}
		if w.start.Before(timer.acquired) && w.end.Before(timer.acquired.Add(50*time.Millisecond)) {
			before++
		}
		if w.start.Before(timer.released) && !w.end.Before(timer.released) && w.end.Sub(w.start) >= held/2 {
			during++
		}
	}
	if before == 0 || during == 0 {
		t.Fatal("B writes did not overlap A's lock", before, during, len(m.writes))
	}
	for _, v := range []struct {
		fixture
		id string
	}{{a, aid}, {b, bid}} {
		r, e := DeployStatus(v.ctx, v.Pool, v.tenant, v.id, true)
		if e != nil || !r.Success {
			t.Fatal(r, e)
		}
	}
	t.Logf("A OwnerTx lock hold %v, %d B writes before, %d during", held, before, during)
}

// ownerTimer records every acquisition of the exclusive catalog lock and the
// commit that releases it. Only tenant A uses this pool.
type ownerTimer struct {
	acquired, released time.Time
	locks              int
	open               bool
}
type queryText struct{}

func (t *ownerTimer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, queryText{}, d.SQL)
}
func (t *ownerTimer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	sql, _ := ctx.Value(queryText{}).(string)
	if d.Err != nil {
		return
	}
	if strings.Contains(sql, "pg_advisory_xact_lock(739102)") {
		t.locks++
		if t.acquired.IsZero() {
			t.acquired = time.Now()
		}
		t.open = true
	} else if sql == "commit" && t.open {
		t.released = time.Now()
		t.open = false
	}
}

func TestRunOnceTenantLeavesOtherTenantsAlone(t *testing.T) {
	a := setup(t)
	b := setup(t)
	bid, e := StartDeploy(b.ctx, b.Pool, b.tenant, "fixture", objectZip(t), mdapi.DeployOptions{})
	if e != nil {
		t.Fatal(e)
	}
	// Later tests' RunOnce must not pick up the job left Pending here.
	t.Cleanup(func() { b.Pool.Exec(b.ctx, "delete from sc_setup.metadata_jobs where tenant_id=$1", b.tenant) })
	if ran, e := a.RunOnceTenant(a.ctx, a.tenant); ran || e != nil {
		t.Fatal("ran with no job of its own", ran, e)
	}
	aid, e := StartDeploy(a.ctx, a.Pool, a.tenant, "fixture", objectZip(t), mdapi.DeployOptions{})
	if e != nil {
		t.Fatal(e)
	}
	if ran, e := a.RunOnceTenant(a.ctx, a.tenant); !ran || e != nil {
		t.Fatal(ran, e)
	}
	if r, e := DeployStatus(a.ctx, a.Pool, a.tenant, aid, false); e != nil || !r.Success {
		t.Fatal(r, e)
	}
	if r, e := DeployStatus(b.ctx, b.Pool, b.tenant, bid, false); e != nil || r.Status != "Pending" {
		t.Fatal("other tenant's job was touched", r, e)
	}
}
