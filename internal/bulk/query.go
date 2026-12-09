package bulk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bulk/bulkstore"
	"salescompel/internal/contract"
	"salescompel/internal/soql"
)

// PageRows is the most rows one stored query result page holds.
const PageRows = 50000

// maxQueryBatch bounds the rows the engine hands over at once.
const maxQueryBatch = 2000

func (s *Service) pageRows() int {
	if s.QueryPageRows > 0 {
		return s.QueryPageRows
	}
	return PageRows
}

func pageKey(tenant, job string, page int) bulkstore.Key {
	return bulkstore.Key{Tenant: tenant, Job: job, Name: fmt.Sprintf("query-page-%d", page)}
}

// ProcessQuery runs one claimed query job. It moves an UploadComplete job to
// InProgress and reads the query as the job's creator through
// Records.Snapshot, one REPEATABLE READ READ ONLY transaction, so the result
// is one consistent snapshot. Rows go into CSV pages of up to PageRows rows
// named query-page-<n>, written a chunk at a time in short separate
// transactions, each of which checks the job is still running and counts
// its rows. renew extends the lease after each chunk. A job aborted
// meanwhile stops at the next chunk and keeps the chunks already written. A
// job found InProgress (a reclaim) starts over from a new snapshot.
func (s *Service) ProcessQuery(ctx context.Context, j *Job, renew func() error) error {
	if renew == nil {
		renew = func() error { return nil }
	}
	run, e := s.startQuery(ctx, j)
	if e != nil || !run {
		return e
	}
	w := &pageWriter{s: s, ctx: ctx, j: j, renew: renew, limit: s.pageRows(), last: time.Now()}
	batch := w.limit
	if batch > maxQueryBatch {
		batch = maxQueryBatch
	}
	e = s.Records.Snapshot(ctx, creatorPrincipal(*j), func(ops RecordOps) error {
		return ops.QueryEach(ctx, j.Query, j.Operation == "queryAll", batch, w.add)
	})
	if e == nil {
		e = w.close()
	}
	var api *contract.APIError
	switch {
	case errors.Is(e, errStopped):
		return nil
	case errors.Is(e, ErrInactiveCreator):
		return s.finishJob(ctx, j, StateFailed, msgInactiveCreator)
	case errors.As(e, &api) && api.Status < 500:
		// The query no longer binds for the creator (a field or object
		// removed or hidden since the job was created).
		return s.finishJob(ctx, j, StateFailed, api.Message)
	case e != nil:
		return e
	}
	return s.finishJob(ctx, j, StateJobComplete, "")
}

// startQuery reloads the job and moves it to InProgress. A job already
// InProgress was reclaimed: its pages and count from the last attempt go.
func (s *Service) startQuery(ctx context.Context, j *Job) (bool, error) {
	run := false
	e := s.tenantTx(ctx, j.Tenant, func(tx pgx.Tx) error {
		cur, e := loadJob(ctx, tx, j.Tenant, j.ID, true)
		if e != nil {
			return e
		}
		if cur.Kind != KindQuery {
			return fmt.Errorf("bulk: job %s is not a query job", j.ID)
		}
		switch cur.State {
		case StateUploadComplete, StateInProgress:
			if e = s.Files.DeleteJob(ctx, tx, cur.Tenant, cur.ID); e != nil {
				return e
			}
			if _, e = tx.Exec(ctx, "UPDATE sc_bulk.jobs SET records_processed=0 WHERE tenant_id=$1 AND id=$2", cur.Tenant, cur.ID); e != nil {
				return e
			}
			cur.RecordsProcessed = 0
			if cur.State == StateUploadComplete {
				if e = transition(ctx, tx, &cur, StateInProgress, s.now()); e != nil {
					return e
				}
			}
			run = true
		}
		*j = cur
		return nil
	})
	return run, e
}

