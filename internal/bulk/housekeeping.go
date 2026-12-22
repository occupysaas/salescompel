package bulk

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Retention rules (D32-34, D32-35).
const (
	OpenExpiry = 24 * time.Hour
	Retention  = 7 * 24 * time.Hour
)

const (
	housekeepLock   = "SELECT pg_try_advisory_lock(hashtextextended('sc_bulk.housekeep',0))"
	housekeepUnlock = "SELECT pg_advisory_unlock(hashtextextended('sc_bulk.housekeep',0))"
)

// HousekeepCounts is what one Housekeep did.
type HousekeepCounts struct{ Aborted, Deleted, Blobs int }

// Housekeep aborts Open jobs untouched for OpenExpiry and deletes jobs that
// finished more than Retention ago, with their files, rows and events. It
// runs under a session advisory try-lock, so only one worker does it at a
// time; another caller meanwhile gets zero counts. Each job changes in its
// own transaction, its row locked first, so a transition's counter lock is
// held only for that job (C3-1).
func (s *Service) Housekeep(ctx context.Context, now time.Time) (HousekeepCounts, error) {
	var c HousekeepCounts
	conn, e := s.Pool.Acquire(ctx)
	if e != nil {
		return c, e
	}
	defer conn.Release()
	var got bool
	if e = conn.QueryRow(ctx, housekeepLock).Scan(&got); e != nil || !got {
		return c, e
	}
	defer func() {
		// A session lock must never go back to the pool.
		if _, ue := conn.Exec(context.WithoutCancel(ctx), housekeepUnlock); ue != nil {
			conn.Conn().Close(context.WithoutCancel(ctx))
		}
	}()
	tenants, e := s.tenants(ctx, conn)
	if e != nil {
		return c, e
	}
	var blobErr error
	for _, tenant := range tenants {
		n, e := s.sweep(ctx, conn, tenant, abortSweep(now))
		c.Aborted += n
		if e != nil {
			return c, e
		}
		n, e = s.sweep(ctx, conn, tenant, deleteSweep(now))
		c.Deleted += n
		if e != nil {
			return c, e
		}
		if s.SweepBlobs != nil { // Plan 45: stored file bodies no record uses
			// One tenant's failure must not stop the others'.
			n, e = s.SweepBlobs(ctx, tenant)
			c.Blobs += n
			if e != nil && blobErr == nil {
				blobErr = e
			}
		}
	}
	return c, blobErr
}

// sweepRule picks a tenant's candidate jobs (where, after tenant_id=$1, with
// $2 the cutoff) and acts on one locked job that still matches.
type sweepRule struct {
	where  string
	cutoff time.Time
	match  func(ctx context.Context, tx pgx.Tx, j Job) (bool, error)
	act    func(ctx context.Context, s *Service, tx pgx.Tx, j *Job) error
}

func abortSweep(now time.Time) sweepRule {
	cutoff := now.Add(-OpenExpiry)
	return sweepRule{
		where: "state='Open' AND system_modstamp<$2", cutoff: cutoff,
		match: func(ctx context.Context, tx pgx.Tx, j Job) (bool, error) {
			if j.State != StateOpen || !j.SystemModstamp.Before(cutoff) {
				return false, nil
			}
			// A 1.0 parent stays Open while its batches run (Plan 91), so an
			// old modstamp alone does not make it abandoned: aborting it would
			// drop its queued batches. A closed parent, or one with unfinished
			// batches, is left to its worker and client.
			if !j.isV1() {
				return true, nil
			}
			if o, _ := j.v1(); o.Closed {
				return false, nil
			}
			var left int
			e := tx.QueryRow(ctx, `SELECT count(*) FROM sc_bulk.jobs WHERE tenant_id=$1 AND options->>'parent'=$2
 AND state NOT IN ('JobComplete','Failed','Aborted')`, j.Tenant, j.ID).Scan(&left)
			return left == 0, e
		},
		act: func(ctx context.Context, s *Service, tx pgx.Tx, j *Job) error {
			if e := transition(ctx, tx, j, StateAborted, now); e != nil {
				return e
			}
			// A 1.0 job's queued batches go with it (Plan 91). Locked rows are
			// skipped; the retention sweep removes any that are left.
			return s.v1AbortChildren(ctx, tx, j.Tenant, j.ID, now)
		},
	}
}

