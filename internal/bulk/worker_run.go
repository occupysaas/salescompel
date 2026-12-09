package bulk

import (
	"context"
	"errors"
	"fmt"
	"log"
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
)

// run processes j, turning a panic into errPanicked. The log names the job
// and carries the stack; the panic value is logged only when it is a
// runtime error, whose text holds no record values.
func (w *Worker) run(ctx context.Context, j *Job, renew func() error) (e error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("bulk worker %s: job %s panicked: %s\n%s", w.name(), j.ID, panicText(r), debug.Stack())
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

// heartbeat renews j's lease every lease/3 while the run goes on, so a long
// stretch between chunks (the upload's first pass, a query's first FETCH)
// does not let the lease expire. A renewal that finds the lease lost cancels
// the run. stop ends the heartbeat and reports whether the lease was lost.
func (w *Worker) heartbeat(ctx context.Context, cancel context.CancelFunc, j *Job) (stop func() bool) {
	ticks, stopTicks := w.beats, func() {}
	if ticks == nil {
		t := time.NewTicker(w.lease() / 3)
		ticks, stopTicks = t.C, t.Stop
	}
	var lost atomic.Bool
	quit, finished := make(chan struct{}), make(chan struct{})
	// The run rewrites *j as it goes; the heartbeat keeps its own copy of
	// what it needs.
	claim := claimRef{tenant: j.Tenant, id: j.ID, token: j.ClaimedBy}
	go func() {
		defer close(finished)
		defer func() {
			if r := recover(); r != nil {
				log.Printf("bulk worker %s: job %s: heartbeat panicked: %s\n%s", w.name(), claim.id, panicText(r), debug.Stack())
				cancel()
			}
		}()
		for {
			select {
			case <-quit:
				return
			case <-ctx.Done():
				return
			case <-ticks:
			}
			if w.beforeBeat != nil {
				w.beforeBeat()
			}
			e := w.beat(ctx, claim)
			if errors.Is(e, errLeaseLost) {
				lost.Store(true)
				cancel()
			} else if e != nil && ctx.Err() == nil {
				log.Printf("bulk worker %s: job %s: lease renewal: %v", w.name(), claim.id, e)
			}
			if w.onBeat != nil {
				w.onBeat(e)
			}
		}
	}()
	return func() bool {
		close(quit)
		<-finished
		stopTicks()
		return lost.Load()
	}
}

// claimRef is one claim as the heartbeat sees it.
type claimRef struct{ tenant, id, token string }

// panicText describes a recovered panic for the log: a runtime error's text,
// which holds no record values, else only the value's type.
func panicText(r any) string {
	if re, ok := r.(runtime.Error); ok {
		return re.Error()
	}
	return fmt.Sprintf("%T", r)
}

// beat is the heartbeat's renewal. It never waits for the job row: while a
// chunk holds it (the chunk renews when it ends) the beat does nothing.
func (w *Worker) beat(ctx context.Context, j claimRef) error {
	s := w.Service
	return s.tenantTx(ctx, j.tenant, func(tx pgx.Tx) error {
		var owner string
		e := tx.QueryRow(ctx, "SELECT coalesce(claimed_by,'') FROM sc_bulk.jobs WHERE tenant_id=$1 AND id=$2 FOR UPDATE SKIP LOCKED", j.tenant, j.id).Scan(&owner)
		switch {
		case errors.Is(e, pgx.ErrNoRows):
			return nil // the row is held (a chunk, an abort): try again next beat
		case e != nil:
			return e
		case owner != j.token:
			return errLeaseLost
		}
		_, e = tx.Exec(ctx, "UPDATE sc_bulk.jobs SET lease_until=$3 WHERE tenant_id=$1 AND id=$2", j.tenant, j.id, s.now().Add(w.lease()))
		return e
	})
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
