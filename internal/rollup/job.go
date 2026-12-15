package rollup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// The recalculation job fills a roll-up summary field for every master that
// exists, a batch at a time. Its rows live in sc_setup.rollup_jobs. The job
// never runs inside the transaction of the change that queued it: that one
// holds the catalog lock exclusively, and a batch takes only the shared
// catalog lock, like any record write, so writes go on beside it.

// BatchSize is the number of masters one batch calculates.
const BatchSize = 200

// passingTries is how often RunToEnd tries a batch that fails with a
// passing error before it gives up.
const passingTries = 5

// Querier runs a read. A pool and a transaction both satisfy it.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Test seams, nil in production: batchFault is called just before a batch
// calculates, and a non-nil error it returns is the batch's error;
// afterBatch is called after a batch saved its position, before it commits.
var (
	batchFault func() error
	afterBatch func()
)

// job is one open row of sc_setup.rollup_jobs.
type job struct {
	id, fieldID, lastID string
	definition          []byte
}

const openJobs = `FROM sc_setup.rollup_jobs WHERE tenant_id=$1 AND status IN ('Pending','Running')`

// execution is what a batch binds: the tenant and nothing else. The
// calculation checks no permission, so none is consulted.
func execution(tenant string) policy.ExecutionContext {
	return policy.ExecutionContext{Principal: policy.Principal{Tenant: tenant}, APIVersion: "65.0", PrivilegeMode: "user", SharingMode: "tenant"}
}

// passing reports a deadlock, a serialization failure or a lock timeout:
// errors that go away when the batch is tried again.
func passing(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.Code == "40P01" || pg.Code == "40001" || pg.Code == "55P03")
}

// RunBatch runs one batch of the tenant's oldest open job that no one else
// is running, and reports whether there was one. A batch that fails with a
// passing error leaves the job open for a later turn; any other failure
// marks the job Failed. Both count as a batch run and return no error.
func RunBatch(ctx context.Context, pool *pgxpool.Pool, tenant string) (bool, error) {
	open, id, err := batch(ctx, pool, tenant, "")
	switch {
	case err == nil:
		return open, nil
	case ctx.Err() != nil || id == "":
		return false, err
	case passing(err):
		return true, nil
	}
	if e := markFailed(ctx, pool, tenant, id, err); e != nil {
		return false, errors.Join(err, e)
	}
	return true, nil
}

// RunNext runs one batch for the first tenant after `after`, in tenant
// order, that has an open job, wrapping around to the start, and returns
// that tenant. It returns false when no tenant has one. On an error it also
// names the tenant it was working on.
func RunNext(ctx context.Context, pool *pgxpool.Pool, after string) (string, bool, error) {
	tenants, err := tenantList(ctx, pool)
	if err != nil {
		return "", false, err
	}
	start := 0
	for i, tenant := range tenants {
		if tenant > after {
			start = i
			break
		}
	}
	for _, tenant := range append(tenants[start:len(tenants):len(tenants)], tenants[:start]...) {
		ran, err := RunBatch(ctx, pool, tenant)
		if err != nil {
			return tenant, false, err
		}
		if ran {
			return tenant, true, nil
		}
	}
	return "", false, nil
}

// RunToEnd runs the open jobs of one field, batch by batch, until none is
// left. It waits for a batch another worker is running instead of skipping
// it. A passing error is tried again at once, up to five times in a row;
// any other failure marks the job Failed and is returned.
func RunToEnd(ctx context.Context, pool *pgxpool.Pool, tenant, fieldID string) error {
	if fieldID == "" {
		return errors.New("roll-up job: no field")
	}
	failures := 0
	for {
		open, id, err := batch(ctx, pool, tenant, fieldID)
		switch {
		case err == nil && !open:
			return nil
		case err == nil:
			failures = 0
		case ctx.Err() != nil:
			return err
		case passing(err):
			failures++
			if failures >= passingTries {
				return err
			}
		case id == "":
			return err
		default:
			if e := markFailed(ctx, pool, tenant, id, err); e != nil {
				return errors.Join(err, e)
			}
			return fmt.Errorf("roll-up job %s failed: %w", id, err)
		}
	}
}

