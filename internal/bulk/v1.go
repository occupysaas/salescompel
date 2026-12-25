package bulk

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/policy"
	"salescompel/internal/recordid"
)

// Bulk API 1.0 (Plan 91): the job level of the facade. The wire contract is
// the public Bulk API Developer Guide; see docs/compat/plan-91-bulk-api-1.md.

// 1.0 job content types.
const (
	V1CSV  = "CSV"
	V1XML  = "XML"
	V1JSON = "JSON"
)

// v1IngestOps and v1QueryOps are the 1.0 operations (the guide's spelling).
var (
	v1IngestOps = map[string]bool{"insert": true, "update": true, "upsert": true, "delete": true, "hardDelete": true}
	v1QueryOps  = map[string]bool{"query": true, "queryall": true}

	v1ContentTypes = map[string]bool{V1CSV: true, V1XML: true, V1JSON: true}
)

// V1JobSpec is a 1.0 job as jobInfo asks for it.
type V1JobSpec struct {
	Operation, Object, ExternalIDField, AssignmentRuleID string
	ContentType, ConcurrencyMode                         string
}

// V1Job is a 1.0 job with its batches, as the wire renders it. Batches are
// in creation order.
type V1Job struct {
	Job     Job
	Batches []Job
}

// V1BatchState is a 1.0 batch state.
type V1BatchState string

const (
	V1Queued       V1BatchState = "Queued"
	V1InProgress   V1BatchState = "InProgress"
	V1Completed    V1BatchState = "Completed"
	V1Failed       V1BatchState = "Failed"
	V1NotProcessed V1BatchState = "Not Processed"
)

// V1BatchStateOf maps a batch row to its 1.0 state.
func V1BatchStateOf(j Job) V1BatchState {
	if o, ok := j.v1(); ok && o.Hold {
		return V1Queued // held for serial processing
	}
	switch j.State {
	case StateUploadComplete:
		if j.ClaimedBy == "" {
			return V1Queued
		}
		return V1InProgress
	case StateInProgress:
		return V1InProgress
	case StateJobComplete:
		return V1Completed
	case StateFailed:
		return V1Failed
	case StateAborted:
		return V1NotProcessed
	}
	return V1Queued
}

// State is the job's 1.0 state: the guide's Open, Closed, Aborted or Failed.
// A closed job whose batches still run is Closed; a job with failed batches is
// Closed too (D91-04).
func (v V1Job) State() string {
	switch v.Job.State {
	case StateAborted:
		return "Aborted"
	case StateFailed:
		return "Failed"
	case StateJobComplete:
		return "Closed"
	}
	if o, ok := v.Job.v1(); ok && o.Closed {
		return "Closed"
	}
	return "Open"
}

// Counts is numberBatchesQueued, InProgress, Completed and Failed; Total is
// their sum plus Not Processed batches.
func (v V1Job) Counts() (queued, inProgress, completed, failed, total int) {
	for _, b := range v.Batches {
		total++
		switch V1BatchStateOf(b) {
		case V1Queued:
			queued++
		case V1InProgress:
			inProgress++
		case V1Completed:
			completed++
		case V1Failed:
			failed++
		}
	}
	return
}

// Records is numberRecordsProcessed and numberRecordsFailed.
func (v V1Job) Records() (processed, failed int) {
	for _, b := range v.Batches {
		processed += b.RecordsProcessed
		failed += b.RecordsFailed
	}
	return
}

// Times is totalProcessingTime, apiActiveProcessingTime and the retries.
func (v V1Job) Times() (total, apiActive int64, retries int) {
	for _, b := range v.Batches {
		total += b.TotalProcessingMS
		apiActive += b.APIActiveProcessingMS
		retries += b.Retries
	}
	return
}

// Modstamp is the latest change of the job or one of its batches.
func (v V1Job) Modstamp() time.Time {
	latest := v.Job.SystemModstamp
	for _, b := range v.Batches {
		if b.SystemModstamp.After(latest) {
			latest = b.SystemModstamp
		}
	}
	return latest
}

// ContentType is the job's 1.0 content type (CSV, XML or JSON).
func (v V1Job) ContentType() string {
	if v.Job.ContentType == "" {
		return V1XML
	}
	return v.Job.ContentType
}

