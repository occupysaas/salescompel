package bulk

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/bulk/bulkstore"
	"salescompel/internal/policy"
	"salescompel/internal/recordid"
)

// MaxUploadBytes is the per-request upload limit (100 MB).
const MaxUploadBytes int64 = 100 << 20

// Service runs Bulk API jobs for every submitter: the HTTP handlers and,
// later, Go callers (Plan 45). Principals must have their permissions
// resolved, as the HTTP layer's are. Pool is the records login.
type Service struct {
	Pool  *pgxpool.Pool
	Files bulkstore.Files
	// SweepBlobs, when set, runs per tenant in Housekeep and returns how many
	// stored file bodies it deleted.
	SweepBlobs func(ctx context.Context, tenant string) (int, error)
	Records    Records
	Clock      func() time.Time
	// UploadLimit overrides MaxUploadBytes when set (tests).
	UploadLimit int64
	// ListPageSize overrides the job list page size when set (tests).
	ListPageSize int
	// ChunkSize overrides DefaultChunk, the rows per ingest transaction, when
	// set (tests).
	ChunkSize int
	// QueryPageRows overrides PageRows, the rows per stored query result
	// page, when set (tests).
	QueryPageRows int
	// tenantScope, when set, is the only tenants workers and housekeeping
	// visit (tests).
	tenantScope []string
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) uploadLimit() int64 {
	if s.UploadLimit > 0 {
		return s.UploadLimit
	}
	return MaxUploadBytes
}

// tenantTx runs fn in one transaction with the tenant row-security setting,
// as metadeploy.Engine.scoped does.
func (s *Service) tenantTx(ctx context.Context, tenant string, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", tenant); e != nil {
			return e
		}
		return fn(tx)
	})
}

func newJobID() (string, error) { return recordid.New("750") }

func uploadKey(tenant, job string) bulkstore.Key {
	return bulkstore.Key{Tenant: tenant, Job: job, Name: "upload"}
}

// Create validates spec and stores the job: Open for ingest, UploadComplete
// for query (D32-07). A valid job over the tenant's daily allowance is
// refused (D48-25).
func (s *Service) Create(ctx context.Context, p policy.Principal, spec JobSpec) (Job, error) {
	j, e := s.validate(ctx, p, spec)
	if e != nil {
		return Job{}, e
	}
	if len(spec.Options) > 0 {
		j.Options = mergeOptions(spec.Options, j.Options)
	}
	prefix := "750"
	if spec.IDPrefix != "" {
		prefix = spec.IDPrefix
	}
	if j.ID, e = recordid.New(prefix); e != nil {
		return Job{}, e
	}
	initial := StateOpen
	if j.Kind == KindQuery {
		initial = StateUploadComplete
	}
	checked := false
	e = s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		now := s.now()
		if e := checkAllowance(ctx, tx, p.Tenant, j.Kind, now); e != nil {
			return e
		}
		checked = true
		return transition(ctx, tx, &j, initial, now)
	})
	var refusal *Error
	if e != nil && !checked && !errors.As(e, &refusal) {
		e = errUsageUnknown(e)
	}
	return j, e
}

// SetState is a submitter's state change: UploadComplete closes an Open
// ingest job that has its upload, Aborted stops a job that has not finished.
// Every other target is refused with Salesforce's text.
func (s *Service) SetState(ctx context.Context, p policy.Principal, kind Kind, id string, to State) (Job, error) {
	return s.setState(ctx, p, kind, id, to, true)
}

// setState is SetState; v2 false lets the Bulk API 1.0 facade reach its rows
// (Plan 91).
func (s *Service) setState(ctx context.Context, p policy.Principal, kind Kind, id string, to State, v2 bool) (Job, error) {
	switch to {
	case StateOpen, StateUploadComplete, StateInProgress, StateJobComplete, StateFailed, StateAborted:
	default:
		return Job{}, errBadStateValue()
	}
	var j Job
	e := s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		var e error
		if v2 {
			j, e = s.load(ctx, tx, p, kind, id, true)
		} else {
			j, e = s.loadAny(ctx, tx, p, kind, id, true)
		}
		if e != nil {
			return e
		}
		switch {
		case to == StateUploadComplete && j.State != StateOpen:
			return errCloseNotOpen()
		case to == StateUploadComplete && !j.Uploaded:
			return errNoContent(j.ID)
		case to == StateAborted && terminal(j.State):
			return errAbortFinished()
		case to != StateUploadComplete && to != StateAborted:
			return errBadStateChange(to)
		}
		return transition(ctx, tx, &j, to, s.now())
	})
	return j, e
}

