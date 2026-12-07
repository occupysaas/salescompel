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
	if ran, e := f.RunOnce(f.ctx); !ran || e != nil {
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
	type measurement struct {
		max time.Duration
		err error
	}
	done := make(chan measurement, 1)
	go func() {
		var maxWait time.Duration
		for i := 0; i < 200; i++ {
			start := time.Now()
			err := pgx.BeginFunc(b.ctx, writer, func(tx pgx.Tx) error {
				if _, err := tx.Exec(b.ctx, "select set_config('salescompel.tenant_id',$1,true),pg_advisory_xact_lock_shared(739102)", b.tenant); err != nil {
					return err
				}
				_, err := tx.Exec(b.ctx, "insert into accounts(tenant_id,id,name,owner_id) values($1,$2,'Account','005000000000001AAA')", b.tenant, fmt.Sprintf("001%012dAAA", i))
				return err
			})
			maxWait = max(maxWait, time.Since(start))
			if err != nil {
				done <- measurement{maxWait, err}
				return
			}
		}
		done <- measurement{maxWait, nil}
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
	ran, e := a.RunOnce(a.ctx)
	elapsed := timer.held
	if !ran || e != nil {
		t.Fatal(ran, e)
	}
	if ran, e = b.RunOnce(b.ctx); !ran || e != nil {
		t.Fatal(ran, e)
	}
	m := <-done
	if elapsed <= 0 || elapsed >= 5*time.Second || m.max >= 5*time.Second || m.err != nil {
		t.Fatal(elapsed, m)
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
	t.Logf("A OwnerTx lock hold %v, B maximum write %v", elapsed, m.max)
}

// ownerTimer measures the interval from acquisition of the exclusive catalog
// lock through the commit that releases it. Only tenant A uses this pool.
type ownerTimer struct {
	start time.Time
	held  time.Duration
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
		t.start = time.Now()
	} else if sql == "commit" && !t.start.IsZero() {
		t.held = time.Since(t.start)
		t.start = time.Time{}
	}
}
