package metadeploy

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"log"
	"salescompel/internal/credkeys"
	"salescompel/internal/mdapi"
	"time"
)

type Engine struct {
	Pool  *pgxpool.Pool
	Clock func() time.Time
	// Keys seal a legacy Named Credential password on deploy (D104-05). nil
	// means no keys: a deploy that carries a password fails that component,
	// and validation (Check, the dry run) is the same either way.
	Keys *credkeys.Ring
	// last is the tenant whose job ran most recently. RunOnceDeploy starts after it,
	// so a tenant that always has work cannot starve the others. One goroutine
	// drives an Engine.
	last string
	// rollupTurn is set after RunOnce ran a deploy job, so the next RunOnce
	// runs a roll-up batch first if one is open (rollup_worker.go).
	rollupTurn bool
	// lastRollup is the tenant whose roll-up batch ran most recently. The next
	// batch starts after it, so one tenant's roll-ups cannot starve the others.
	lastRollup string
}

func (e *Engine) now() time.Time {
	if e.Clock != nil {
		return e.Clock()
	}
	return time.Now().UTC()
}

type job struct {
	tenant, id, user, kind string
	options                []byte
	zip                    []byte
	opts                   mdapi.DeployOptions
	// hold is the job's hold_outbound (D98-04).
	hold bool
}

func (e *Engine) tenants(ctx context.Context) ([]string, error) {
	rows, err := e.Pool.Query(ctx, "select id from public.tenants order by id")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
func (e *Engine) scoped(ctx context.Context, tenant string, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, e.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			return err
		}
		return fn(tx)
	})
}

// RunOnceDeploy runs the next pending deploy, retrieve, flow-activation,
// assignment-activation, or workflow-activation job of any tenant and never a roll-up batch. Data
// loads use it, so a load never runs other tenants' roll-up batches.
func (e *Engine) RunOnceDeploy(ctx context.Context) (bool, error) {
	tenants, err := e.tenants(ctx)
	if err != nil {
		return false, err
	}
	start := 0
	for i, tenant := range tenants {
		if tenant > e.last {
			start = i
			break
		}
	}
	tenants = append(tenants[start:len(tenants):len(tenants)], tenants[:start]...)
	for _, tenant := range tenants {
		j, ok, err := e.claim(ctx, tenant)
		if err != nil {
			return false, err
		}
		if !ok {
			continue
		}
		e.last = tenant
		return true, e.execute(ctx, j)
	}
	return false, nil
}

// RunOnceTenant runs the next pending job of one tenant only. It never claims
// another tenant's job, so a caller that serves one tenant (export) cannot
// leave someone else's job interrupted. It runs no roll-up batch.
func (e *Engine) RunOnceTenant(ctx context.Context, tenant string) (bool, error) {
	j, ok, err := e.claim(ctx, tenant)
	if err != nil || !ok {
		return false, err
	}
	return true, e.execute(ctx, j)
}

// claim marks the tenant's oldest pending job InProgress, unless one already is.
func (e *Engine) claim(ctx context.Context, tenant string) (job, bool, error) {
	j := job{tenant: tenant}
	err := e.scoped(ctx, tenant, func(tx pgx.Tx) error {
		// Serialise claims for each tenant, including when another worker is draining.
		if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(35005,hashtext($1))", tenant); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `UPDATE sc_setup.metadata_jobs SET status='InProgress',started_at=$2 WHERE tenant_id=$1 AND id=(SELECT id FROM sc_setup.metadata_jobs WHERE tenant_id=$1 AND status='Pending' AND NOT EXISTS(SELECT FROM sc_setup.metadata_jobs WHERE tenant_id=$1 AND status='InProgress') ORDER BY created_at,id LIMIT 1) RETURNING id,created_by,zip,options,kind,hold_outbound`, tenant, e.now()).Scan(&j.id, &j.user, &j.zip, &j.options, &j.kind, &j.hold)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return j, false, nil
	}
	return j, err == nil, err
}

// execute runs a claimed job. A panic in a validator or generator fails that
// job and leaves the worker running for every other tenant.
func (e *Engine) execute(ctx context.Context, j job) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("metadata worker: job %s panicked: %v", j.id, recovered)
			err = e.fail(ctx, j)
		}
	}()
	if j.kind == "flow-activation" {
		return e.runFlowActivation(ctx, j)
	}
	if j.kind == "assignment-activation" {
		return e.runAssignmentActivation(ctx, j)
	}
	if j.kind == "workflow-activation" {
		return e.runWorkflowActivation(ctx, j)
	}
	if j.kind == "retrieve" {
		return e.runRetrieve(ctx, j)
	}
	if err := json.Unmarshal(j.options, &j.opts); err != nil {
		return err
	}
	r, completed := e.deploy(ctx, j)
	if !completed {
		err = e.scoped(ctx, j.tenant, func(tx pgx.Tx) error { return e.finish(ctx, tx, j, r) })
	}
	return err
}

