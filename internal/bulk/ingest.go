package bulk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/contract"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// DefaultChunk is the number of rows applied in one transaction.
const DefaultChunk = 200

// maxLockRetries is how often a chunk that hit a lock conflict is retried
// before its conflicting rows fail with UNABLE_TO_LOCK_ROW.
const maxLockRetries = 10

var (
	errStopped      = errors.New("bulk: job is no longer in progress")
	errLockConflict = errors.New("bulk: lock conflict")
)

// ingestRow is one data row of the upload, numbered from 1 in upload order
// with blank lines skipped, so a resumed run numbers it the same.
type ingestRow struct {
	no    int
	cells []string
	fault *RowError // width mismatch
}

// outcome is one row's committed result. line is what the result file
// writes after the sf__ cells.
type outcome struct {
	no      int
	ok      bool
	id      string
	created bool
	err     string
	line    []byte
}

type ingestEnd int

const (
	endComplete ingestEnd = iota
	endFailed
	endStopped
)

// ProcessIngest applies one claimed ingest job's upload. It moves an
// UploadComplete job to InProgress, applies the rows in chunks, each chunk
// with its outcomes and counters in one transaction acting as the creator,
// and resumes after the last committed row when the job was started before.
// renew extends the lease after each chunk. A job that is no longer running
// (aborted) stops between chunks and keeps the rows already committed.
func (s *Service) ProcessIngest(ctx context.Context, j *Job, renew func() error) error {
	if renew == nil {
		renew = func() error { return nil }
	}
	run, e := s.startIngest(ctx, j)
	if e != nil || !run {
		return e
	}
	end, msg, e := s.ingestUpload(ctx, j, renew)
	switch {
	case e != nil:
		return e
	case end == endFailed:
		return s.finishJob(ctx, j, StateFailed, msg)
	case end == endComplete:
		return s.finishJob(ctx, j, StateJobComplete, "")
	}
	return nil
}

// startIngest reloads the job and moves it to InProgress. It reports whether
// there is work to do.
func (s *Service) startIngest(ctx context.Context, j *Job) (bool, error) {
	run := false
	e := s.tenantTx(ctx, j.Tenant, func(tx pgx.Tx) error {
		cur, e := loadJob(ctx, tx, j.Tenant, j.ID, true)
		if e != nil {
			return e
		}
		if cur.Kind != KindIngest {
			return fmt.Errorf("bulk: job %s is not an ingest job", j.ID)
		}
		if cur.ClaimedBy != j.ClaimedBy {
			return errLeaseLost
		}
		switch cur.State {
		case StateUploadComplete:
			if e = transition(ctx, tx, &cur, StateInProgress, s.now()); e != nil {
				return e
			}
			run = true
		case StateInProgress:
			run = true
		}
		*j = cur
		return nil
	})
	return run, e
}

// finishJob ends a running job of either kind. A job aborted meanwhile
// stays Aborted.
func (s *Service) finishJob(ctx context.Context, j *Job, to State, msg string) error {
	return s.tenantTx(ctx, j.Tenant, func(tx pgx.Tx) error {
		cur, e := loadJob(ctx, tx, j.Tenant, j.ID, true)
		if e != nil {
			return e
		}
		if cur.ClaimedBy != j.ClaimedBy {
			return errLeaseLost
		}
		if cur.State == StateInProgress {
			if msg != "" {
				if _, e = tx.Exec(ctx, "UPDATE sc_bulk.jobs SET error_message=$3 WHERE tenant_id=$1 AND id=$2", j.Tenant, j.ID, msg); e != nil {
					return e
				}
				cur.ErrorMessage = msg
			}
			if e = transition(ctx, tx, &cur, to, s.now()); e != nil {
				return e
			}
		}
		*j = cur
		return nil
	})
}

