package bulk

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bulk/bulkstore"
	"salescompel/internal/policy"
)

// PageHeader is told a results response's next locator and row count before
// the first byte is written to it, so an HTTP writer can send them as the
// Sforce-Locator and Sforce-NumberOfRecords headers.
type PageHeader interface {
	ResultPage(next string, n int)
}

// ParseMaxRecords reads the maxRecords parameter: 0 when absent, else a
// number above 0 (D32-28).
func ParseMaxRecords(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	n, e := strconv.Atoi(raw)
	if e != nil {
		return 0, fault(http.StatusBadRequest, "INVALID_QUERY_VALUE", "Query parameter 'maxRecords' has invalid value: "+raw)
	}
	if n < 1 {
		return 0, fault(http.StatusBadRequest, "INVALID_QUERY_VALUE", "'maxRecords' needs to be greater than 0 but was <"+strconv.Itoa(n)+">")
	}
	return n, nil
}

func errBadResultLocator(raw string) *Error {
	return fault(http.StatusBadRequest, "INVALID_QUERY_VALUE", "Query parameter 'locator' has invalid value: "+raw)
}

// errResultsNotReady answers the results of a query job that has not
// finished. Salesforce's answer was not observed (assumed).
func errResultsNotReady() *Error {
	return fault(http.StatusBadRequest, "INVALIDJOBSTATE", "Results are not available until the job is complete")
}

// encodeLocator is the opaque results locator: base64 of "page:row"
// (D32-28).
func encodeLocator(page, row int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(page) + ":" + strconv.Itoa(row)))
}

func decodeLocator(s string) (page, row int, ok bool) {
	raw, e := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
	if e != nil {
		if raw, e = base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "=")); e != nil {
			return 0, 0, false
		}
	}
	a, b, found := strings.Cut(string(raw), ":")
	page, e1 := strconv.Atoi(a)
	row, e2 := strconv.Atoi(b)
	if !found || e1 != nil || e2 != nil || page < 1 || row < 0 || strconv.Itoa(page) != a || strconv.Itoa(row) != b {
		return 0, 0, false
	}
	return page, row, true
}

// QueryResults writes one stretch of a query job's results to w: from the
// locator (the first page when empty) to the end of that page, or
// maxRecords rows when maxRecords is above 0. Every header name and cell is
// quoted (D32-26). next is the locator of the rest, "" when there is none.
// A finished, failed or aborted job serves the pages it has; an aborted job
// with none gives an empty body. Pages no longer change once the job has
// finished, so each read is its own short transaction and a slow client
// holds no pooled connection.
func (s *Service) QueryResults(ctx context.Context, p policy.Principal, id, locator string, maxRecords int, w io.Writer) (next string, n int, err error) {
	page, row := 1, 0
	var j Job
	var chunks, after int
	err = s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		var e error
		if j, e = s.load(ctx, tx, p, KindQuery, id, false); e != nil {
			return e
		}
		if locator != "" {
			var ok bool
			if page, row, ok = decodeLocator(locator); !ok {
				return errBadResultLocator(locator)
			}
		}
		if !terminal(j.State) {
			return errResultsNotReady()
		}
		if chunks, e = s.Files.NextSeq(ctx, tx, pageKey(j.Tenant, j.ID, page)); e != nil {
			return e
		}
		after, e = s.Files.NextSeq(ctx, tx, pageKey(j.Tenant, j.ID, page+1))
		return e
	})
	if err == nil {
		next, n, err = s.writePage(ctx, j, page, row, chunks, after > 0, locator, maxRecords, w)
	}
	if err != nil {
		return "", 0, err
	}
	return next, n, nil
}

// writePage serves rows of one stored page from row on: a first pass counts
// them and finds the next locator, so both are known before the first byte,
// and a second writes them.
func (s *Service) writePage(ctx context.Context, j Job, page, row, chunks int, hasNext bool, locator string, maxRecords int, w io.Writer) (next string, n int, err error) {
	if chunks == 0 && locator != "" {
		return "", 0, errBadResultLocator(locator)
	}
	key := pageKey(j.Tenant, j.ID, page)
	rd, header, e := s.openPage(ctx, key, row)
	if e == io.EOF {
		return "", 0, nil // no page stored: aborted before the first chunk
	} else if e == errSkippedPast {
		return "", 0, errBadResultLocator(locator)
	} else if e != nil {
		return "", 0, e
	}
	more := false
	for {
		if _, _, e = rd.Next(); e == io.EOF {
			break
		} else if e != nil {
			return "", 0, e
		}
		if maxRecords > 0 && n == maxRecords {
			more = true
			break
		}
		n++
	}
	if more {
		next = encodeLocator(page, row+n)
	} else if hasNext {
		next = encodeLocator(page+1, 0)
	}
	if ph, ok := w.(PageHeader); ok {
		ph.ResultPage(next, n)
	}
	if rd, _, e = s.openPage(ctx, key, row); e != nil {
		return "", 0, e
	}
	cw := NewWriter(w, ',', "LF")
	if e = cw.WriteQuoted(header); e != nil {
		return "", 0, e
	}
	for i := 0; i < n; i++ {
		cells, _, e := rd.Next()
		if e != nil {
			return "", 0, e
		}
		if e = cw.WriteQuoted(cells); e != nil {
			return "", 0, e
		}
	}
	return next, n, nil
}

var errSkippedPast = &Error{Status: http.StatusBadRequest, Code: "INVALID_QUERY_VALUE", Message: "locator past the end of its page"}

// openPage reads a page's header and skips its first skip rows. io.EOF means
// the page is empty (not stored).
func (s *Service) openPage(ctx context.Context, key bulkstore.Key, skip int) (*Reader, []string, error) {
	rd := NewReader(s.readFile(ctx, key), ',', "LF")
	header, e := rd.Header()
	if e != nil {
		return nil, nil, e
	}
	for i := 0; i < skip; i++ {
		if _, _, e = rd.Next(); e == io.EOF {
			return nil, nil, errSkippedPast
		} else if e != nil {
			return nil, nil, e
		}
	}
	return rd, header, nil
}