// fail marks a job Failed after an internal error.
func (e *Engine) fail(ctx context.Context, j job) error {
	if j.kind == "flow-activation" {
		return e.finishFlowActivation(ctx, j, FlowActivation{Done: true, Outcome: FlowFailed})
	}
	if j.kind == "assignment-activation" {
		return e.finishAssignmentActivation(ctx, j, AssignmentActivation{Done: true, Outcome: AssignmentFailed})
	}
	if j.kind == "workflow-activation" {
		return e.finishWorkflowActivation(ctx, j, WorkflowActivation{Done: true, Outcome: WorkflowFailed})
	}
	if j.kind == "retrieve" {
		r := mdapi.RetrieveResult{Done: true, Status: "Failed", ErrorMessage: "The retrieval failed: internal error"}
		return e.scoped(ctx, j.tenant, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "update sc_setup.metadata_jobs set status=$3,result=$4,zip=NULL,completed_at=$5 where tenant_id=$1 and id=$2", j.tenant, j.id, r.Status, r, e.now())
			return err
		})
	}
	r := mdapi.DeployResult{Done: true, Status: "Failed", ErrorMessage: "The deployment failed: internal error", Details: details()}
	return e.scoped(ctx, j.tenant, func(tx pgx.Tx) error { return e.finish(ctx, tx, j, r) })
}

func (e *Engine) finish(ctx context.Context, q Querier, j job, r mdapi.DeployResult) error {
	_, err := q.Exec(ctx, `UPDATE sc_setup.metadata_jobs SET status=$3,result=$4,completed_at=$5,state_detail=NULL,zip=NULL WHERE tenant_id=$1 AND id=$2`, j.tenant, j.id, r.Status, r, e.now())
	return err
}

func (e *Engine) Run(ctx context.Context) error {
	listener, err := e.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	// Session locks and LISTEN registrations must never return to the pool.
	conn := listener.Hijack()
	defer conn.Close(context.Background())
	var exclusive bool
	if err := conn.QueryRow(ctx, "select pg_try_advisory_lock(35005,0)").Scan(&exclusive); err != nil {
		return err
	}
	if !exclusive {
		return errors.New("metadata worker is already running")
	}
	if _, err = conn.Exec(ctx, "LISTEN sc_metadata_jobs"); err != nil {
		return err
	}
	tenants, err := e.tenants(ctx)
	if err != nil {
		return err
	}
	for _, tenant := range tenants {
		err = e.scoped(ctx, tenant, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE sc_setup.metadata_jobs SET status='Failed',result=jsonb_build_object('done',true,'errorMessage',CASE WHEN kind='retrieve' THEN 'The retrieval was interrupted' WHEN kind='flow-activation' THEN 'The flow activation was interrupted' WHEN kind='workflow-activation' THEN 'The workflow rule activation was interrupted' WHEN kind='assignment-activation' THEN 'The assignment rule activation was interrupted' ELSE 'The deployment was interrupted' END),state_detail=NULL,zip=NULL,completed_at=$2 WHERE tenant_id=$1 AND status='InProgress'`, tenant, e.now()); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "DELETE FROM sc_setup.metadata_jobs WHERE tenant_id=$1 AND completed_at<$2", tenant, e.now().AddDate(0, 0, -30))
			return err
		})
		if err != nil {
			return err
		}
	}
	if err := e.startRollups(ctx); err != nil {
		return err
	}
	nextCleanup := e.now().Add(24 * time.Hour)
	for ctx.Err() == nil {
		if !e.now().Before(nextCleanup) {
			if err := e.cleanup(ctx); err != nil {
				return err
			}
			nextCleanup = e.now().Add(24 * time.Hour)
		}
		ran, err := e.RunOnce(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// One failing job or a database blip must not stop every tenant's jobs.
			log.Printf("metadata worker: %v", err)
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
			continue
		}
		if ran {
			continue
		}
		wait, cancel := context.WithTimeout(ctx, time.Second)
		_, err = conn.WaitForNotification(wait)
		cancel()
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
	}
	return ctx.Err()
}

func (e *Engine) cleanup(ctx context.Context) error {
	tenants, err := e.tenants(ctx)
	if err != nil {
		return err
	}
	for _, tenant := range tenants {
		if err := e.scoped(ctx, tenant, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "DELETE FROM sc_setup.metadata_jobs WHERE tenant_id=$1 AND completed_at<$2", tenant, e.now().AddDate(0, 0, -30))
			return err
		}); err != nil {
			return err
		}
	}
	return e.cleanRollups(ctx)
}