// ingestUpload reads the upload twice, one short transaction per stored
// chunk (the upload no longer changes): a first pass finds file faults
// (D32-16, D32-17) and repeated upsert keys (D32-24) before any row runs,
// and the second applies the rows. The first holds one row and the key set,
// the second a chunk of rows and the repeated keys.
func (s *Service) ingestUpload(ctx context.Context, j *Job, renew func() error) (ingestEnd, string, error) {
	var resume int
	if e := s.tenantTx(ctx, j.Tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT coalesce(max(row_no),0) FROM sc_bulk.ingest_rows WHERE tenant_id=$1 AND job_id=$2", j.Tenant, j.ID).Scan(&resume)
	}); e != nil {
		return 0, "", e
	}
	delim, e := Delimiter(j.ColumnDelimiter)
	if e != nil {
		return 0, "", e
	}
	k := uploadKey(j.Tenant, j.ID)
	dups, e := scanUpload(s.readFile(ctx, k), delim, j.LineEnding, j.ExternalIDField)
	var fe *FileError
	if errors.As(e, &fe) {
		return endFailed, fe.Message, nil
	} else if e != nil {
		return 0, "", e
	}
	rd := NewUploadReader(s.readFile(ctx, k), delim, j.LineEnding)
	header, e := rd.Header()
	if e == io.EOF {
		return endComplete, "", nil // an empty upload completes with nothing processed (D32-19)
	} else if e != nil {
		return 0, "", e
	}
	p := creatorPrincipal(*j)
	pl, fault, e := s.planHeader(ctx, j, p, header)
	if e != nil || fault != "" {
		return endFailed, fault, e
	}
	pl.dups = dups
	size := s.ChunkSize
	if size <= 0 {
		size = DefaultChunk
	}
	batch := make([]ingestRow, 0, size)
	flush := func() (ingestEnd, string, bool, error) {
		stopped, e := s.runChunk(ctx, j, p, pl, len(header), delim, batch)
		batch = batch[:0]
		switch {
		case errors.Is(e, ErrInactiveCreator):
			return endFailed, msgInactiveCreator, true, nil
		case e != nil:
			return 0, "", true, e
		case stopped:
			return endStopped, "", true, nil
		}
		return 0, "", false, renew()
	}
	for no := 1; ; no++ {
		cells, _, e := rd.Next()
		if e == io.EOF {
			break
		}
		var rowErr *RowError
		if e != nil && !errors.As(e, &rowErr) {
			return 0, "", e
		}
		if no <= resume {
			continue
		}
		if batch = append(batch, ingestRow{no: no, cells: cells, fault: rowErr}); len(batch) == size {
			if end, msg, done, e := flush(); done || e != nil {
				return end, msg, e
			}
		}
	}
	if len(batch) > 0 {
		if end, msg, done, e := flush(); done || e != nil {
			return end, msg, e
		}
	}
	return endComplete, "", nil
}

// scanUpload is the first pass: Validate's checks, the size limits of a row,
// and the upsert keys that appear more than once.
func scanUpload(r io.Reader, delim rune, lineEnding, keyField string) (*keySet, error) {
	rd := NewUploadReader(r, delim, lineEnding)
	header, e := rd.Header()
	if e == io.EOF {
		return nil, nil
	} else if e != nil {
		return nil, e
	}
	key := -1
	for i, h := range header {
		if keyField != "" && strings.EqualFold(h, keyField) {
			key = i
			break
		}
	}
	keys := newKeySet()
	for {
		cells, _, e := rd.Next()
		if e == io.EOF {
			break
		}
		if _, ok := e.(*RowError); ok {
			continue
		} else if e != nil {
			return nil, e
		}
		if key >= 0 {
			if k := dupKey(cells[key], keyField); k != "" {
				keys.add(k)
			}
		}
	}
	keys.finish()
	return keys, nil
}

// runChunk applies rows in one transaction acting as p and commits their
// outcomes and the job's counters with them. A lock conflict rolls the chunk
// back and retries it; after maxLockRetries the conflicting rows fail with
// UNABLE_TO_LOCK_ROW. stopped reports a job that is no longer InProgress.
func (s *Service) runChunk(ctx context.Context, j *Job, p policy.Principal, pl *plan, width int, delim rune, rows []ingestRow) (bool, error) {
	ctx = assignmentContext(ctx, j)
	retries := 0
	for attempt := 0; ; attempt++ {
		ctx := records.BeginBulkUnit(ctx)
		lenient := attempt == maxLockRetries
		start := s.now()
		var outs []outcome
		e := s.Records.Within(ctx, p, func(tx pgx.Tx, bind func(pgx.Tx) RecordOps) error {
			// The job row lock makes an abort wait for this chunk, then win,
			// and fences a worker whose lease passed to another.
			if e := lockRunning(ctx, tx, j); e != nil {
				return e
			}
			outs = make([]outcome, len(rows))
			failed, err := records.RetryChunk(ctx, tx, len(rows), func(ctx context.Context, sp pgx.Tx, skip map[int]error) error {
				for i, r := range rows {
					if skip[i] != nil {
						continue
					}
					records.MarkRow(ctx, i)
					o, err := runRow(ctx, sp, bind, pl, r, width, delim, lenient)
					if err != nil {
						return err
					}
					outs[i] = o
				}
				return bind(sp).EndChunk(ctx)
			})
			if err != nil {
				return err
			}
			for i, err := range failed {
				var limit *records.LimitError
				if errors.As(err, &limit) {
					err = limit.APIError()
				}
				fault := rowFault(err, pl.keyField)
				if fault == nil {
					return err
				}
				r := rows[i]
				cells := r.cells
				if r.fault != nil {
					cells = make([]string, width)
				}
				outs[i] = failedOutcome(r.no, fault, quotedLine(cells, delim))
			}
			return commitOutcomes(ctx, tx, j, outs, retries, s.now().Sub(start).Milliseconds())
		})
		switch {
		case e == nil:
			for _, o := range outs {
				j.RecordsProcessed++
				if !o.ok {
					j.RecordsFailed++
				}
			}
			j.Retries += retries
			return false, nil
		case errors.Is(e, errStopped):
			return true, nil
		case !lenient && lockConflict(e):
			retries++
			continue
		}
		return false, e
	}
}

