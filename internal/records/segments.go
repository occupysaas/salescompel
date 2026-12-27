package records

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/policy"
)

// Segments owns the transactions of one interview of a callout graph (Plan
// 105, "Callout graphs and the segment driver"; D105-07). A segment is one
// records transaction opened like WithTenantTx (the shared catalog lock, the
// tenant setting, the unit) with a savepoint around the flow's work. Only a
// callout ends a segment before the work is done: it commits, calls out with
// no transaction and no connection held, and opens the next segment. The unit
// and its limit counters carry across segments, so the interview has one set
// of limits. Like a transaction, Segments is used by one goroutine at a time.
type Segments struct {
	pool      *pgxpool.Pool
	execution policy.ExecutionContext
	reload    func(context.Context, pgx.Tx) error
	opts      SegmentOptions

	handle  *segmentTx
	root    pgx.Tx // the open segment's transaction; nil between segments
	work    pgx.Tx // the savepoint around the flow's work in root
	u       *saveContext
	sink    *Outcomes
	emailer FlowEmailer
	running bool
}

// SegmentOptions holds the driver's own steps around a callout.
type SegmentOptions struct {
	// BeforeCallout runs in the segment's transaction after the flow's
	// savepoint is released and before the commit that precedes a callout
	// of the given timeout. The driver's bookkeeping that must outlast the
	// callout goes here: a queued item's lease, a screen step's busy mark.
	// An error refuses the callout, and the segment stays open.
	BeforeCallout func(ctx context.Context, tx pgx.Tx, timeout time.Duration) error
}

// errNoReload refuses a callout of a driver built without reload: the next
// segment would go on with the old access and catalog.
var errNoReload = errors.New("records: segments without a reload can't call out")

// errSegmentLost ends a run whose callout left no segment open: the flow
// may have handled the error, but failures it logged meanwhile are lost.
var errSegmentLost = errors.New("records: a transaction segment was lost after a callout")

// NewSegments returns a driver for one interview. reload, which a driver
// that calls out must have, runs at the start
// of every segment after a callout, on the handle the work holds: it reads
// the caller's access, the catalog and sharing again, and returns an error
// wrapping ErrCatalogChanged when the graph's fingerprint has changed.
func NewSegments(pool *pgxpool.Pool, execution policy.ExecutionContext, reload func(context.Context, pgx.Tx) error, opts SegmentOptions) *Segments {
	return &Segments{pool: pool, execution: execution, reload: reload, opts: opts, handle: &segmentTx{}}
}

type segmentsKey struct{}

// segmentsOf returns the driver whose handle db is, or nil: only work bound
// to the handle itself may call out, never a save unit or a savepoint below.
func segmentsOf(ctx context.Context, db database) *Segments {
	s, _ := ctx.Value(segmentsKey{}).(*Segments)
	if s == nil || s.handle != db {
		return nil
	}
	return s
}

// Run runs work in segments, then finish in the last one. work gets the
// handle, which stays valid across callouts; it ends its unit as the
// function of Service.Within does (Tx.EndUnit). When work fails, its
// savepoint is rolled back, so the flow's writes in that segment are undone,
// and finish still runs with work's error: its bookkeeping (a failure log, an
// item's fail or delete) commits with the segment. When finish fails,
// nothing of the last segment commits and Run returns finish's error;
// otherwise Run commits and returns work's. finish may be nil.
func (s *Segments) Run(ctx context.Context, work func(context.Context, pgx.Tx) error, finish func(ctx context.Context, tx pgx.Tx, err error) error) error {
	if e := s.execution.Validate(); e != nil {
		return e
	}
	if s.running {
		return errors.New("records: segments are already running")
	}
	s.running = true
	defer func() { s.running = false; s.abort() }()
	if unit(ctx) == nil {
		ctx = BeginUnit(ctx)
	}
	s.u, s.sink, s.emailer = unit(ctx), outcomes(ctx), flowEmailerFrom(ctx)
	s.handle.u, s.handle.sink, s.handle.emailer = s.u, s.sink, s.emailer
	if e := s.open(ctx); e != nil {
		return e
	}
	err := work(context.WithValue(ctx, segmentsKey{}, s), s.handle)
	if s.root == nil { // a callout's commit or the next begin failed
		err = errors.Join(err, errSegmentLost)
		if e := s.open(ctx); e != nil {
			return errors.Join(err, e)
		}
	}
	if err != nil {
		if e := s.work.Rollback(context.WithoutCancel(ctx)); e != nil {
			return errors.Join(err, e)
		}
	} else if err = s.work.Commit(ctx); err != nil {
		return err
	}
	s.work = nil
	s.handle.cur = &unitTx{Tx: s.root, u: s.u, sink: s.sink, emailer: s.emailer}
	if finish != nil {
		if e := finish(ctx, s.handle, err); e != nil {
			return e // nothing of the last segment commits
		}
	}
	if len(s.u.masters) > 0 {
		return errors.Join(err, errUndrainedUnit)
	}
	if e := s.commit(ctx); e != nil {
		return errors.Join(err, e)
	}
	return err
}

