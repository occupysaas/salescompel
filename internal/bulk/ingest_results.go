package bulk

import (
	"context"
	"errors"
	"io"
	"strconv"

	"github.com/jackc/pgx/v5"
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
// (D32-30). Nothing is held in memory beyond one row.
func (s *Service) IngestResults(ctx context.Context, p policy.Principal, id string, which ResultKind, w io.Writer) error {
	return s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		j, e := s.load(ctx, tx, p, KindIngest, id, false)
		if e != nil {
			return e
		}
		if j.State == StateOpen {
			return ErrNoResults
		}
		delim, e := Delimiter(j.ColumnDelimiter)
		if e != nil {
			return e
		}
		if which == ResultUnprocessed {
			return s.writeUnprocessed(ctx, tx, j, delim, w)
		}
		return s.writeOutcomes(ctx, tx, j, delim, which == ResultSuccessful, w)
	})
}

// writeOutcomes writes the successful or failed file: the sf__ header and
// the uploaded names, then each committed row. An empty upload, or one whose
// header line could not be read (wrong line ending), gives an empty file
// (D32-17, D32-19).
func (s *Service) writeOutcomes(ctx context.Context, tx pgx.Tx, j Job, delim rune, success bool, w io.Writer) error {
	header, e := NewReader(s.Files.Open(ctx, tx, uploadKey(j.Tenant, j.ID)), delim, j.LineEnding).Header()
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
	rows, e := tx.Query(ctx, `SELECT coalesce(record_id,''),created,coalesce(error,''),line FROM sc_bulk.ingest_rows
 WHERE tenant_id=$1 AND job_id=$2 AND outcome=$3 ORDER BY row_no`, j.Tenant, j.ID, outcome)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var id, msg string
		var created bool
		var line []byte
		if e = rows.Scan(&id, &created, &msg, &line); e != nil {
			return e
		}
		cells := []string{id, strconv.FormatBool(created)}
		if !success {
			cells = []string{"", msg}
		}
		if e = cw.WriteRaw(cells, line); e != nil {
			return e
		}
	}
	return rows.Err()
}

// writeUnprocessed writes the rows never attempted. Rows are attempted in
// order and committed a chunk at a time, so they are exactly the rows after
// the highest committed row number. With none attempted it is the upload as
// stored (a job that failed before processing, D32-14 to D32-18), and an
// empty upload gives one line ending (D32-19).
func (s *Service) writeUnprocessed(ctx context.Context, tx pgx.Tx, j Job, delim rune, w io.Writer) error {
	var last int
	if e := tx.QueryRow(ctx, "SELECT coalesce(max(row_no),0) FROM sc_bulk.ingest_rows WHERE tenant_id=$1 AND job_id=$2", j.Tenant, j.ID).Scan(&last); e != nil {
		return e
	}
	le := "\n"
	if j.LineEnding == "CRLF" {
		le = "\r\n"
	}
	src := s.Files.Open(ctx, tx, uploadKey(j.Tenant, j.ID))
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
