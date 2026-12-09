package bulk

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// Worker defaults.
const (
	DefaultLease = 2 * time.Minute
	DefaultPoll  = time.Second
	// MaxReclaims is how often a job may be picked up again after a lease
	// expired; the next reclaim fails it.
	MaxReclaims = 10
	// ConnsPerWorker is the most pooled connections one running job holds:
	// the ingest read (or query snapshot) transaction and a write
	// transaction.
	ConnsPerWorker = 2
	// PoolReserve is the connections a worker pool keeps beyond its jobs'
	// (housekeeping's lock, slack).
	PoolReserve = 2
	// housekeepEvery is the most often one worker runs Housekeep.
	housekeepEvery = time.Hour
	// shutdownGrace bounds how long a stopping worker lets its current
	// chunk run before the chunk's transaction is cancelled.
	shutdownGrace = 20 * time.Second
)

// msgRetryLimit fails a job reclaimed more than MaxReclaims times.
// Salesforce's text was neither observed nor found in its documentation;
// this one is SalesCompel's, in the "Code : text" form of its job errors.
const msgRetryLimit = "InternalServerError : Retried more than 10 times"

// msgInternal fails a job whose run panicked (SalesCompel's text, D32-42).
const msgInternal = "InternalServerError : The job failed because of an internal error"

// errPanicked reports a run that panicked; the job fails at once rather than
// panicking again on each reclaim.
var errPanicked = errors.New("bulk: the job's run panicked")

// errShutdown stops a run between chunks when the worker is stopping.
var errShutdown = errors.New("bulk: worker stopping")

// Worker claims and runs jobs one at a time. One goroutine drives a Worker.
// Name identifies its claims (host:pid:n); Lease and Poll default to
// DefaultLease and DefaultPoll.
type Worker struct {
	Service *Service
	Name    string
	Lease   time.Duration
	Poll    time.Duration
	// last is the tenant whose job was claimed most recently. RunOnce starts
	// after it, so a tenant that always has work cannot starve the others.
	last          string
	nextHousekeep time.Time
}

func (w *Worker) lease() time.Duration {
	if w.Lease > 0 {
		return w.Lease
	}
	return DefaultLease
}

func (w *Worker) poll() time.Duration {
	if w.Poll > 0 {
		return w.Poll
	}
	return DefaultPoll
}

func (w *Worker) name() string {
	if w.Name == "" {
		w.Name = workerName(0)
	}
	return w.Name
}

// claimToken is what one claim writes to claimed_by: the worker's name and
// 8 random hex digits. Run writes are fenced on the whole token, so two
// workers with the same name (containers that share a hostname and pid 1)
// never pass each other's fence.
func claimToken(name string) (string, error) {
	var b [4]byte
	if _, e := rand.Read(b[:]); e != nil {
		return "", e
	}
	return name + ":" + hex.EncodeToString(b[:]), nil
}

func workerName(n int) string {
	host, _ := os.Hostname()
	return fmt.Sprintf("%s:%d:%d", host, os.Getpid(), n)
}

