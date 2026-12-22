package load

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/bundle"
)

// DB is the operator pool methods the load needs; *pgxpool.Pool has them.
type DB interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Acquire(ctx context.Context) (*pgxpool.Conn, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

var (
	// ErrOtherRun means the tenant has an unfinished run for another input.
	ErrOtherRun = errors.New("load: an unfinished run exists for a different input")
	// ErrAlreadyRunning means another process holds the tenant's load lock.
	ErrAlreadyRunning = errors.New("a load is already running")
	// ErrNoRun means the tenant has never run a load.
	ErrNoRun = errors.New("load: no run")
	// ErrRunUnfinished means the matching load is still running.
	ErrRunUnfinished = errors.New("load: run unfinished")
)

// Phases are a run's phases in order (spec "Run lifecycle and resume").
var Phases = []string{"dry-run", "metadata", "users", "records", "references", phaseDeletions, "files", "derived", "complete"}

// loadLockClass is the first key of the tenant's session advisory lock; the
// second is hashtext(tenant).
const loadLockClass = 739145

// Run is one load of one input set into one tenant. Phase is the last
// completed phase ("" before the first).
type Run struct {
	ID, Tenant, InputHash, SourceOrg, ActingUser, Phase, State string
	Resumed                                                    bool
}

// Done reports whether phase has completed.
func (r *Run) Done(phase string) bool {
	return slices.Index(Phases, r.Phase) >= slices.Index(Phases, phase) && slices.Contains(Phases, phase)
}

// withTenant runs fn in a transaction scoped to tenant.
func withTenant(ctx context.Context, db DB, tenant string, fn func(tx pgx.Tx) error) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
		return err
	}
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// lockTenant takes the tenant's load lock on a dedicated connection, held
// until the returned func runs (safe to call more than once).
func lockTenant(ctx context.Context, db DB, tenant string) (func(), error) {
	conn, err := db.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	var ok bool
	if err = conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1,hashtext($2))", loadLockClass, tenant).Scan(&ok); err != nil {
		conn.Release()
		return nil, err
	}
	if !ok {
		conn.Release()
		return nil, ErrAlreadyRunning
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := conn.Exec(cleanup, "SELECT pg_advisory_unlock($1,hashtext($2))", loadLockClass, tenant); err != nil {
				// The lock dies with the session; don't return it to the pool.
				_ = conn.Conn().Close(cleanup)
			}
			conn.Release()
		})
	}, nil
}

const runColumns = "id,tenant_id,input_hash,source_org,acting_user,phase,state"

func scanRun(row pgx.Row) (*Run, error) {
	r := &Run{}
	err := row.Scan(&r.ID, &r.Tenant, &r.InputHash, &r.SourceOrg, &r.ActingUser, &r.Phase, &r.State)
	return r, err
}

// OpenRun resumes the tenant's unfinished run for inputHash, or creates one
// when there is none. Another input's unfinished run is ErrOtherRun; another
// process holding the tenant's lock is ErrAlreadyRunning. On success the
// caller holds the lock until it calls the returned func.
func OpenRun(ctx context.Context, db DB, tenant, inputHash, sourceOrg, actingUser string, opts Options) (*Run, func(), error) {
	unlock, err := lockTenant(ctx, db, tenant)
	if err != nil {
		return nil, func() {}, err
	}
	run, err := openRunLocked(ctx, db, tenant, inputHash, sourceOrg, actingUser, opts, nil)
	if err != nil {
		unlock()
		return nil, func() {}, err
	}
	return run, unlock, nil
}