// JSONResponse reports whether the job's answers are JSON: the guide returns
// XML for CSV and XML jobs and JSON for JSON jobs.
func (v V1Job) JSONResponse() bool { return v.ContentType() == V1JSON }

// IsQuery reports whether the job runs a bulk query.
func (v V1Job) IsQuery() bool { return v.Job.Kind == KindQuery }

// CreateV1 validates spec and stores a 1.0 job. It checks the object and
// permissions through validate (ingest) or Describe (query), and consumes no
// Bulk allowance: its batches do.
func (s *Service) CreateV1(ctx context.Context, p policy.Principal, spec V1JobSpec) (Job, error) {
	ct := strings.ToUpper(or(spec.ContentType, V1XML)) // XML is the 1.0 default
	if !v1ContentTypes[ct] {
		return Job{}, fault(400, "InvalidContentType", "Content type not supported: "+spec.ContentType)
	}
	concurrency := or(spec.ConcurrencyMode, "Parallel")
	if concurrency != "Parallel" && concurrency != "Serial" {
		return Job{}, fault(400, "InvalidConcurrencyMode", "Concurrency mode not supported: "+spec.ConcurrencyMode)
	}
	op := spec.Operation
	if strings.EqualFold(op, "queryall") {
		op = "queryall"
	} else {
		op = strings.ToLower(op)
	}
	var j Job
	if v1QueryOps[op] {
		if strings.TrimSpace(spec.Object) == "" {
			return Job{}, invalidJob("InvalidJob : Object not specified")
		}
		o, e := s.Records.Describe(ctx, p, spec.Object)
		if errors.Is(e, ErrUnknownObject) {
			return Job{}, invalidJob("InvalidJob : Unable to find object: %s", spec.Object)
		} else if e != nil {
			return Job{}, e
		}
		j = Job{Tenant: p.Tenant, Kind: KindQuery, Operation: op, Object: o.Name, ContentType: ct, ColumnDelimiter: "COMMA", LineEnding: "LF", APIVersion: DefaultAPIVersion}
		if p.Role != "" {
			j.CreatorRole = p.Role
		} else {
			j.CreatedByID = p.User
		}
	} else {
		js := JobSpec{Kind: KindIngest, Object: spec.Object, Operation: spec.Operation, ExternalIDField: spec.ExternalIDField,
			AssignmentRuleID: spec.AssignmentRuleID, ContentType: "CSV", ColumnDelimiter: "COMMA", LineEnding: "LF", APIVersion: DefaultAPIVersion}
		jj, e := s.validate(ctx, p, js)
		if e != nil {
			return Job{}, e
		}
		jj.ContentType = ct
		j = jj
	}
	var e error
	if j.ID, e = recordid.New("750"); e != nil {
		return Job{}, e
	}
	j.Options = mergeOptions(v1JSON(v1Options{Role: v1RoleJob, ConcurrencyMode: concurrency}), j.Options)
	if e = s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		return transition(ctx, tx, &j, StateOpen, s.now())
	}); e != nil {
		return Job{}, e
	}
	return j, nil
}

// GetV1 returns a 1.0 job with its batches, as p may see it.
func (s *Service) GetV1(ctx context.Context, p policy.Principal, id string) (V1Job, error) {
	var v V1Job
	e := s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		var e error
		if v, e = s.v1View(ctx, tx, p, id, false); e != nil {
			return e
		}
		return nil
	})
	return v, e
}

// v1View loads a 1.0 job and its batches. It locks the job when lock is set.
func (s *Service) v1View(ctx context.Context, tx pgx.Tx, p policy.Principal, id string, lock bool) (V1Job, error) {
	j, e := loadJob(ctx, tx, p.Tenant, id, lock)
	if e != nil {
		return V1Job{}, e
	}
	o, ok := j.v1()
	if !ok || o.Role != v1RoleJob || !visible(p, j) || j.Kind != KindIngest && j.Kind != KindQuery {
		return V1Job{}, errUnknownJob()
	}
	v := V1Job{Job: j}
	rows, e := tx.Query(ctx, "SELECT "+jobColumns+` FROM sc_bulk.jobs
 WHERE tenant_id=$1 AND options->>'parent'=$2 ORDER BY (options->>'seq')::int,id`, p.Tenant, id)
	if e != nil {
		return V1Job{}, e
	}
	defer rows.Close()
	for rows.Next() {
		b, e := scanJob(rows)
		if e != nil {
			return V1Job{}, e
		}
		b.Uploaded = true
		v.Batches = append(v.Batches, b)
	}
	return v, rows.Err()
}