// pageWriter cuts the streamed rows into pages and stores each page in
// chunks of about bulkstore.ChunkBytes. A chunk always ends on a row, so the
// chunks written before an abort are a whole CSV file.
type pageWriter struct {
	s      *Service
	ctx    context.Context
	j      *Job
	renew  func() error
	limit  int
	header []string
	page   int // current page, 0 before the first
	inPage int // rows in the current page
	seq    int // next chunk of the current page
	buf    bytes.Buffer
	rows   int // rows in buf
	last   time.Time
}

func (w *pageWriter) add(header []string, rows [][]string) error {
	w.header = header
	cw := NewWriter(&w.buf, ',', "LF")
	for _, r := range rows {
		if w.page == 0 || w.inPage == w.limit {
			if e := w.startPage(cw); e != nil {
				return e
			}
		}
		if e := cw.WriteQuoted(r); e != nil {
			return e
		}
		w.inPage++
		w.rows++
		if w.inPage == w.limit || w.buf.Len() >= bulkstore.ChunkBytes {
			if e := w.flush(); e != nil {
				return e
			}
		}
	}
	return nil
}

// startPage ends the current page and begins the next with the header.
func (w *pageWriter) startPage(cw *Writer) error {
	if e := w.flush(); e != nil {
		return e
	}
	w.page, w.inPage, w.seq = w.page+1, 0, 0
	return cw.WriteQuoted(w.header)
}

// close writes what is left. An empty result is one page holding the header.
func (w *pageWriter) close() error {
	if w.page == 0 {
		if e := w.startPage(NewWriter(&w.buf, ',', "LF")); e != nil {
			return e
		}
	}
	return w.flush()
}

// flush stores the buffer as the current page's next chunk and counts its
// rows, in one short transaction that holds the job row: an abort waits for
// it, and a job no longer InProgress stops the run (errStopped).
func (w *pageWriter) flush() error {
	if w.buf.Len() == 0 {
		return nil
	}
	now := time.Now()
	ms := now.Sub(w.last).Milliseconds()
	j := w.j
	e := w.s.tenantTx(w.ctx, j.Tenant, func(tx pgx.Tx) error {
		var state string
		if e := tx.QueryRow(w.ctx, "SELECT state FROM sc_bulk.jobs WHERE tenant_id=$1 AND id=$2 FOR UPDATE", j.Tenant, j.ID).Scan(&state); e != nil {
			return e
		}
		if State(state) != StateInProgress {
			return errStopped
		}
		if e := w.s.Files.Put(w.ctx, tx, pageKey(j.Tenant, j.ID, w.page), w.seq, w.buf.Bytes()); e != nil {
			return e
		}
		_, e := tx.Exec(w.ctx, `UPDATE sc_bulk.jobs SET records_processed=records_processed+$3,total_processing_ms=total_processing_ms+$4
 WHERE tenant_id=$1 AND id=$2`, j.Tenant, j.ID, w.rows, ms)
		return e
	})
	if e != nil {
		return e
	}
	j.RecordsProcessed += w.rows
	w.seq, w.rows, w.last = w.seq+1, 0, now
	w.buf.Reset()
	return w.renew()
}

// QueryHeader names the export columns of a query: SELECT order,
// relationship columns as Rel.Field (D32-26).
func QueryHeader(cols []soql.BoundColumn) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = strings.Join(append(relNames(c), c.Key), ".")
	}
	return out
}

// QueryCells renders one REST-shaped engine row as export cells (D32-26). A
// relationship that is null gives empty cells.
func QueryCells(cols []soql.BoundColumn, rec map[string]any) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		cur := rec
		for _, rel := range relNames(c) {
			next, _ := cur[rel].(map[string]any)
			cur = next
		}
		switch v := cur[c.Key].(type) {
		case map[string]any: // a compound field (address, geolocation)
			b, _ := json.Marshal(v)
			out[i] = string(b)
		default:
			out[i] = ValueToCell(c.Field, v)
		}
	}
	return out
}

func relNames(c soql.BoundColumn) []string {
	out := make([]string, len(c.Path))
	for i, step := range c.Path {
		out[i] = "relationship"
		if step.Via.RelationshipName != nil {
			out[i] = *step.Via.RelationshipName
		}
	}
	return out
}