// v1AbortChildren stops a 1.0 job's batches that have not started.
func (s *Service) v1AbortChildren(ctx context.Context, tx pgx.Tx, tenant, parent string, now time.Time) error {
	for {
		var id string
		e := tx.QueryRow(ctx, `SELECT id FROM sc_bulk.jobs WHERE tenant_id=$1 AND options->>'parent'=$2
 AND state IN ('Open','UploadComplete') ORDER BY created_date,id LIMIT 1 FOR UPDATE SKIP LOCKED`, tenant, parent).Scan(&id)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		} else if e != nil {
			return e
		}
		j, e := loadJob(ctx, tx, tenant, id, false)
		if e != nil {
			return e
		}
		if e := transition(ctx, tx, &j, StateAborted, now); e != nil {
			return e
		}
	}
}

func deleteSweep(now time.Time) sweepRule {
	cutoff := now.Add(-Retention)
	return sweepRule{
		where: "state IN ('JobComplete','Failed','Aborted') AND finished_date<$2", cutoff: cutoff,
		match: func(_ context.Context, _ pgx.Tx, j Job) (bool, error) {
			return terminal(j.State) && j.FinishedDate != nil && j.FinishedDate.Before(cutoff), nil
		},
		act: func(ctx context.Context, s *Service, tx pgx.Tx, j *Job) error {
			if j.isV1() {
				if e := s.v1DeleteChildren(ctx, tx, j.Tenant, j.ID); e != nil {
					return e
				}
			}
			if e := s.Files.DeleteJob(ctx, tx, j.Tenant, j.ID); e != nil {
				return e
			}
			if _, e := tx.Exec(ctx, "DELETE FROM sc_bulk.job_events WHERE tenant_id=$1 AND job_id=$2", j.Tenant, j.ID); e != nil {
				return e
			}
			// ingest_rows go with the job (foreign key cascade).
			_, e := tx.Exec(ctx, "DELETE FROM sc_bulk.jobs WHERE tenant_id=$1 AND id=$2", j.Tenant, j.ID)
			return e
		},
	}
}

// v1DeleteChildren removes the batches of a 1.0 job and their files when the
// job is swept after retention. A row a worker holds is skipped.
func (s *Service) v1DeleteChildren(ctx context.Context, tx pgx.Tx, tenant, parent string) error {
	rows, e := tx.Query(ctx, `SELECT id FROM sc_bulk.jobs WHERE tenant_id=$1 AND options->>'parent'=$2
 ORDER BY created_date,id FOR UPDATE SKIP LOCKED`, tenant, parent)
	if e != nil {
		return e
	}
	ids, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		return e
	}
	for _, id := range ids {
		if e := s.Files.DeleteJob(ctx, tx, tenant, id); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, "DELETE FROM sc_bulk.job_events WHERE tenant_id=$1 AND job_id=$2", tenant, id); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, "DELETE FROM sc_bulk.jobs WHERE tenant_id=$1 AND id=$2", tenant, id); e != nil {
			return e
		}
	}
	return nil
}

// sweep applies r to tenant's matching jobs, one transaction per job on
// conn, and counts the jobs it changed.
func (s *Service) sweep(ctx context.Context, conn *pgxpool.Conn, tenant string, r sweepRule) (int, error) {
	var ids []string
	e := connTenantTx(ctx, conn, tenant, func(tx pgx.Tx) error {
		rows, e := tx.Query(ctx, "SELECT id FROM sc_bulk.jobs WHERE tenant_id=$1 AND "+r.where+" ORDER BY id", tenant, r.cutoff)
		if e != nil {
			return e
		}
		ids, e = pgx.CollectRows(rows, pgx.RowTo[string])
		return e
	})
	if e != nil {
		return 0, e
	}
	n := 0
	for _, id := range ids {
		acted := false
		e = connTenantTx(ctx, conn, tenant, func(tx pgx.Tx) error {
			j, e := loadJob(ctx, tx, tenant, id, true)
			var gone *Error
			if errors.As(e, &gone) {
				return nil // deleted since it was listed
			} else if e != nil {
				return e
			}
			ok, e := r.match(ctx, tx, j)
			if e != nil {
				return e
			}
			if !ok {
				return nil // changed since it was listed
			}
			acted = true
			return r.act(ctx, s, tx, &j)
		})
		if e != nil {
			return n, e
		}
		if acted {
			n++
		}
	}
	return n, nil
}

// connTenantTx is tenantTx on one held connection.
func connTenantTx(ctx context.Context, conn *pgxpool.Conn, tenant string, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", tenant); e != nil {
			return e
		}
		return fn(tx)
	})
}