// UpdateV1 closes or aborts a 1.0 job. to is "Closed" or "Aborted". An abort
// also stops every queued batch; running batches finish (the guide).
func (s *Service) UpdateV1(ctx context.Context, p policy.Principal, id, to string) (V1Job, error) {
	if to != "Closed" && to != "Aborted" {
		return V1Job{}, fault(400, "InvalidJobState", "Job state not supported: "+to)
	}
	var v V1Job
	e := s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		var e error
		if v, e = s.v1View(ctx, tx, p, id, true); e != nil {
			return e
		}
		switch v.Job.State {
		case StateOpen:
		case StateAborted:
			return fault(400, "InvalidJobState", "Job is already Aborted")
		default:
			return fault(400, "InvalidJobState", "Job is already Closed")
		}
		if to == "Aborted" {
			return transition(ctx, tx, &v.Job, StateAborted, s.now())
		}
		o, _ := v.Job.v1()
		if o.Closed {
			return fault(400, "InvalidJobState", "Job is already Closed")
		}
		o.Closed = true
		_, e = tx.Exec(ctx, `UPDATE sc_bulk.jobs SET options=options||$3::jsonb,system_modstamp=$4 WHERE tenant_id=$1 AND id=$2`,
			p.Tenant, id, `{"closed":true}`, s.now())
		return e
	})
	if e != nil {
		return V1Job{}, e
	}
	// Outside the parent's transaction: promote the next serial batch when
	// nothing is running, or close a job with no batches.
	if to == "Closed" {
		if e := s.v1Promote(ctx, p.Tenant, id); e != nil {
			return V1Job{}, e
		}
		return s.GetV1(ctx, p, id)
	}
	if e := s.v1AbortQueued(ctx, p.Tenant, id); e != nil {
		return V1Job{}, e
	}
	return s.GetV1(ctx, p, id)
}

// v1AbortQueued stops a parent's batches that have not started, one
// transaction each, skipping rows another request holds.
func (s *Service) v1AbortQueued(ctx context.Context, tenant, parent string) error {
	for {
		done := true
		e := s.tenantTx(ctx, tenant, func(tx pgx.Tx) error {
			var id string
			e := tx.QueryRow(ctx, `SELECT id FROM sc_bulk.jobs WHERE tenant_id=$1 AND options->>'parent'=$2
 AND state IN ('Open','UploadComplete') ORDER BY created_date,id LIMIT 1 FOR UPDATE SKIP LOCKED`, tenant, parent).Scan(&id)
			if errors.Is(e, pgx.ErrNoRows) {
				return nil
			} else if e != nil {
				return e
			}
			done = false
			j, e := loadJob(ctx, tx, tenant, id, false)
			if e != nil {
				return e
			}
			return transition(ctx, tx, &j, StateAborted, s.now())
		})
		if e != nil {
			return e
		}
		if done {
			return nil
		}
	}
}

// DeleteV1 removes a terminal 1.0 job and its batches, as 2.0 Delete does.
func (s *Service) DeleteV1(ctx context.Context, p policy.Principal, id string) error {
	return s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		v, e := s.v1View(ctx, tx, p, id, true)
		if e != nil {
			return e
		}
		if !terminal(v.Job.State) {
			return errDeleteNotFinished()
		}
		for _, b := range v.Batches {
			if !terminal(b.State) {
				return errDeleteNotFinished()
			}
		}
		ids := []string{id}
		for _, b := range v.Batches {
			ids = append(ids, b.ID)
		}
		for _, del := range ids {
			if e = s.Files.DeleteJob(ctx, tx, p.Tenant, del); e != nil {
				return e
			}
			if _, e = tx.Exec(ctx, "DELETE FROM sc_bulk.jobs WHERE tenant_id=$1 AND id=$2", p.Tenant, del); e != nil {
				return e
			}
			if e = appendEvent(ctx, tx, p.Tenant, del, stateDeleted, s.now()); e != nil {
				return e
			}
		}
		return nil
	})
}