// Get returns a job p may see.
func (s *Service) Get(ctx context.Context, p policy.Principal, kind Kind, id string) (Job, error) {
	var j Job
	e := s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		var e error
		j, e = s.load(ctx, tx, p, kind, id, false)
		return e
	})
	return j, e
}

// Delete removes a finished or aborted job with its files and rows, and
// records a Deleted event (D32-32).
func (s *Service) Delete(ctx context.Context, p policy.Principal, kind Kind, id string) error {
	return s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		j, e := s.load(ctx, tx, p, kind, id, true)
		if e != nil {
			return e
		}
		if !terminal(j.State) {
			return errDeleteNotFinished()
		}
		if e = s.Files.DeleteJob(ctx, tx, j.Tenant, j.ID); e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, "DELETE FROM sc_bulk.jobs WHERE tenant_id=$1 AND id=$2", j.Tenant, j.ID); e != nil {
			return e // ingest_rows go with the job (foreign key cascade)
		}
		return appendEvent(ctx, tx, j.Tenant, j.ID, stateDeleted, s.now())
	})
}

// load reads a job of kind that p may see (D32-05), or NOT_FOUND. Bulk API
// 2.0 paths never see a Bulk API 1.0 row (Plan 91).
func (s *Service) load(ctx context.Context, tx pgx.Tx, p policy.Principal, kind Kind, id string, lock bool) (Job, error) {
	j, e := s.loadAny(ctx, tx, p, kind, id, lock)
	if e != nil {
		return Job{}, e
	}
	if j.isV1() {
		return Job{}, errUnknownJob()
	}
	return j, nil
}

// loadAny is load without the API-family rule: the 1.0 handlers and the
// worker use it.
func (s *Service) loadAny(ctx context.Context, tx pgx.Tx, p policy.Principal, kind Kind, id string, lock bool) (Job, error) {
	j, e := loadJob(ctx, tx, p.Tenant, id, lock)
	if e != nil {
		return Job{}, e
	}
	if j.Kind != kind || !visible(p, j) {
		return Job{}, errUnknownJob()
	}
	if j.Kind == KindIngest && (j.State == StateOpen || j.State == StateAborted) {
		n, e := s.Files.NextSeq(ctx, tx, uploadKey(j.Tenant, j.ID))
		if e != nil {
			return Job{}, e
		}
		j.Uploaded = n > 0
	}
	return j, nil
}

// visible: a user sees the jobs they created, a role token those created
// under its role; View All Data or Modify All Data sees every job.
func visible(p policy.Principal, j Job) bool {
	if sys := p.Perms.System(); sys.ViewAllData || sys.ModifyAllData {
		return true
	}
	if p.Role != "" {
		return j.CreatorRole == p.Role
	}
	return j.CreatorRole == "" && j.CreatedByID == p.User
}

const jobColumns = `tenant_id,id,kind,object,operation,coalesce(external_id_field,''),coalesce(soql,''),column_delimiter,line_ending,content_type,api_version,
 options,coalesce(created_by_id,''),coalesce(creator_role,''),state,records_processed,records_failed,retries,reclaims,total_processing_ms,
 api_active_processing_ms,coalesce(error_message,''),created_date,system_modstamp,finished_date,coalesce(claimed_by,''),lease_until`

func scanJob(r pgx.Row) (Job, error) {
	var j Job
	var kind, state string
	e := r.Scan(&j.Tenant, &j.ID, &kind, &j.Object, &j.Operation, &j.ExternalIDField, &j.Query, &j.ColumnDelimiter, &j.LineEnding, &j.ContentType,
		&j.APIVersion, &j.Options, &j.CreatedByID, &j.CreatorRole, &state, &j.RecordsProcessed, &j.RecordsFailed, &j.Retries, &j.Reclaims,
		&j.TotalProcessingMS, &j.APIActiveProcessingMS, &j.ErrorMessage, &j.CreatedDate, &j.SystemModstamp, &j.FinishedDate, &j.ClaimedBy, &j.LeaseUntil)
	j.Kind, j.State = Kind(kind), State(state)
	return j, e
}

// loadJob reads one job row in tx, locking it when lock is set. An unknown
// id is NOT_FOUND. It applies no visibility rule: workers and housekeeping
// use it directly.
func loadJob(ctx context.Context, tx pgx.Tx, tenant, id string, lock bool) (Job, error) {
	q := "SELECT " + jobColumns + " FROM sc_bulk.jobs WHERE tenant_id=$1 AND id=$2"
	if lock {
		q += " FOR UPDATE"
	}
	j, e := scanJob(tx.QueryRow(ctx, q, tenant, id))
	if errors.Is(e, pgx.ErrNoRows) {
		return Job{}, errUnknownJob()
	}
	return j, e
}
