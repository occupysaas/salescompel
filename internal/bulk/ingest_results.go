package bulk

import (
	"context"
	"errors"
	"io"
	"strconv"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bulk/bulkstore"
	"salescompel/internal/policy"
)

// ResultKind names one of an ingest job's three result files.
type ResultKind int

const (
	ResultSuccessful ResultKind = iota
	ResultFailed
	ResultUnprocessed
)

// ErrNoResults answers the results of a job that is still Open: 204 with no
// body (D32-10).
var ErrNoResults = errors.New("bulk: the job has no results yet")

// IngestResults streams one result file of an ingest job p may see to w, in
// the job's delimiter and line ending (D32-11). Rows come in upload order
// (D32-30). Nothing is held in memory beyond about one chunk of rows, and
// every read is its own short transaction, so a slow client holds no pooled
// connection.
func (s *Service) IngestResults(ctx context.Context, p policy.Principal, id string, which ResultKind, w io.Writer) error {
	var j Job
	e := s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) (e error) {
		if j, e = s.load(ctx, tx, p, KindIngest, id, false); e == nil && j.State == StateOpen {
			e = ErrNoResults
		}
		return e
	})
	if e != nil {
		return e
	}
	delim, e := Delimiter(j.ColumnDelimiter)
	if e != nil {
		return e
	}
	if which == ResultUnprocessed {
		return s.writeUnprocessed(ctx, j, delim, w)
	}
	return s.writeOutcomes(ctx, j, delim, which == ResultSuccessful, w)
}

// outcomeRow is one committed row as a result file writes it.
type outcomeRow struct {
	no      int
	id, msg string
	created bool
	line    []byte
}

// outcomesAfter reads the committed rows of one outcome after row number
// after, in row order, up to about bulkstore.ChunkBytes of lines, in one
// short transaction. Committed rows never change, so paging by row number
// gives every row once.
func (s *Service) outcomesAfter(ctx context.Context, j Job, outcome string, after int) ([]outcomeRow, error) {
	var out []outcomeRow
	e := s.tenantTx(ctx, j.Tenant, func(tx pgx.Tx) error {
		out = out[:0]
		rows, e := tx.Query(ctx, `SELECT row_no,coalesce(record_id,''),created,coalesce(error,''),line FROM sc_bulk.ingest_rows
 WHERE tenant_id=$1 AND job_id=$2 AND outcome=$3 AND row_no>$4 ORDER BY row_no LIMIT 1000`, j.Tenant, j.ID, outcome, after)
		if e != nil {
			return e
		}
		defer rows.Close()
		size := 0
		for rows.Next() && size < bulkstore.ChunkBytes {
			var r outcomeRow
			if e = rows.Scan(&r.no, &r.id, &r.created, &r.msg, &r.line); e != nil {
				return e
			}
			size += len(r.line) + len(r.msg)
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, e
}

// writeOutcomes writes the successful or failed file: the sf__ header and
// the uploaded names, then each committed row. An empty upload, or one whose
// header line could not be read (wrong line ending, too long), gives an empty file
// (D32-17, D32-19).
func (s *Service) writeOutcomes(ctx context.Context, j Job, delim rune, success bool, w io.Writer) error {
	header, e := NewUploadReader(s.readFile(ctx, uploadKey(j.Tenant, j.ID)), delim, j.LineEnding).Header()
	var fe *FileError
	if e == io.EOF || errors.As(e, &fe) {
		return nil
	} else if e != nil {
		return e
	}
	cw := NewWriter(w, delim, j.LineEnding)
	prefix, outcome := []string{"sf__Id", "sf__Created"}, "success"
	if !success {
		prefix, outcome = []string{"sf__Id", "sf__Error"}, "failed"
	}
	if e = cw.WriteResultHeader(prefix, header); e != nil {
		return e
	}
	for after := 0; ; {
		rows, e := s.outcomesAfter(ctx, j, outcome, after)
		if e != nil || len(rows) == 0 {
			return e
		}
		for _, r := range rows {
			cells := []string{r.id, strconv.FormatBool(r.created)}
			if !success {
				cells = []string{"", r.msg}
			}
			if e = cw.WriteRaw(cells, r.line); e != nil {
				return e
			}
			after = r.no
		}
	}
}

// writeUnprocessed writes the rows never attempted. Rows are attempted in
// order and committed a chunk at a time, so they are exactly the rows after
// the highest committed row number. With none attempted it is the upload as
// stored (a job that failed before processing, D32-14 to D32-18), and an
// empty upload gives one line ending (D32-19).
func (s *Service) writeUnprocessed(ctx context.Context, j Job, delim rune, w io.Writer) error {
	var last int
	if e := s.tenantTx(ctx, j.Tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT coalesce(max(row_no),0) FROM sc_bulk.ingest_rows WHERE tenant_id=$1 AND job_id=$2", j.Tenant, j.ID).Scan(&last)
	}); e != nil {
		return e
	}
	le := "\n"
	if j.LineEnding == "CRLF" {
		le = "\r\n"
	}
	src := s.readFile(ctx, uploadKey(j.Tenant, j.ID))
	if last == 0 {
		n, e := io.Copy(w, src)
		if e == nil && n == 0 {
			_, e = io.WriteString(w, le)
		}
		return e
	}
	rd := NewReader(src, delim, j.LineEnding)
	header, e := rd.Header()
	if e != nil {
		return e
	}
	if e = NewWriter(w, delim, j.LineEnding).Write(header); e != nil {
		return e
	}
	for no := 1; ; no++ {
		_, raw, e := rd.Next()
		if e == io.EOF {
			return nil
		}
		if _, ok := e.(*RowError); !ok && e != nil {
			return e
		}
		if no > last {
			if _, e = io.WriteString(w, string(raw)+le); e != nil {
				return e
			}
		}
	}
}
