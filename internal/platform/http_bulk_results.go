package platform

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"salescompel/internal/bulk"
)

// ingestResultFiles maps the result routes to the file each serves.
var ingestResultFiles = map[string]bulk.ResultKind{
	"successfulResults":  bulk.ResultSuccessful,
	"failedResults":      bulk.ResultFailed,
	"unprocessedrecords": bulk.ResultUnprocessed,
}

// ingestResultRoute reports whether parts name an ingest result file, with
// or without a trailing slash.
func ingestResultRoute(kind bulk.Kind, parts []string) (bulk.ResultKind, bool) {
	if kind != bulk.KindIngest || len(parts) != 4 && (len(parts) != 5 || parts[4] != "") {
		return 0, false
	}
	which, ok := ingestResultFiles[parts[3]]
	return which, ok
}

// serveIngestResults streams one result file: 200 text/csv (gzip when
// asked), 204 for an Open job (D32-10), or the job error.
func serveIngestResults(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, id string, which bulk.ResultKind, fail func(error)) {
	ctx, cancel := downloadContext(ctx)
	defer cancel()
	out := newCSVBody(w, r)
	e := svc.IngestResults(ctx, p, id, which, out)
	switch {
	case errors.Is(e, bulk.ErrNoResults) && !out.started:
		w.WriteHeader(http.StatusNoContent)
	case e != nil && !out.started:
		fail(e)
	case e != nil:
		panic(http.ErrAbortHandler) // headers are out: cut the response short
	default:
		out.finish()
	}
}

// queryResultsRoute reports whether parts name a query job's results, with
// or without a trailing slash. resultPages is not served (D32-03).
func queryResultsRoute(kind bulk.Kind, parts []string) bool {
	return kind == bulk.KindQuery && (len(parts) == 4 || len(parts) == 5 && parts[4] == "") && parts[3] == "results"
}

// serveQueryResults streams one stretch of a query job's results (D32-26,
// D32-28) with Sforce-Locator ("null" on the last) and
// Sforce-NumberOfRecords.
func serveQueryResults(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, id string, fail func(error)) {
	q := r.URL.Query()
	max, e := bulk.ParseMaxRecords(q.Get("maxRecords"))
	if e != nil {
		fail(e)
		return
	}
	ctx, cancel := downloadContext(ctx)
	defer cancel()
	out := newCSVBody(w, r)
	_, _, e = svc.QueryResults(ctx, p, id, q.Get("locator"), max, out)
	switch {
	case e != nil && !out.started:
		fail(e)
	case e != nil:
		panic(http.ErrAbortHandler) // headers are out: cut the response short
	default:
		if !out.paged {
			out.ResultPage("", 0) // nothing stored (aborted before any row)
		}
		out.finish()
	}
}

// csvBody writes a CSV download. Headers go out with the first byte, so a
// fault before any byte can still answer with an error.
type csvBody struct {
	w       http.ResponseWriter
	r       *http.Request
	out     io.Writer
	gz      *gzip.Writer
	started bool
	paged   bool
}

// ResultPage sets the query results headers; it comes before the first byte.
func (c *csvBody) ResultPage(next string, n int) {
	c.paged = true
	if next == "" {
		next = "null"
	}
	c.w.Header().Set("Sforce-Locator", next)
	c.w.Header().Set("Sforce-NumberOfRecords", strconv.Itoa(n))
}

// testHookDownload, when set, runs as a result download starts (tests end
// the request's 15 s bound there).
var testHookDownload func()

// downloadContext lets a result download run past the request's 15 s bound,
// up to streamLimit, as uploadContext does; it ends when the client goes
// away.
func downloadContext(ctx context.Context) (context.Context, context.CancelFunc) {
	out, cancel := longContext(ctx, streamLimit)
	if testHookDownload != nil {
		testHookDownload()
	}
	return out, cancel
}

func newCSVBody(w http.ResponseWriter, r *http.Request) *csvBody {
	// Downloads may outlast the server-wide write timeout.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(streamLimit))
	return &csvBody{w: w, r: r}
}

func (c *csvBody) start() {
	if c.started {
		return
	}
	c.started = true
	h := c.w.Header()
	h.Set("Content-Type", "text/csv; charset=UTF-8")
	h.Add("Vary", "Accept-Encoding")
	c.out = c.w
	if acceptsGzip(c.r) {
		h.Set("Content-Encoding", "gzip")
		c.gz = gzip.NewWriter(c.w)
		c.out = c.gz
	}
	c.w.WriteHeader(http.StatusOK)
}

func (c *csvBody) Write(b []byte) (int, error) {
	c.start()
	return c.out.Write(b)
}

func (c *csvBody) finish() {
	c.start()
	if c.gz != nil {
		_ = c.gz.Close()
	}
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		name, q, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(name), "gzip") && strings.ReplaceAll(strings.TrimSpace(q), " ", "") != "q=0" {
			return true
		}
	}
	return false
}
