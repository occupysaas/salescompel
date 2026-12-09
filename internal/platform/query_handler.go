package platform

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// restQuery runs SOQL text exactly as GET /query does and returns the REST
// body.
// options carries the request's query parameters (q is ignored here).
func (s *Store) restQuery(ctx context.Context, p Principal, qtext string, options url.Values, batch int) (map[string]any, error) {
	return s.restQueryAll(ctx, p, qtext, options, batch, false)
}

// restQueryAll is restQuery that also reads recycle-bin rows when all is set.
func (s *Store) restQueryAll(ctx context.Context, p Principal, qtext string, options url.Values, batch int, all bool) (map[string]any, error) {
	columns, e := queryColumnsRequested(options)
	if e != nil {
		return nil, e
	}
	if columns {
		res, md, e := s.queryColumnsOpt(ctx, p, qtext, batch, all)
		if e != nil {
			return nil, e
		}
		result := map[string]any{"totalSize": res.TotalSize, "done": res.Done, "records": res.Records, "columnMetadata": md}
		if res.NextLocator != "" {
			result["nextRecordsUrl"] = apiBase + "query/" + res.NextLocator
		}
		return result, nil
	}
	res, e := s.queryOpt(ctx, p, qtext, batch, all)
	if e != nil {
		return nil, e
	}
	result := map[string]any{"totalSize": res.TotalSize, "done": res.Done, "records": res.Records}
	if res.NextLocator != "" {
		result["nextRecordsUrl"] = apiBase + "query/" + res.NextLocator
	}
	return result, nil
}

// restQueryMore serves one locator page in the REST body shape.
func (s *Store) restQueryMore(ctx context.Context, p Principal, locator string, batch int) (map[string]any, error) {
	res, e := s.QueryMore(ctx, p, locator, batch)
	if e != nil {
		return nil, e
	}
	result := map[string]any{"totalSize": res.TotalSize, "done": res.Done, "records": res.Records}
	if res.NextLocator != "" {
		result["nextRecordsUrl"] = apiBase + "query/" + res.NextLocator
	}
	return result, nil
}

// serveQuery handles /query, /queryAll and their /{locator} continuations.
// parts[0] is "query" or "queryAll". A queryAll continues under /query/ as a
// plain query does; both URLs answer the same (D30-15).
func serveQuery(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 1 {
		if !method(w, r, "GET") {
			return
		}
		all := parts[0] == "queryAll"
		qtext := r.URL.Query().Get("q")
		if all && qtext == "" {
			writeError(w, invalid("MALFORMED_QUERY", "A query string has to be specified"))
			return
		}
		options, optionErr := url.ParseQuery(r.URL.RawQuery)
		if optionErr != nil {
			writeError(w, invalid("INVALID_QUERY_PARAMETER", "Invalid query parameter encoding"))
			return
		}
		result, e := s.restQueryAll(ctx, p, qtext, options, queryBatchSize(r), all)
		if e != nil {
			writeError(w, e)
			return
		}
		writeJSON(w, 200, result)
		return
	}
	if len(parts) != 2 {
		writeError(w, invalid("INVALID_QUERY_LOCATOR", "bad id "+strings.Join(parts[1:], "/")))
		return
	}
	if !method(w, r, "GET") {
		return
	}
	result, e := s.restQueryMore(ctx, p, parts[1], queryBatchSize(r))
	if e != nil {
		writeError(w, e)
		return
	}
	writeJSON(w, 200, result)
}