// runRow applies one row under a savepoint, so a failed row rolls back alone.
func runRow(ctx context.Context, tx pgx.Tx, bind func(pgx.Tx) RecordOps, pl *plan, r ingestRow, width int, delim rune, lenient bool) (outcome, error) {
	if r.fault != nil {
		return failedOutcome(r.no, r.fault, quotedLine(make([]string, width), delim)), nil
	}
	w, fault := pl.build(r.cells)
	if fault != nil {
		return failedOutcome(r.no, fault, quotedLine(r.cells, delim)), nil
	}
	sp, e := tx.Begin(ctx)
	if e != nil {
		return outcome{}, e
	}
	id, created, e := pl.apply(ctx, bind(sp), w)
	if e == nil {
		if e = sp.Commit(ctx); e != nil {
			return outcome{}, e
		}
		return outcome{no: r.no, ok: true, id: id, created: created, line: quotedLine(w.echo, delim)}, nil
	}
	if re := sp.Rollback(ctx); re != nil {
		return outcome{}, errors.Join(e, re)
	}
	if fault = rowFault(e, pl.keyField); fault != nil {
		return failedOutcome(r.no, fault, quotedLine(r.cells, delim)), nil
	}
	if lockConflict(e) {
		if !lenient {
			return outcome{}, fmt.Errorf("%w: %w", errLockConflict, e)
		}
		return failedOutcome(r.no, &RowError{Code: "UNABLE_TO_LOCK_ROW", Message: "unable to obtain exclusive access to this record or 1 records"}, quotedLine(r.cells, delim)), nil
	}
	return outcome{}, e
}

// rowFault maps a record service refusal to the row's sf__Error, or nil for
// a failure that is not the row's (storage, cancellation, lock conflicts).
func rowFault(e error, keyField string) *RowError {
	var multi *records.MultipleMatchError
	if errors.As(e, &multi) {
		return &RowError{Code: "DUPLICATE_EXTERNAL_ID", Message: keyField + ": more than one record found for external id field: [" + strings.Join(multi.IDs, ", ") + "]", Fields: []string{keyField}}
	}
	var api *contract.APIError
	if errors.As(e, &api) && api.Status < 500 {
		fault := &RowError{Code: api.Code, Message: api.WireMessage(), Fields: api.Fields}
		if api.Code == contract.ValidationException {
			var more strings.Builder
			for _, e := range api.Additional {
				part := RowError{Code: e.Code, Message: e.WireMessage(), Fields: e.Fields}
				more.WriteString(part.Text())
			}
			fault.additional = more.String()
		}
		return fault
	}
	return nil
}

func failedOutcome(no int, f *RowError, line []byte) outcome {
	return outcome{no: no, err: f.Text(), line: line}
}

// lockConflict reports a deadlock, serialization failure or lock timeout.
func lockConflict(e error) bool {
	if errors.Is(e, errLockConflict) {
		return true
	}
	var pg *pgconn.PgError
	return errors.As(e, &pg) && (pg.Code == "40P01" || pg.Code == "40001" || pg.Code == "55P03")
}

// quotedLine renders cells as result-file data cells: every cell quoted, in
// the job's delimiter (D32-11).
func quotedLine(cells []string, delim rune) []byte {
	var b strings.Builder
	for i, c := range cells {
		if i > 0 {
			b.WriteRune(delim)
		}
		b.WriteString(`"` + strings.ReplaceAll(c, `"`, `""`) + `"`)
	}
	return []byte(b.String())
}

// commitOutcomes writes a chunk's ingest_rows entries and adds them to the
// job's counters, in the chunk's transaction.
func commitOutcomes(ctx context.Context, tx pgx.Tx, j *Job, outs []outcome, retries int, ms int64) error {
	n := len(outs)
	nos, kinds, ids, errs := make([]int32, n), make([]string, n), make([]string, n), make([]string, n)
	created, lines := make([]bool, n), make([][]byte, n)
	failed := 0
	for i, o := range outs {
		nos[i], ids[i], errs[i], created[i], lines[i] = int32(o.no), o.id, o.err, o.created, o.line
		kinds[i] = "success"
		if !o.ok {
			kinds[i], ids[i], created[i] = "failed", "", false
			failed++
		}
		if lines[i] == nil {
			lines[i] = []byte{}
		}
	}
	if _, e := tx.Exec(ctx, `INSERT INTO sc_bulk.ingest_rows(tenant_id,job_id,row_no,outcome,record_id,created,error,line)
 SELECT $1,$2,u.no,u.outcome,nullif(u.rid,''),u.created,nullif(u.err,''),u.line
 FROM unnest($3::int[],$4::text[],$5::text[],$6::bool[],$7::text[],$8::bytea[]) AS u(no,outcome,rid,created,err,line)`,
		j.Tenant, j.ID, nos, kinds, ids, created, errs, lines); e != nil {
		return e
	}
	_, e := tx.Exec(ctx, `UPDATE sc_bulk.jobs SET records_processed=records_processed+$3,records_failed=records_failed+$4,retries=retries+$5,
 total_processing_ms=total_processing_ms+$6,api_active_processing_ms=api_active_processing_ms+$6 WHERE tenant_id=$1 AND id=$2`,
		j.Tenant, j.ID, n, failed, retries, ms)
	return e
}
