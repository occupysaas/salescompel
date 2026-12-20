package records

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"maps"
	"salescompel/internal/policy"
	"time"
)

// CatalogLock is the advisory lock key every record transaction holds shared
// and a metadata change holds exclusive.
const CatalogLock = 739102

// WithTenantTx runs fn in one transaction scoped to the execution's tenant.
// opts, when given, sets how the transaction begins (isolation, read-only),
// so it is in force before the tenant setting and any read run.
func WithTenantTx(ctx context.Context, pool *pgxpool.Pool, execution policy.ExecutionContext, fn func(pgx.Tx) error, opts ...pgx.TxOptions) error {
	if e := execution.Validate(); e != nil {
		return e
	}
	var o pgx.TxOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	tx, e := pool.BeginTx(ctx, o)
	if e != nil {
		return e
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		tx.Rollback(cleanup)
	}()
	if _, e = tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared($1)", CatalogLock); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", execution.Principal.Tenant); e != nil {
		return e
	}
	if unit(ctx) == nil {
		ctx = BeginUnit(ctx)
	}
	if e = fn(&unitTx{Tx: tx, u: unit(ctx), sink: outcomes(ctx), emailer: flowEmailerFrom(ctx)}); e != nil {
		return e
	}
	if len(unit(ctx).masters) > 0 {
		return errUndrainedUnit
	}
	return tx.Commit(ctx)
}

// WithTenantSnapshot is WithTenantTx for a long read (a Bulk query export).
// The catalog lock is held at session level, not to the end of the
// transaction: fn calls release once the reads it needs the catalog for are
// bound, and metadata changes may then proceed while fn goes on reading its
// snapshot. The lock is released on every path; a connection whose unlock
// fails is closed rather than returned to the pool.
func WithTenantSnapshot(ctx context.Context, pool *pgxpool.Pool, execution policy.ExecutionContext, opts pgx.TxOptions, fn func(tx pgx.Tx, release func() error) error) error {
	if e := execution.Validate(); e != nil {
		return e
	}
	conn, e := pool.Acquire(ctx)
	if e != nil {
		return e
	}
	// Counted as held before the lock call: a cancelled call may still have
	// taken it. An unlock of a lock not held only warns.
	held := true
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if held {
			if _, e := conn.Exec(cleanup, "SELECT pg_advisory_unlock_shared($1)", CatalogLock); e != nil {
				_ = conn.Conn().Close(cleanup)
			}
		}
		conn.Release()
	}()
	if _, e = conn.Exec(ctx, "SELECT pg_advisory_lock_shared($1)", CatalogLock); e != nil {
		return e
	}
	tx, e := conn.BeginTx(ctx, opts)
	if e != nil {
		return e
	}
	defer func() { // runs before the unlock above
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		tx.Rollback(cleanup)
	}()
	if _, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", execution.Principal.Tenant); e != nil {
		return e
	}
	release := func() error {
		if !held {
			return nil
		}
		if _, e := tx.Exec(ctx, "SELECT pg_advisory_unlock_shared($1)", CatalogLock); e != nil {
			return e
		}
		held = false
		return nil
	}
	if e = fn(tx, release); e != nil {
		return e
	}
	return tx.Commit(ctx)
}

// The callback accepts only pgx.Tx. Carry the default unit on that handle
// so callers using their original request context share the commit guard.
type unitTx struct {
	emailer FlowEmailer
	sink    *Outcomes
	root    pgx.Tx
	pgx.Tx
	u *saveContext
}

func transactionContext(ctx context.Context, db database) context.Context {
	if unit(ctx) == nil {
		if tx, ok := db.(interface{ saveUnit() *saveContext }); ok {
			return context.WithValue(ctx, saveContextKey{}, tx.saveUnit())
		}
	}
	return ctx
}

// UnitContext returns the unit already bound to a transaction or starts one
// for callers supplying a plain pgx transaction.
func UnitContext(ctx context.Context, tx pgx.Tx) context.Context {
	ctx = transactionContext(ctx, tx)
	if unit(ctx) == nil {
		return BeginUnit(ctx)
	}
	return ctx
}
func (tx *unitTx) rootTx() pgx.Tx {
	if tx.root != nil {
		return tx.root
	}
	return tx.Tx
}

func (tx *unitTx) Begin(ctx context.Context) (pgx.Tx, error) {
	sp, err := tx.Tx.Begin(ctx)
	if err != nil {
		return nil, err
	}
	u := unit(ctx)
	if u == nil {
		u = tx.u
	}
	return &unitSavepoint{
		unitTx:  &unitTx{Tx: sp, u: u, root: tx.rootTx(), sink: tx.sink, emailer: tx.emailer},
		masters: maps.Clone(u.masters),
		entries: maps.Clone(u.entries),
	}, nil
}

// A rollback restores the queued masters and the record entry counts that
// determine which flow stages run on the next save.
type unitSavepoint struct {
	*unitTx
	masters map[masterKey]queuedMaster
	entries map[string]int
}

func (sp *unitSavepoint) Rollback(ctx context.Context) error {
	if err := sp.Tx.Rollback(ctx); err != nil {
		return err
	}
	sp.u.masters = sp.masters
	sp.u.entries = sp.entries
	sp.u.forgetAssignees() // a user may be as before
	return nil
}
func (tx *unitTx) saveUnit() *saveContext { return tx.u }