// Callout ends the segment, runs fn with no transaction and no connection
// held, and begins the next segment. It refuses with
// ErrCalloutUncommittedWork when the segment has written (the written flag):
// a callout never follows uncommitted work. The error of reload wins over
// fn's, since the graph may no longer hold.
func (s *Segments) Callout(ctx context.Context, timeout time.Duration, fn func(context.Context) error) error {
	if s.root == nil || s.work == nil { // also during BeforeCallout and finish
		return errNoSegment
	}
	if s.reload == nil {
		return errNoReload
	}
	if s.u.written {
		return ErrCalloutUncommittedWork
	}
	if len(s.u.masters) > 0 {
		return errUndrainedUnit
	}
	// The flag misses a write on a raw transaction or under another unit.
	// Every write assigns the transaction an id, so one that has none has
	// written nothing (a write rolled back to a savepoint keeps the id: the
	// callout is then refused, which fails closed).
	var wrote bool
	if err := s.root.QueryRow(ctx, "SELECT pg_current_xact_id_if_assigned() IS NOT NULL").Scan(&wrote); err != nil {
		return err
	}
	if wrote {
		return ErrCalloutUncommittedWork
	}
	if err := s.work.Commit(ctx); err != nil {
		s.abort()
		return err
	}
	if err := s.beforeCallout(ctx, timeout); err != nil {
		return err
	}
	if err := s.commit(ctx); err != nil {
		return err
	}
	called := fn(ctx)
	if err := s.open(ctx); err != nil {
		return errors.Join(called, err)
	}
	if err := s.reload(ctx, s.handle); err != nil {
		return err
	}
	return called
}

// beforeCallout runs the driver's bookkeeping in a savepoint of its own once
// the flow's savepoint is released. When it fails, the bookkeeping is undone
// and the flow's work goes on in a new savepoint of the same segment.
func (s *Segments) beforeCallout(ctx context.Context, timeout time.Duration) error {
	s.work, s.handle.cur = nil, nil
	if s.opts.BeforeCallout != nil {
		sp, err := s.root.Begin(ctx)
		if err != nil {
			s.abort()
			return err
		}
		// A unit of its own: the driver's bookkeeping is not the flow's work,
		// and it can't call out.
		own := context.WithValue(BeginUnit(ctx), segmentsKey{}, (*Segments)(nil))
		err = s.opts.BeforeCallout(own, sp, timeout)
		if err == nil && len(unit(own).masters) > 0 {
			err = errUndrainedUnit // its master saves would be dropped
		}
		if err != nil {
			if e := sp.Rollback(context.WithoutCancel(ctx)); e != nil {
				s.abort()
				return errors.Join(err, e)
			}
			if e := s.savepoint(ctx); e != nil {
				return errors.Join(err, e)
			}
			return err
		}
		if err = sp.Commit(ctx); err != nil {
			s.abort()
			return err
		}
		if len(s.u.masters) > 0 {
			s.abort()
			return errUndrainedUnit
		}
	}
	return nil
}

// savepoint opens the savepoint around the flow's work and points the handle
// at it. Its rollback restores the unit's queued masters, record entries and
// written flag, as every savepoint of a unit does.
func (s *Segments) savepoint(ctx context.Context) error {
	base := &unitTx{Tx: s.root, u: s.u, sink: s.sink, emailer: s.emailer}
	work, e := base.Begin(context.WithValue(ctx, saveContextKey{}, s.u))
	if e != nil {
		s.abort()
		return e
	}
	s.work = work
	s.handle.cur = work.(*unitSavepoint).unitTx
	return nil
}

// open begins a segment: a transaction with the shared catalog lock and the
// tenant setting, and a savepoint around the flow's work.
func (s *Segments) open(ctx context.Context) error {
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return e
	}
	s.root = tx
	if _, e = tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared($1)", CatalogLock); e != nil {
		s.abort()
		return e
	}
	if _, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", s.execution.Principal.Tenant); e != nil {
		s.abort()
		return e
	}
	return s.savepoint(ctx)
}

// commit ends the open segment. Whatever happens, no segment is open after.
func (s *Segments) commit(ctx context.Context) error {
	tx := s.root
	s.root, s.work, s.handle.cur = nil, nil, nil
	if e := tx.Commit(ctx); e != nil {
		rollback(tx)
		return e
	}
	return nil
}

// abort rolls the open segment back, if any.
func (s *Segments) abort() {
	if s.root != nil {
		rollback(s.root)
	}
	s.root, s.work, s.handle.cur = nil, nil, nil
}

func rollback(tx pgx.Tx) {
	cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = tx.Rollback(cleanup)
}
