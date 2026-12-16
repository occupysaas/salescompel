package platform

import (
	"context"
	"io"
	"net/http"

	"salescompel/internal/jsonstrict"
	"salescompel/internal/records"
)

// The Recycle Bin page's endpoints (Plan 30). They are candidate-only: the
// compatible surface for the bin is SOAP undelete/emptyRecycleBin and the
// deleted-record queries; the web page uses these JSON forms of the same
// records calls, so access and per-id answers are the SOAP path's.

// recycleBinPage is the fixed page size of the list.
const recycleBinPage = 200

type recycleBinEntry struct {
	ID          string `json:"id"`
	Object      string `json:"object"`
	Name        string `json:"name"`
	DeletedDate string `json:"deletedDate"`
	DeletedByID string `json:"deletedById"`
}

type recycleBinList struct {
	Records []recycleBinEntry `json:"records"`
	Next    *string           `json:"next"`
}

type recycleBinIDs struct {
	IDs *[]string `json:"ids"`
}

type recycleBinError struct {
	StatusCode string `json:"statusCode"`
	Message    string `json:"message"`
}

type recycleBinResult struct {
	ID      string            `json:"id"`
	Success bool              `json:"success"`
	Errors  []recycleBinError `json:"errors"`
}

// serveRecycleBin answers /candidate/recyclebin[/undelete|/empty].
func serveRecycleBin(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	switch {
	case len(parts) == 2:
		if !method(w, r, "GET") {
			return
		}
		var list []records.BinRoot
		var next string
		err := s.changes(ctx, p, func(t *records.Tx) (e error) {
			list, next, e = t.BinRoots(ctx, recycleBinPage, r.URL.Query().Get("after"))
			return
		})
		if err != nil {
			writeError(w, err)
			return
		}
		out := recycleBinList{Records: make([]recycleBinEntry, 0, len(list))}
		for _, b := range list {
			out.Records = append(out.Records, recycleBinEntry{b.ID, b.Object, b.Name, b.DeletedDate.UTC().Format("2006-01-02T15:04:05.000Z"), b.DeletedByID})
		}
		if next != "" {
			out.Next = &next
		}
		writeJSON(w, 200, out)
	case len(parts) == 3 && (parts[2] == "undelete" || parts[2] == "empty"):
		if !method(w, r, "POST") {
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		var in recycleBinIDs
		if err != nil || jsonstrict.Decode(raw, &in) != nil || in.IDs == nil || len(*in.IDs) == 0 {
			writeError(w, invalid("JSON_PARSER_ERROR", `Expected {"ids":[...]} with at least one id`))
			return
		}
		if len(*in.IDs) > soapMaxIDs {
			writeError(w, invalid("LIMIT_EXCEEDED", "Too many ids: at most 200 are allowed per call"))
			return
		}
		var results []records.BinResult
		err = s.changes(ctx, p, func(t *records.Tx) (e error) {
			if parts[2] == "undelete" {
				results, e = t.UndeleteUnit(ctx, *in.IDs)
			} else {
				results, e = t.EmptyRecycleBin(ctx, *in.IDs)
			}
			return
		})
		if err != nil {
			writeError(w, err)
			return
		}
		out := make([]recycleBinResult, 0, len(results))
		for _, b := range results {
			res := recycleBinResult{ID: b.ID, Success: b.Success, Errors: []recycleBinError{}}
			if b.Err != nil {
				res.Errors = append(res.Errors, recycleBinError{b.Err.Code, b.Err.Message})
			}
			out = append(out, res)
		}
		writeJSON(w, 200, map[string]any{"results": out})
	default:
		writeError(w, problem(404, "NOT_FOUND", "The requested resource does not exist"))
	}
}