// Recalculate queues a job for the roll-up summary field object.field and
// runs the field's open jobs to the end. Names match in any case.
func Recalculate(ctx context.Context, pool *pgxpool.Pool, tenant, object, field string) error {
	var fieldID string
	err := records.WithTenantTx(ctx, pool, execution(tenant), func(tx pgx.Tx) error {
		snapshot, err := metadata.Load(ctx, tx, tenant)
		if err != nil {
			return err
		}
		f, err := snapshot.Field(object, field)
		if err != nil {
			return err
		}
		if f.Options.Summary == nil {
			return fmt.Errorf("%s.%s is not a roll-up summary field", object, f.Name)
		}
		fieldID = f.ID
		_, err = metadata.QueueRollupJobTx(ctx, tx, tenant, f)
		return err
	})
	if err != nil {
		return err
	}
	return RunToEnd(ctx, pool, tenant, fieldID)
}

// ResetRunning sets every Running job back to Pending, in every tenant, so
// it resumes after its saved position. A worker calls it at startup.
func ResetRunning(ctx context.Context, pool *pgxpool.Pool) error {
	return eachTenant(ctx, pool, func(tx pgx.Tx, tenant string) error {
		_, err := tx.Exec(ctx, `UPDATE sc_setup.rollup_jobs SET status='Pending', updated_at=now() WHERE tenant_id=$1 AND status='Running'`, tenant)
		return err
	})
}

// CleanDone deletes the Done jobs last changed before `before`, in every
// tenant. Failed and open jobs stay.
func CleanDone(ctx context.Context, pool *pgxpool.Pool, before time.Time) error {
	return eachTenant(ctx, pool, func(tx pgx.Tx, tenant string) error {
		_, err := tx.Exec(ctx, `DELETE FROM sc_setup.rollup_jobs WHERE tenant_id=$1 AND status='Done' AND updated_at < $2`, tenant, before)
		return err
	})
}