// tenants lists the tenants in id order (only tenantScope when set: tests).
func (s *Service) tenants(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}) ([]string, error) {
	if s.tenantScope != nil {
		return s.tenantScope, nil
	}
	rows, e := q.Query(ctx, "SELECT id FROM public.tenants ORDER BY id")
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// RunOnce claims one job and runs it. It reports whether it found one.
// A run that lost its lease to another worker is not an error.
func (w *Worker) RunOnce(ctx context.Context) (bool, error) {
	j, e := w.claim(ctx)
	if e != nil || j == nil {
		return false, e
	}
	if j.State == StateFailed {
		return true, nil // the reclaim limit ended it
	}
	return true, w.process(ctx, j)
}

// claim picks the next job, rotating across tenants after the last one
// served. A first pass skips tenants that already have a job running, so
// one tenant cannot hold every worker; a second pass tries those. A job
// the claim failed for reclaiming too often comes back Failed.
func (w *Worker) claim(ctx context.Context) (*Job, error) {
	s := w.Service
	tenants, e := s.tenants(ctx, s.Pool)
	if e != nil {
		return nil, e
	}
	start := 0
	for i, t := range tenants {
		if t > w.last {
			start = i
			break
		}
	}
	tenants = append(tenants[start:len(tenants):len(tenants)], tenants[:start]...)
	var busy []string
	for pass := 0; pass < 2; pass++ {
		for _, tenant := range tenants {
			j, isBusy, e := w.claimIn(ctx, tenant, pass == 0)
			if e != nil {
				return nil, e
			}
			if isBusy {
				busy = append(busy, tenant)
			}
			if j != nil {
				w.last = tenant
				return j, nil
			}
		}
		tenants, busy = busy, nil
	}
	return nil, nil
}

// claimIn claims one job of tenant with FOR UPDATE SKIP LOCKED: the oldest
// UploadComplete or InProgress job that nobody holds a live lease on. When
// idleOnly is set and the tenant has a job running, it claims nothing and
// reports busy. A job claimed before (its lease expired) counts a reclaim;
// past MaxReclaims it fails in the same transaction.
func (w *Worker) claimIn(ctx context.Context, tenant string, idleOnly bool) (*Job, bool, error) {
	s := w.Service
	now := s.now()
	var out *Job
	busy := false
	e := s.tenantTx(ctx, tenant, func(tx pgx.Tx) error {
		if idleOnly {
			if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sc_bulk.jobs WHERE tenant_id=$1 AND state IN ('UploadComplete','InProgress')
 AND claimed_by IS NOT NULL AND lease_until>=$2)`, tenant, now).Scan(&busy); e != nil {
				return e
			}
			if busy {
				return nil
			}
		}
		var id string
		e := tx.QueryRow(ctx, `SELECT id FROM sc_bulk.jobs WHERE tenant_id=$1 AND state IN ('UploadComplete','InProgress')
 AND (claimed_by IS NULL OR lease_until IS NULL OR lease_until<$2) ORDER BY created_date,id LIMIT 1 FOR UPDATE SKIP LOCKED`, tenant, now).Scan(&id)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		} else if e != nil {
			return e
		}
		token, e := claimToken(w.name())
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `UPDATE sc_bulk.jobs SET reclaims=reclaims+(claimed_by IS NOT NULL)::int,claimed_by=$3,lease_until=$4
 WHERE tenant_id=$1 AND id=$2`, tenant, id, token, now.Add(w.lease())); e != nil {
			return e
		}
		j, e := loadJob(ctx, tx, tenant, id, false)
		if e != nil {
			return e
		}
		if j.Reclaims > MaxReclaims {
			if e = failReclaimed(ctx, tx, &j, now); e != nil {
				return e
			}
		}
		out = &j
		return nil
	})
	if e != nil {
		return nil, false, e
	}
	return out, busy, nil
}

// failReclaimed ends a job past the reclaim limit, in the claim's
// transaction.
func failReclaimed(ctx context.Context, tx pgx.Tx, j *Job, now time.Time) error {
	return failWith(ctx, tx, j, msgRetryLimit, now)
}

// failWith fails a job that has not finished with msg, in tx. An
// UploadComplete job passes through InProgress, as every job that fails
// does. transition runs last (C3-1).
func failWith(ctx context.Context, tx pgx.Tx, j *Job, msg string, now time.Time) error {
	if _, e := tx.Exec(ctx, "UPDATE sc_bulk.jobs SET error_message=$3 WHERE tenant_id=$1 AND id=$2", j.Tenant, j.ID, msg); e != nil {
		return e
	}
	j.ErrorMessage = msg
	if j.State == StateUploadComplete {
		if e := transition(ctx, tx, j, StateInProgress, now); e != nil {
			return e
		}
	}
	return transition(ctx, tx, j, StateFailed, now)
}

// process runs a claimed job. The run uses a context that outlives stop by
// shutdownGrace, so a stop lets the current chunk's transaction commit; the
// renew between chunks then ends the run and gives the job back.
func (w *Worker) process(stop context.Context, j *Job) error {
	work, cancel := context.WithCancel(context.WithoutCancel(stop))
	defer cancel()
	release := context.AfterFunc(stop, func() { time.AfterFunc(shutdownGrace, cancel) })
	defer release()
	renew := func() error {
		if stop.Err() != nil {
			return errShutdown
		}
		return w.renew(work, j)
	}
	e := w.run(work, j, renew)
	switch {
	case errors.Is(e, errPanicked):
		if fe := w.failPanicked(work, j); fe != nil {
			return fmt.Errorf("bulk job %s: %w", j.ID, fe)
		}
		return nil
	case errors.Is(e, errLeaseLost):
		log.Printf("bulk worker %s: job %s was reclaimed by another worker", w.name(), j.ID)
		return nil
	case errors.Is(e, errShutdown) || (e != nil && stop.Err() != nil):
		// Give the job back without counting a reclaim.
		if re := w.giveBack(work, j); re != nil {
			log.Printf("bulk worker %s: job %s: %v", w.name(), j.ID, re)
		}
		return stop.Err()
	case e != nil:
		// The job keeps its lease; once it expires the job is reclaimed,
		// and fails past MaxReclaims.
		return fmt.Errorf("bulk job %s: %w", j.ID, e)
	}
	return nil
}

// run processes j, turning a panic into errPanicked. The log names the job
// and carries the stack; the panic value is logged only when it is a
// runtime error, whose text holds no record values.
func (w *Worker) run(ctx context.Context, j *Job, renew func() error) (e error) {
	defer func() {
		if r := recover(); r != nil {
			what := fmt.Sprintf("%T", r)
			if re, ok := r.(runtime.Error); ok {
				what = re.Error()
			}
			log.Printf("bulk worker %s: job %s panicked: %s\n%s", w.name(), j.ID, what, debug.Stack())
			e = errPanicked
		}
	}()
	if j.Kind == KindQuery {
		return w.Service.ProcessQuery(ctx, j, renew)
	}
	return w.Service.ProcessIngest(ctx, j, renew)
}

// failPanicked fails a job whose run panicked, fenced on the claim.
func (w *Worker) failPanicked(ctx context.Context, j *Job) error {
	s := w.Service
	return s.tenantTx(ctx, j.Tenant, func(tx pgx.Tx) error {
		cur, e := loadJob(ctx, tx, j.Tenant, j.ID, true)
		if e != nil {
			return e
		}
		if cur.ClaimedBy != j.ClaimedBy || terminal(cur.State) {
			return nil
		}
		return failWith(ctx, tx, &cur, msgInternal, s.now())
	})
}

// renew extends the lease, fenced on the claim's token like every write of
// the run.
func (w *Worker) renew(ctx context.Context, j *Job) error {
	s := w.Service
	return s.tenantTx(ctx, j.Tenant, func(tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, "UPDATE sc_bulk.jobs SET lease_until=$4 WHERE tenant_id=$1 AND id=$2 AND claimed_by=$3",
			j.Tenant, j.ID, j.ClaimedBy, s.now().Add(w.lease()))
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return errLeaseLost
		}
		return nil
	})
}

// giveBack drops this claim on a job that is still running.
func (w *Worker) giveBack(ctx context.Context, j *Job) error {
	return w.Service.tenantTx(ctx, j.Tenant, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `UPDATE sc_bulk.jobs SET claimed_by=NULL,lease_until=NULL
 WHERE tenant_id=$1 AND id=$2 AND claimed_by=$3 AND state IN ('UploadComplete','InProgress')`, j.Tenant, j.ID, j.ClaimedBy)
		return e
	})
}

// Run claims and runs jobs until ctx ends, and runs Housekeep at most once
// an hour. A failing job or a database error is logged and the loop goes
// on, so one job cannot stop every tenant's work.
func (w *Worker) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		if now := w.Service.now(); !now.Before(w.nextHousekeep) {
			w.nextHousekeep = now.Add(housekeepEvery)
			c, e := w.Service.Housekeep(ctx, now)
			switch {
			case e != nil && ctx.Err() == nil:
				log.Printf("bulk housekeeping: %v", e)
			case c.Aborted+c.Deleted > 0:
				log.Printf("bulk housekeeping: aborted %d, deleted %d jobs", c.Aborted, c.Deleted)
			}
		}
		ran, e := w.RunOnce(ctx)
		if e != nil && ctx.Err() == nil {
			log.Printf("bulk worker %s: %v", w.name(), e)
		}
		if ran && e == nil {
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(w.poll()):
		}
	}
	return ctx.Err()
}

// runGuarded runs w until ctx ends. A panic outside a job's run (which
// process recovers itself) is logged, and after a poll interval it reports
// false so the pool starts the worker again.
func (w *Worker) runGuarded(ctx context.Context) (done bool) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("bulk worker %s: panic: %T\n%s", w.name(), r, debug.Stack())
			select {
			case <-ctx.Done():
				done = true
			case <-time.After(w.poll()):
			}
		}
	}()
	w.Run(ctx)
	return true
}

// PoolConns is the pool size n workers need with PoolReserve left over.
func PoolConns(n int) int32 { return int32(n*ConnsPerWorker + PoolReserve) }

// RunPool runs n workers on s until ctx ends, then waits for them. Each
// running job holds ConnsPerWorker pooled connections, so s.Pool should
// allow PoolConns(n); a smaller pool is used anyway, with a warning, and
// workers then wait for connections. serve and bulk worker give the
// workers their own pool of that size (platform.OpenBulkWorker).
func RunPool(ctx context.Context, s *Service, n int) error {
	if n < 1 {
		return errors.New("bulk: at least one worker is needed")
	}
	if have := s.Pool.Config().MaxConns; have < PoolConns(n) {
		log.Printf("bulk workers: %d workers want %d database connections but the pool allows %d; raise pool_max_conns in the database URL",
			n, PoolConns(n), have)
	}
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		w := &Worker{Service: s, Name: workerName(i)}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !w.runGuarded(ctx) {
			}
		}()
	}
	wg.Wait()
	return nil
}
