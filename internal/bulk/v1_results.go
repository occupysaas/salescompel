package bulk

import (
	"context"
	"errors"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/policy"
)

// Bulk API 1.0 (Plan 91): a batch's request and results.

// V1ResultRow is one attempted record of an ingest batch, as the 1.0 result
// resource reports it.
type V1ResultRow struct {
	No      int
	ID      string
	Success bool
	Created bool
	Error   string
}

// v1BatchFor reads a finished batch of jobID that p may see. It refuses a
// batch that has not finished.
func (s *Service) v1BatchFor(ctx context.Context, p policy.Principal, jobID, batchID string) (Job, error) {
	var j Job
	e := s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		var e error
		if j, e = loadAnyBatch(ctx, tx, p, jobID, batchID, false); e != nil {
			return e
		}
		switch V1BatchStateOf(j) {
		case V1Completed, V1Failed:
			return nil
		}
		return fault(400, "InvalidJobState", "The batch has not finished")
	})
	return j, e
}

// V1IngestResults walks an ingest batch's committed rows in row order, one
// page of rows per transaction.
func (s *Service) V1IngestResults(ctx context.Context, p policy.Principal, jobID, batchID string, fn func(V1ResultRow) error) error {
	j, e := s.v1BatchFor(ctx, p, jobID, batchID)
	if e != nil {
		return e
	}
	if j.Kind != KindIngest {
		return fault(400, "InvalidBatch", "This batch is a query batch")
	}
	for after := 0; ; {
		var rows []V1ResultRow
		e := s.tenantTx(ctx, j.Tenant, func(tx pgx.Tx) error {
			q, e := tx.Query(ctx, `SELECT row_no,coalesce(record_id,''),outcome='success',created,coalesce(error,'')
 FROM sc_bulk.ingest_rows WHERE tenant_id=$1 AND job_id=$2 AND row_no>$3 ORDER BY row_no LIMIT 1000`, j.Tenant, j.ID, after)
			if e != nil {
				return e
			}
			defer q.Close()
			for q.Next() {
				var r V1ResultRow
				if e := q.Scan(&r.No, &r.ID, &r.Success, &r.Created, &r.Error); e != nil {
					return e
				}
				rows = append(rows, r)
			}
			return q.Err()
		})
		if e != nil {
			return e
		}
		if len(rows) == 0 {
			return nil
		}
		for _, r := range rows {
			if e := fn(r); e != nil {
				return e
			}
			after = r.No
		}
	}
}

// V1QueryResultPages is the query batch's result ids: one per stored page,
// numbered from 1.
func (s *Service) V1QueryResultPages(ctx context.Context, p policy.Principal, jobID, batchID string) ([]int, error) {
	j, e := s.v1BatchFor(ctx, p, jobID, batchID)
	if e != nil {
		return nil, e
	}
	if j.Kind != KindQuery {
		return nil, fault(400, "InvalidBatch", "This batch is an ingest batch")
	}
	var pages []int
	e = s.tenantTx(ctx, j.Tenant, func(tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `SELECT DISTINCT name FROM sc_bulk.files WHERE tenant_id=$1 AND job_id=$2 AND name LIKE 'query-page-%'`, j.Tenant, j.ID)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			if e := rows.Scan(&name); e != nil {
				return e
			}
			if n, e := strconv.Atoi(strings.TrimPrefix(name, "query-page-")); e == nil && n > 0 {
				pages = append(pages, n)
			}
		}
		if e := rows.Err(); e != nil {
			return e
		}
		sort.Ints(pages)
		return nil
	})
	return pages, e
}

// V1QueryPage opens one stored result page of a query batch for reading. The
// reader is CSV with the query header; the platform renders other formats.
func (s *Service) V1QueryPage(ctx context.Context, p policy.Principal, jobID, batchID string, page int) (io.Reader, error) {
	j, e := s.v1BatchFor(ctx, p, jobID, batchID)
	if e != nil {
		return nil, e
	}
	if j.Kind != KindQuery {
		return nil, fault(400, "InvalidBatch", "This batch is an ingest batch")
	}
	pages, e := s.V1QueryResultPages(ctx, p, jobID, batchID)
	if e != nil {
		return nil, e
	}
	found := false
	for _, n := range pages {
		if n == page {
			found = true
		}
	}
	if !found {
		return nil, errUnknownJob()
	}
	return s.readFile(ctx, pageKey(j.Tenant, j.ID, page)), nil
}

// V1IngestResultRow is one attempted record, by its row number.
func (s *Service) V1IngestResultRow(ctx context.Context, p policy.Principal, jobID, batchID string, no int) (V1ResultRow, error) {
	j, e := s.v1BatchFor(ctx, p, jobID, batchID)
	if e != nil {
		return V1ResultRow{}, e
	}
	if j.Kind != KindIngest {
		return V1ResultRow{}, fault(400, "InvalidBatch", "This batch is a query batch")
	}
	var r V1ResultRow
	e = s.tenantTx(ctx, j.Tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT row_no,coalesce(record_id,''),outcome='success',created,coalesce(error,'')
 FROM sc_bulk.ingest_rows WHERE tenant_id=$1 AND job_id=$2 AND row_no=$3`, j.Tenant, j.ID, no).Scan(&r.No, &r.ID, &r.Success, &r.Created, &r.Error)
	})
	if errors.Is(e, pgx.ErrNoRows) {
		return V1ResultRow{}, errUnknownJob()
	}
	return r, e
}

// V1BatchMessage is the stateMessage of a batch: the failure reason, if any.
func V1BatchMessage(j Job) string {
	if V1BatchStateOf(j) == V1Failed {
		return j.ErrorMessage
	}
	return ""
}
