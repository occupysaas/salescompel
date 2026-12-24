package bulk

import (
	"context"
	"errors"
	"log"

	"github.com/jackc/pgx/v5"
)

// Serial 1.0 jobs: every batch row is created held (options hold=true), and
// the worker's claim skips held rows. A batch is released when no sibling is
// active, oldest first. The advisory lock serializes releases for one parent
// without introducing a row-lock order problem; the child row is locked with
// SKIP LOCKED, so a promote never waits for a batch another transaction is
// working on.

// v1LockParent serializes promotion for one 1.0 job in tx.
func v1LockParent(ctx context.Context, tx pgx.Tx, parent string) error {
	_, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", "bulk1:"+parent)
	return e
}

// v1AfterRun releases the next serial batch after one ended. The caller runs
// it after the worker's run transaction committed.
func (s *Service) v1AfterRun(ctx context.Context, j Job) {
	parent, ok := j.v1Parent()
	if !ok {
		return
	}
	if e := s.v1Promote(ctx, j.Tenant, parent); e != nil && ctx.Err() == nil {
		log.Printf("bulk 1.0: promoting the next batch of job %s: %v", parent, e)
	}
}

// v1Promote releases the oldest held batch of parent when no sibling is
// active, and closes the parent when it is closed and every batch ended.
func (s *Service) v1Promote(ctx context.Context, tenant, parent string) error {
	return s.tenantTx(ctx, tenant, func(tx pgx.Tx) error {
		if e := v1LockParent(ctx, tx, parent); e != nil {
			return e
		}
		pj, e := loadJob(ctx, tx, tenant, parent, false)
		if e != nil {
			return e
		}
		if pj.State == StateAborted || pj.State == StateFailed {
			return nil // an abort owns the held batches
		}
		// A batch ended, was added or the job was closed: keep the parent's
		// modstamp current so housekeeping does not take it for abandoned.
		if pj.State == StateOpen {
			if _, e := tx.Exec(ctx, "UPDATE sc_bulk.jobs SET system_modstamp=$3 WHERE tenant_id=$1 AND id=$2", tenant, parent, s.now()); e != nil {
				return e
			}
		}
		var id string
		e = tx.QueryRow(ctx, `SELECT id FROM sc_bulk.jobs WHERE tenant_id=$1 AND options->>'parent'=$2
 AND options->>'hold'='true' AND state='UploadComplete' ORDER BY (options->>'seq')::int,id LIMIT 1 FOR UPDATE SKIP LOCKED`, tenant, parent).Scan(&id)
		if errors.Is(e, pgx.ErrNoRows) {
			return s.v1MaybeClose(ctx, tx, tenant, parent)
		} else if e != nil {
			return e
		}
		n, e := v1ChildCount(ctx, tx, tenant, parent, true, id)
		if e != nil {
			return e
		}
		if n > 0 {
			return nil // a sibling is running; the held batch waits
		}
		if e = v1SetHold(ctx, tx, tenant, id, false); e != nil {
			return e
		}
		return s.v1MaybeClose(ctx, tx, tenant, parent)
	})
}

// v1MaybeClose ends a closed 1.0 job whose last batch ended. It takes no
// parent row lock: an abort racing it keeps its state (the guarded update
// fails and is accepted).
func (s *Service) v1MaybeClose(ctx context.Context, tx pgx.Tx, tenant, parent string) error {
	pj, e := loadJob(ctx, tx, tenant, parent, false)
	if e != nil || pj.State != StateOpen {
		return e
	}
	o, _ := pj.v1()
	if !o.Closed {
		return nil
	}
	var left int
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM sc_bulk.jobs WHERE tenant_id=$1 AND options->>'parent'=$2
 AND state NOT IN ('JobComplete','Failed','Aborted')`, tenant, parent).Scan(&left); e != nil {
		return e
	}
	if left > 0 {
		return nil
	}
	e = transition(ctx, tx, &pj, StateJobComplete, s.now())
	if e != nil {
		// An abort changed the parent meanwhile: keep its answer.
		if cur, ce := loadJob(ctx, tx, tenant, parent, false); ce == nil && cur.State != StateOpen {
			return nil
		}
	}
	return e
}
