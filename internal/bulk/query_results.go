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
// with none gives an empty body.
func (s *Service) QueryResults(ctx context.Context, p policy.Principal, id, locator string, maxRecords int, w io.Writer) (next string, n int, err error) {
	err = s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		j, e := s.load(ctx, tx, p, KindQuery, id, false)
		if e != nil {
			return e
		}
		page, row := 1, 0
		if locator != "" {
			var ok bool
			if page, row, ok = decodeLocator(locator); !ok {
				return errBadResultLocator(locator)
			}
		}
		if !terminal(j.State) {
			return errResultsNotReady()
		}
		key := pageKey(j.Tenant, j.ID, page)
		chunks, e := s.Files.NextSeq(ctx, tx, key)
		if e != nil {
			return e
		}
		if chunks == 0 && locator != "" {
			return errBadResultLocator(locator)
		}
		// First pass: count the rows to serve and find the next locator, so
		// both are known before the first byte.
		rd, header, e := s.openPage(ctx, tx, key, row)
		if e == io.EOF {
			return nil // no page stored: aborted before the first chunk
		} else if e == errSkippedPast {
			return errBadResultLocator(locator)
		} else if e != nil {
			return e
		}
		more := false
		for {
			if _, _, e = rd.Next(); e == io.EOF {
				break
			} else if e != nil {
				return e
			}
			if maxRecords > 0 && n == maxRecords {
				more = true
				break
			}
			n++
		}
		if more {
			next = encodeLocator(page, row+n)
		} else if after, e := s.Files.NextSeq(ctx, tx, pageKey(j.Tenant, j.ID, page+1)); e != nil {
			return e
		} else if after > 0 {
			next = encodeLocator(page+1, 0)
		}
		if ph, ok := w.(PageHeader); ok {
			ph.ResultPage(next, n)
		}
		// Second pass: write them.
		if rd, _, e = s.openPage(ctx, tx, key, row); e != nil {
			return e
		}
		cw := NewWriter(w, ',', "LF")
		if e = cw.WriteQuoted(header); e != nil {
			return e
		}
		for i := 0; i < n; i++ {
			cells, _, e := rd.Next()
			if e != nil {
				return e
			}
			if e = cw.WriteQuoted(cells); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	return next, n, nil
}

var errSkippedPast = &Error{Status: http.StatusBadRequest, Code: "INVALID_QUERY_VALUE", Message: "locator past the end of its page"}

// openPage reads a page's header and skips its first skip rows. io.EOF means
// the page is empty (not stored).
func (s *Service) openPage(ctx context.Context, tx pgx.Tx, key bulkstore.Key, skip int) (*Reader, []string, error) {
	rd := NewReader(s.Files.Open(ctx, tx, key), ',', "LF")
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
