package bulk

import (
	"bytes"
	"context"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bulk/bulkstore"
	"salescompel/internal/policy"
)

// Bulk API 1.0 (Plan 91): batches. Each batch is an ordinary 2.0 job row that
// the existing worker runs; the parent job only aggregates them.

// V1MaxBatchRecords is the guide's most records in one batch.
const V1MaxBatchRecords = 10000

// requestKey names the stored original payload of an XML or JSON batch (the
// upload holds the converted CSV).
func requestKey(tenant, batch string) bulkstore.Key {
	return bulkstore.Key{Tenant: tenant, Job: batch, Name: "request"}
}

// AddV1Batch adds one batch to a 1.0 job and returns its row. mediaType is
// the parsed request Content-Type; body is the payload. For a query job the
// body is the SOQL text.
func (s *Service) AddV1Batch(ctx context.Context, p policy.Principal, jobID, mediaType string, body []byte) (Job, error) {
	var parent V1Job
	var seq int
	e := s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		var e error
		if parent, e = s.v1View(ctx, tx, p, jobID, true); e != nil {
			return e
		}
		if parent.Job.State != StateOpen {
			return fault(400, "InvalidJobState", "Job is not open")
		}
		if o, _ := parent.Job.v1(); o.Closed {
			return fault(400, "InvalidJobState", "Job is not open")
		}
		seq = len(parent.Batches) + 1
		return nil
	})
	if e != nil {
		return Job{}, e
	}
	ct := parent.ContentType()
	want := map[string]string{V1CSV: "text/csv", V1XML: "application/xml", V1JSON: "application/json"}[ct]
	if ct == V1XML && mediaType == "text/xml" {
		mediaType = "application/xml"
	}
	if mediaType != want {
		return Job{}, fault(400, "InvalidBatch", "Content-Type must be "+want+" for a job of type "+ct)
	}
	var csvData []byte
	lineEnding := "LF"
	soql := ""
	if parent.IsQuery() {
		soql = strings.TrimSpace(string(body))
		if soql == "" {
			return Job{}, fault(400, "InvalidBatch", "The batch has no query")
		}
	} else {
		var e error
		if csvData, lineEnding, _, e = V1ToCSV(body, ct); e != nil {
			return Job{}, e
		}
		if ct == V1CSV {
			if e := v1CheckCSVRows(csvData, lineEnding); e != nil {
				return Job{}, e
			}
		}
	}
	spec := JobSpec{APIVersion: DefaultAPIVersion, IDPrefix: "751",
		Options: v1JSON(v1Options{Role: v1RoleBatch, Parent: jobID, Seq: seq, Hold: true})}
	if parent.IsQuery() {
		spec.Kind, spec.Query = KindQuery, soql
		spec.Operation = "query"
		if parent.Job.Operation == "queryall" {
			spec.Operation = "queryAll"
		}
	} else {
		spec.Kind, spec.Object, spec.Operation = KindIngest, parent.Job.Object, parent.Job.Operation
		spec.ExternalIDField, spec.ContentType = parent.Job.ExternalIDField, "CSV"
		spec.ColumnDelimiter, spec.LineEnding = "COMMA", lineEnding
	}
	child, e := s.Create(ctx, p, spec)
	if e != nil {
		return Job{}, e
	}
	cleanup := func(e error) (Job, error) {
		s.v1AbortBatch(ctx, p.Tenant, child.ID)
		return Job{}, e
	}
	if parent.IsQuery() {
		// The SOQL is the request; no upload.
	} else {
		if ct != V1CSV {
			if e := s.stage(ctx, requestKey(p.Tenant, child.ID), bytes.NewReader(body)); e != nil {
				return cleanup(e)
			}
		}
		if e := s.upload(ctx, p, child.ID, bytes.NewReader(csvData), false); e != nil {
			return cleanup(e)
		}
		if _, e := s.setState(ctx, p, KindIngest, child.ID, StateUploadComplete, false); e != nil {
			return cleanup(e)
		}
	}
	// Release the batch when it may run; others wait for their turn.
	if o, _ := parent.Job.v1(); o.ConcurrencyMode == "Serial" {
		e = s.v1Promote(ctx, p.Tenant, jobID)
	} else {
		e = s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error { return v1SetHold(ctx, tx, p.Tenant, child.ID, false) })
	}
	if e != nil {
		return cleanup(e)
	}
	// A job aborted while the batch was being added owns it.
	e = s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		pj, e := loadJob(ctx, tx, p.Tenant, jobID, false)
		if e != nil {
			return e
		}
		if pj.State != StateAborted && pj.State != StateFailed {
			return nil
		}
		cur, e := loadJob(ctx, tx, p.Tenant, child.ID, true)
		if e == nil && !terminal(cur.State) {
			e = transition(ctx, tx, &cur, StateAborted, s.now())
		}
		return e
	})
	if e != nil {
		return Job{}, e
	}
	if e = s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		var e error
		child, e = loadAnyBatch(ctx, tx, p, jobID, child.ID, false)
		return e
	}); e != nil {
		return Job{}, e
	}
	return child, nil
}