// Status maps the id of each roll-up field with a job that is not Done to
// "calculating" when a job is Pending or Running, otherwise "failed". A
// field whose jobs are all Done is absent.
func Status(ctx context.Context, q Querier, tenant string) (map[string]string, error) {
	rows, err := q.Query(ctx, `SELECT field_id, CASE WHEN bool_or(status IN ('Pending','Running')) THEN 'calculating' ELSE 'failed' END
 FROM sc_setup.rollup_jobs WHERE tenant_id=$1 AND status <> 'Done' GROUP BY field_id`, tenant)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	var id, status string
	_, err = pgx.ForEachRow(rows, []any{&id, &status}, func() error {
		out[id] = status
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// batch runs one batch in its own tenant transaction. fieldID "" takes the
// tenant's oldest open job that is not locked; otherwise the field's oldest
// open job, waiting for its lock. open is false when there is no open job;
// id names the job taken, "" when none was.
func batch(ctx context.Context, pool *pgxpool.Pool, tenant, fieldID string) (open bool, id string, err error) {
	err = records.WithTenantTx(ctx, pool, execution(tenant), func(tx pgx.Tx) error {
		j, found, again, err := take(ctx, tx, tenant, fieldID)
		if err != nil || !found {
			open = again
			return err
		}
		open, id = true, j.id
		return run(ctx, tx, tenant, j)
	})
	return open, id, err
}

// take locks the job a batch works on. again is true when the field still
// has an open job that this statement did not return: the row it waited for
// was closed meanwhile, so the caller looks again.
func take(ctx context.Context, tx pgx.Tx, tenant, fieldID string) (j job, found, again bool, err error) {
	sql, args, lock := `SELECT id, field_id, coalesce(last_id,''), definition `+openJobs, []any{tenant}, " FOR UPDATE SKIP LOCKED"
	if fieldID != "" {
		sql, args, lock = sql+" AND field_id=$2", append(args, fieldID), " FOR UPDATE"
	}
	err = tx.QueryRow(ctx, sql+" ORDER BY created_at, id LIMIT 1"+lock, args...).Scan(&j.id, &j.fieldID, &j.lastID, &j.definition)
	switch {
	case err == nil:
		return j, true, false, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return j, false, false, err
	case fieldID == "":
		return j, false, false, nil
	}
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT `+openJobs+` AND field_id=$2)`, tenant, fieldID).Scan(&again)
	return j, false, again, err
}

// run works on the locked job j: it ends a job whose field is gone or
// carries another definition (the change that made it queued its own), and
// otherwise calculates the next batch and saves the position.
func run(ctx context.Context, tx pgx.Tx, tenant string, j job) error {
	snapshot, err := metadata.Load(ctx, tx, tenant)
	if err != nil {
		return err
	}
	master, field, current, err := jobField(snapshot, j)
	if err != nil {
		return err
	}
	if !current {
		_, err = tx.Exec(ctx, `UPDATE sc_setup.rollup_jobs SET status='Done', updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenant, j.id)
		return err
	}
	if batchFault != nil {
		if err = batchFault(); err != nil {
			return err
		}
	}
	last, done, err := records.Bind(tx, execution(tenant), snapshot).RollupBatch(ctx, master, field, j.lastID, BatchSize)
	if err != nil {
		return err
	}
	status := "Running"
	if done {
		status = "Done"
	}
	if _, err = tx.Exec(ctx, `UPDATE sc_setup.rollup_jobs SET last_id=nullif($3,''), status=$4, error=NULL, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		tenant, j.id, last, status); err != nil {
		return err
	}
	if done {
		// The field is right again, so its earlier failures no longer count.
		if _, err = tx.Exec(ctx, `DELETE FROM sc_setup.rollup_jobs WHERE tenant_id=$1 AND field_id=$2 AND status='Failed'`, tenant, j.fieldID); err != nil {
			return err
		}
	}
	if afterBatch != nil {
		afterBatch()
	}
	return nil
}

// jobField finds the master object and roll-up field of j. current is false
// when the field is gone, is no roll-up, or carries another definition than
// the one j was queued for.
func jobField(snapshot metadata.Snapshot, j job) (master, field string, current bool, err error) {
	var queued metadata.Summary
	if err = json.Unmarshal(j.definition, &queued); err != nil {
		return "", "", false, fmt.Errorf("roll-up job %s: definition: %w", j.id, err)
	}
	want, err := json.Marshal(queued)
	if err != nil {
		return "", "", false, err
	}
	for _, o := range snapshot.Objects {
		for _, f := range o.Fields {
			if f.ID != j.fieldID {
				continue
			}
			if f.Options.Summary == nil {
				return "", "", false, nil
			}
			have, err := json.Marshal(*f.Options.Summary)
			if err != nil {
				return "", "", false, err
			}
			return o.Name, f.Name, bytes.Equal(have, want), nil
		}
	}
	return "", "", false, nil
}

// markFailed ends the open job id as Failed with cause's text, in a second
// tenant transaction after the batch's own rolled back.
func markFailed(ctx context.Context, pool *pgxpool.Pool, tenant, id string, cause error) error {
	return scoped(ctx, pool, tenant, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sc_setup.rollup_jobs SET status='Failed', error=$3, updated_at=now() WHERE tenant_id=$1 AND id=$2 AND status IN ('Pending','Running')`,
			tenant, id, cause.Error())
		return err
	})
}

// tenantList lists every tenant in byte order of its id, the order
// RunNext compares in.
func tenantList(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	rows, err := pool.Query(ctx, `SELECT id FROM public.tenants ORDER BY id COLLATE "C"`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// scoped runs fn in one transaction with the tenant set, so row-level
// security shows only that tenant's rows.
func scoped(ctx context.Context, pool *pgxpool.Pool, tenant string, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			return err
		}
		return fn(tx)
	})
}

// eachTenant runs fn once per tenant, each in its own scoped transaction.
func eachTenant(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx, string) error) error {
	tenants, err := tenantList(ctx, pool)
	if err != nil {
		return err
	}
	for _, tenant := range tenants {
		if err = scoped(ctx, pool, tenant, func(tx pgx.Tx) error { return fn(tx, tenant) }); err != nil {
			return err
		}
	}
	return nil
}
