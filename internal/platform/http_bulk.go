package platform

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"salescompel/internal/bulk"
)

// serveJobs handles /services/data/vNN.N/jobs/{ingest|query}[/{id}[/...]].
// The caller has already authenticated, counted the request and checked
// that the API is enabled.
func serveJobs(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	notFound := func() { writeError(w, problem(404, "NOT_FOUND", "The requested resource does not exist")) }
	if len(parts) < 2 || parts[1] != "ingest" && parts[1] != "query" {
		notFound()
		return
	}
	kind := bulk.Kind(parts[1])
	svc := s.Bulk()
	which, isResult := ingestResultRoute(kind, parts)
	fail := func(e error) {
		var be *bulk.Error
		if errors.As(e, &be) {
			writeError(w, &APIError{Status: be.Status, Code: be.Code, Message: be.Message})
			return
		}
		writeError(w, e)
	}
	switch {
	case len(parts) == 2:
		if !method(w, r, "GET", "POST") {
			return
		}
		if r.Method == "POST" {
			createJob(svc, ctx, p, w, r, kind, fail)
		} else {
			listJobs(svc, ctx, p, w, r, kind, fail)
		}
	case len(parts) == 3:
		if !method(w, r, "GET", "PATCH", "DELETE") {
			return
		}
		switch r.Method {
		case "GET":
			j, e := svc.Get(ctx, p, kind, parts[2])
			respondJob(w, 200, j, bulk.ViewGet, e, fail)
		case "PATCH":
			patchJob(svc, ctx, p, w, r, kind, parts[2], fail)
		default:
			if e := svc.Delete(ctx, p, kind, parts[2]); e != nil {
				fail(e)
				return
			}
			w.WriteHeader(204)
		}
	case isResult:
		if method(w, r, "GET") {
			serveIngestResults(svc, ctx, p, w, r, parts[2], which, fail)
		}
	case queryResultsRoute(kind, parts):
		if method(w, r, "GET") {
			serveQueryResults(svc, ctx, p, w, r, parts[2], fail)
		}
	case len(parts) == 4 && kind == bulk.KindIngest && parts[3] == "batches":
		if method(w, r, "PUT") {
			uploadBatch(svc, ctx, p, w, r, parts[2], fail)
		}
	default:
		notFound()
	}
}

func respondJob(w http.ResponseWriter, status int, j bulk.Job, v bulk.View, e error, fail func(error)) {
	if e != nil {
		fail(e)
		return
	}
	writeJSON(w, status, j.InfoView(v))
}

// readJobBody reads a small JSON request body.
func readJobBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	if ct := r.Header.Get("Content-Type"); ct != "" {
		if mt, _, e := mime.ParseMediaType(ct); e != nil || mt != "application/json" {
			return nil, mediaTypeError(strings.ToLower(strings.TrimSpace(strings.SplitN(ct, ";", 2)[0])))
		}
	}
	data, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if e != nil {
		return nil, invalid("JSON_PARSER_ERROR", "Request body too large")
	}
	return data, nil
}

func createJob(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, kind bulk.Kind, fail func(error)) {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt == "multipart/form-data" && kind == bulk.KindIngest {
		createWithUpload(svc, ctx, p, w, r, fail)
		return
	}
	data, e := readJobBody(w, r)
	if e != nil {
		fail(e)
		return
	}
	b, e := decodeJobBody(data, false)
	if e != nil {
		fail(e)
		return
	}
	b.spec.Kind = kind
	j, e := svc.Create(ctx, p, b.spec)
	respondJob(w, 200, j, bulk.ViewCreate, e, fail)
}

func patchJob(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, kind bulk.Kind, id string, fail func(error)) {
	data, e := readJobBody(w, r)
	if e != nil {
		fail(e)
		return
	}
	b, e := decodeJobBody(data, true)
	if e != nil {
		fail(e)
		return
	}
	if b.state == "" {
		fail(bulkErr(400, "INVALIDJOB", "Job state not specified"))
		return
	}
	j, e := svc.SetState(ctx, p, kind, id, bulk.State(b.state))
	respondJob(w, 200, j, bulk.ViewState, e, fail)
}

func listJobs(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, kind bulk.Kind, fail func(error)) {
	q := r.URL.Query()
	f := bulk.ListFilter{ConcurrencyMode: q.Get("concurrencyMode"), JobType: q.Get("jobType"), Locator: q.Get("queryLocator")}
	if v := q.Get("isPkChunkingEnabled"); v == "true" || v == "false" {
		b := v == "true"
		f.IsPkChunkingEnabled = &b
	}
	page, e := svc.List(ctx, p, kind, f)
	if e != nil {
		fail(e)
		return
	}
	records := make([]bulk.Info, len(page.Records))
	for i, j := range page.Records {
		records[i] = j.InfoView(bulk.ViewList)
	}
	out := bulk.Info{{Key: "done", Value: page.Done}}
	filtered := q.Has("concurrencyMode") || q.Has("jobType") || q.Has("isPkChunkingEnabled")
	if page.NextLocator != "" {
		next := url.Values{}
		for _, k := range []string{"concurrencyMode", "jobType", "isPkChunkingEnabled"} {
			if q.Has(k) {
				next.Set(k, q.Get(k))
			}
		}
		next.Set("queryLocator", page.NextLocator)
		out = append(out, bulk.Field{Key: "nextRecordsUrl", Value: apiBase + "jobs/" + string(kind) + "?" + next.Encode()})
	} else if filtered || kind == bulk.KindQuery {
		out = append(out, bulk.Field{Key: "nextRecordsUrl", Value: nil}) // D32-08
	}
	writeJSON(w, 200, append(out, bulk.Field{Key: "records", Value: records}))
}