// openRunLocked is OpenRun for a caller that already holds the tenant's lock.
func openRunLocked(ctx context.Context, db DB, tenant, inputHash, sourceOrg, actingUser string, opts Options, in *bundle.Input) (*Run, error) {
	var run *Run
	err := withTenant(ctx, db, tenant, func(tx pgx.Tx) error {
		r, err := scanRun(tx.QueryRow(ctx, "SELECT "+runColumns+" FROM sc_load.runs WHERE tenant_id=$1 AND state='running' FOR UPDATE", tenant))
		switch {
		case err == nil && r.InputHash == inputHash:
			r.Resumed, run = true, r
			_, err = tx.Exec(ctx, "UPDATE sc_load.runs SET updated_at=now() WHERE tenant_id=$1 AND id=$2", tenant, r.ID)
			return err
		case err == nil:
			return ErrOtherRun
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		id, err := newRunID()
		if err != nil {
			return err
		}
		var manifestHash, created string
		var delta bool
		if in != nil && in.Manifest != nil {
			manifestHash, created, delta = in.ManifestSHA256, in.Manifest.CreatedAt, in.Manifest.Delta != nil
		}
		values := map[string]any{"chunk": opts.Chunk, "skipMetadata": opts.SkipMetadata,
			"acceptBlockers": opts.AcceptBlockers, "namespace": opts.Namespace, "usersFile": opts.UsersFile != "",
			"manifestSha256": manifestHash, "manifestCreatedAt": created, "delta": delta,
			"baseRun": opts.BaseRun, "onConflict": cmp.Or(opts.OnConflict, "keep")}
		if opts.retryOf != "" {
			values["retryOf"] = opts.retryOf
		}
		if delta {
			// Status and regenerated reports need the window without the bundle.
			values["since"], values["coveredUntil"] = in.Manifest.Delta.Since, in.Manifest.Until()
		}
		options, err := json.Marshal(values)
		if err != nil {
			return err
		}
		run, err = scanRun(tx.QueryRow(ctx, `INSERT INTO sc_load.runs(id,tenant_id,input_hash,source_org,acting_user,options,phase,state)
			VALUES($1,$2,$3,$4,$5,$6,'','running') RETURNING `+runColumns, id, tenant, inputHash, sourceOrg, actingUser, options))
		return err
	})
	if err != nil {
		return nil, err
	}
	return run, nil
}

// ownRunsSQL is a subquery of the run IDs whose deferred work run r (of
// tenant t; both SQL placeholders) does: its own, and every abandoned run
// of its tenant and source org that started before it and after the last
// completed run before it (fixed once r starts, so r's report reads the
// same later). An abandoned run never completed, so its self lookups and
// derived values would otherwise stay undone. Rows a completed run left
// are never touched again.
func ownRunsSQL(t, r string) string {
	return `(SELECT o.id FROM sc_load.runs o JOIN sc_load.runs cur ON cur.tenant_id=o.tenant_id
 WHERE cur.tenant_id=` + t + ` AND cur.id=` + r + ` AND (o.id=cur.id OR o.state='abandoned' AND o.source_org=cur.source_org
 AND o.created_at<cur.created_at AND NOT EXISTS(SELECT FROM sc_load.runs c WHERE c.tenant_id=cur.tenant_id
 AND c.source_org=cur.source_org AND c.state='complete' AND c.created_at>o.created_at AND c.created_at<cur.created_at)))`
}

func newRunID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "run-" + hex.EncodeToString(b[:]), nil
}

// Abandon marks the tenant's unfinished run abandoned. Loaded records and
// their ID map rows stay. It is ErrAlreadyRunning while a loader runs.
func Abandon(ctx context.Context, db DB, tenant string) error {
	unlock, err := lockTenant(ctx, db, tenant)
	if err != nil {
		return err
	}
	defer unlock()
	return withTenant(ctx, db, tenant, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE sc_load.runs SET state='abandoned',updated_at=now(),finished_at=now() WHERE tenant_id=$1 AND state='running'", tenant)
		return err
	})
}

// Latest is the tenant's most recent run, or ErrNoRun.
func Latest(ctx context.Context, db DB, tenant string) (*Run, error) {
	var run *Run
	err := withTenant(ctx, db, tenant, func(tx pgx.Tx) error {
		var err error
		run, err = scanRun(tx.QueryRow(ctx, "SELECT "+runColumns+" FROM sc_load.runs WHERE tenant_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1", tenant))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoRun
		}
		return err
	})
	return run, err
}

// CompletePhase records phase as completed in tx (the transaction that
// finishes the phase's work). Completing "complete" finishes the run.
func (r *Run) CompletePhase(ctx context.Context, tx pgx.Tx, phase string) error {
	if !slices.Contains(Phases, phase) {
		return fmt.Errorf("load: unknown phase %q", phase)
	}
	tag, err := tx.Exec(ctx, `UPDATE sc_load.runs SET phase=$3,updated_at=now(),
		state=CASE WHEN $3='complete' THEN 'complete' ELSE state END,
		finished_at=CASE WHEN $3='complete' THEN now() ELSE finished_at END
		WHERE tenant_id=$1 AND id=$2 AND state='running'`, r.Tenant, r.ID, phase)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("load: run %s is not running", r.ID)
	}
	r.Phase = phase
	if phase == "complete" {
		r.State = "complete"
	}
	return nil
}

// CompleteRun finds the latest complete load for this input, unless a newer
// matching load is still running. Abandoned loads provide no comparison.
func CompleteRun(ctx context.Context, db DB, tenant, inputHash string) (*Run, time.Time, error) {
	var r Run
	var finished *time.Time
	err := withTenant(ctx, db, tenant, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, "SELECT "+runColumns+",finished_at FROM sc_load.runs WHERE tenant_id=$1 AND input_hash=$2 AND state IN ('running','complete') ORDER BY created_at DESC,id DESC LIMIT 1", tenant, inputHash).Scan(&r.ID, &r.Tenant, &r.InputHash, &r.SourceOrg, &r.ActingUser, &r.Phase, &r.State, &finished)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoRun
		}
		if err != nil {
			return err
		}
		if r.State == "running" {
			return ErrRunUnfinished
		}
		if finished == nil {
			return errors.New("load: complete run has no finish time")
		}
		return nil
	})
	if err != nil {
		return nil, time.Time{}, err
	}
	return &r, *finished, nil
}

// OwnRunIDs lists the run and the abandoned runs whose work it took over.
func OwnRunIDs(ctx context.Context, tx pgx.Tx, run *Run) ([]string, error) {
	rows, err := tx.Query(ctx, ownRunsSQL("$1", "$2"), run.Tenant, run.ID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