// v1AbortBatch ends a child that a failed request created.
func (s *Service) v1AbortBatch(ctx context.Context, tenant, id string) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	_ = s.tenantTx(cleanup, tenant, func(tx pgx.Tx) error {
		j, e := loadJob(cleanup, tx, tenant, id, true)
		if e != nil || terminal(j.State) {
			return e
		}
		return transition(cleanup, tx, &j, StateAborted, s.now())
	})
}

// loadAnyBatch reads a batch of jobID that p may see.
func loadAnyBatch(ctx context.Context, tx pgx.Tx, p policy.Principal, jobID, batchID string, lock bool) (Job, error) {
	j, e := loadJob(ctx, tx, p.Tenant, batchID, lock)
	if e != nil {
		return Job{}, e
	}
	parent, ok := j.v1Parent()
	if !ok || parent != jobID || !visible(p, j) {
		return Job{}, errUnknownJob()
	}
	return j, nil
}

// GetV1Batch returns one batch of a 1.0 job.
func (s *Service) GetV1Batch(ctx context.Context, p policy.Principal, jobID, batchID string) (Job, error) {
	var j Job
	e := s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		var e error
		j, e = loadAnyBatch(ctx, tx, p, jobID, batchID, false)
		return e
	})
	return j, e
}

// ListV1Batches returns a job's batches in creation order.
func (s *Service) ListV1Batches(ctx context.Context, p policy.Principal, jobID string) ([]Job, error) {
	var out []Job
	e := s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		v, e := s.v1View(ctx, tx, p, jobID, false)
		if e != nil {
			return e
		}
		out = v.Batches
		return nil
	})
	return out, e
}

// V1Request opens a batch's original request: the payload as uploaded for an
// ingest batch, the SOQL for a query batch, with its content type.
func (s *Service) V1Request(ctx context.Context, p policy.Principal, jobID, batchID string) (io.Reader, string, error) {
	var j Job
	var parent Job
	e := s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		var e error
		if j, e = loadAnyBatch(ctx, tx, p, jobID, batchID, false); e != nil {
			return e
		}
		parent, e = loadJob(ctx, tx, p.Tenant, jobID, false)
		return e
	})
	if e != nil {
		return nil, "", e
	}
	if j.Kind == KindQuery {
		return strings.NewReader(j.Query), "text/plain; charset=UTF-8", nil
	}
	ct := map[string]string{V1CSV: "text/csv; charset=UTF-8", V1XML: "text/xml; charset=UTF-8", V1JSON: "application/json; charset=UTF-8"}[parent.ContentType]
	key := uploadKey(j.Tenant, j.ID)
	if parent.ContentType != V1CSV {
		key = requestKey(j.Tenant, j.ID)
	}
	return s.readFile(ctx, key), ct, nil
}
