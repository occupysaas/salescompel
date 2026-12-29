package platform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"salescompel/internal/uiapi"
)

// serveUIAPI routes the User Interface API (Plans 99, 100) under ui-api/. Every
// path it does not serve answers as REST answers a path it does not serve.
func serveUIAPI(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	switch {
	// Only POST is served on records itself; any other method keeps the
	// answer of an unserved path. Batch writes are not served (G99-04).
	case len(parts) == 2 && parts[1] == "records" && r.Method == "POST":
		serveUIRecordCreate(s, ctx, p, w, r)
	case len(parts) == 3 && parts[1] == "records" && parts[2] != "batch":
		if !method(w, r, "GET", "PATCH", "DELETE") {
			return
		}
		switch r.Method {
		case "GET":
			serveUIRecord(s, ctx, p, w, r, parts[2])
		case "PATCH":
			serveUIRecordUpdate(s, ctx, p, w, r, parts[2])
		default:
			serveUIRecordDelete(s, ctx, p, w, r, parts[2])
		}
	case len(parts) == 4 && parts[1] == "records" && parts[2] == "batch":
		if method(w, r, "GET") {
			serveUIRecordBatch(s, ctx, p, w, r, parts[3])
		}
	case len(parts) == 2 && parts[1] == "object-info":
		if method(w, r, "GET") {
			serveUIObjectDirectory(s, ctx, p, w, r)
		}
	case len(parts) == 3 && parts[1] == "object-info" && parts[2] != "batch":
		if method(w, r, "GET") {
			serveUIObjectInfo(s, ctx, p, w, r, parts[2])
		}
	case len(parts) == 4 && parts[1] == "object-info" && parts[2] == "batch":
		if method(w, r, "GET") {
			serveUIObjectInfoBatch(s, ctx, p, w, r, parts[3])
		}
	case len(parts) == 5 && parts[1] == "object-info" && parts[3] == "picklist-values":
		if method(w, r, "GET") {
			serveUIPicklistValues(s, ctx, p, w, r, parts[2], parts[4], "")
		}
	case len(parts) == 6 && parts[1] == "object-info" && parts[3] == "picklist-values" && parts[5] != "":
		if method(w, r, "GET") {
			serveUIPicklistValues(s, ctx, p, w, r, parts[2], parts[4], parts[5])
		}
	case len(parts) == 3 && parts[1] == "record-ui":
		if method(w, r, "GET") {
			serveUIRecordUI(s, ctx, p, w, r, parts[2])
		}
	case len(parts) == 3 && parts[1] == "layout" && parts[2] != "":
		if method(w, r, "GET") {
			serveUILayout(s, ctx, p, w, r, parts[2])
		}
	// Plan 100: a list's records by list view id, or by object and API name.
	case len(parts) == 3 && parts[1] == "list-records" && parts[2] != "":
		if method(w, r, "GET", "POST") {
			serveUIListRecords(s, ctx, p, w, r, "", parts[2], false)
		}
	case len(parts) == 4 && parts[1] == "list-records" && parts[2] != "" && parts[3] != "":
		if method(w, r, "GET", "POST") {
			serveUIListRecords(s, ctx, p, w, r, parts[2], parts[3], true)
		}
	// list-ui/{x}: a list view id when x has the list view prefix, else the
	// list view summaries of the object x (D100-07).
	case len(parts) == 3 && parts[1] == "list-ui" && parts[2] != "":
		if !method(w, r, "GET") {
			return
		}
		if strings.HasPrefix(parts[2], uiListViewPrefix) {
			serveUIListUI(s, ctx, p, w, r, "", parts[2], false)
		} else {
			serveUIListSummaries(s, ctx, p, w, r, parts[2])
		}
	case len(parts) == 4 && parts[1] == "list-ui" && parts[2] != "" && parts[3] != "":
		if method(w, r, "GET") {
			serveUIListUI(s, ctx, p, w, r, parts[2], parts[3], true)
		}
	// mru-list-*/{object}: the object's Recent list, as list-info,
	// list-records and list-ui answer __Recent (D100-24).
	case len(parts) == 3 && parts[1] == "mru-list-info" && parts[2] != "":
		if method(w, r, "GET") {
			serveUIMRUInfo(s, ctx, p, w, r, parts[2])
		}
	case len(parts) == 3 && parts[1] == "mru-list-records" && parts[2] != "":
		if method(w, r, "GET") {
			serveUIMRURecords(s, ctx, p, w, r, parts[2])
		}
	case len(parts) == 3 && parts[1] == "mru-list-ui" && parts[2] != "":
		if method(w, r, "GET") {
			serveUIMRUUI(s, ctx, p, w, r, parts[2])
		}
	// related-list-info: the related lists of a parent object's layout, one
	// of them, or a batch of them (D100-26 to D100-31, D100-36). The router
	// drops a trailing slash, so batch/{parent}/ is the unserved
	// batch/{parent}; an empty name inside the list reaches the parser, which
	// refuses it.
	case len(parts) == 3 && parts[1] == "related-list-info" && parts[2] != "":
		if method(w, r, "GET") {
			serveUIRelatedSummary(s, ctx, p, w, r, parts[2])
		}
	case len(parts) == 4 && parts[1] == "related-list-info" && parts[2] != "" && parts[2] != "batch" && parts[3] != "":
		if method(w, r, "GET") {
			serveUIRelatedInfo(s, ctx, p, w, r, parts[2], parts[3])
		}
	case len(parts) == 5 && parts[1] == "related-list-info" && parts[2] == "batch" && parts[3] != "":
		if method(w, r, "GET") {
			serveUIRelatedInfoBatch(s, ctx, p, w, r, parts[3], parts[4])
		}
	// related-list-records: one related list of a parent record, a GET batch
	// of lists named in the path, or a POST batch whose body names them
	// (D100-32 to D100-37). batch/{parent}/ is batch/{parent}, as above.
	case len(parts) == 4 && parts[1] == "related-list-records" && parts[2] != "" && parts[2] != "batch" && parts[3] != "":
		if method(w, r, "GET", "POST") {
			serveUIRelatedRecords(s, ctx, p, w, r, parts[2], parts[3])
		}
	case len(parts) == 5 && parts[1] == "related-list-records" && parts[2] == "batch" && parts[3] != "":
		if method(w, r, "GET") {
			serveUIRelatedRecordsBatch(s, ctx, p, w, r, parts[3], parts[4])
		}
	case len(parts) == 4 && parts[1] == "related-list-records" && parts[2] == "batch" && parts[3] != "":
		if method(w, r, "POST") {
			serveUIRelatedRecordsBatchPost(s, ctx, p, w, r, parts[3])
		}
	// lookups/{object}/{field}: POST only; a GET form is not served (G100-06).
	case len(parts) == 4 && parts[1] == "lookups" && parts[2] != "" && parts[3] != "":
		if method(w, r, "POST") {
			serveUILookups(s, ctx, p, w, r, parts[2], parts[3])
		}
	default:
		writeError(w, problem(404, "NOT_FOUND", "Resource not implemented by this candidate"))
	}
}

// writeUITagged answers a UI API GET (D99-22). The ETag is a hash of the
// body, as on REST describe; Last-Modified is sent only when modified is
// set. A matching If-None-Match answers 304 with no body. If-Modified-Since
// is not honoured (G30-14).
func writeUITagged(w http.ResponseWriter, r *http.Request, v any, modified *time.Time) {
	raw, err := json.Marshal(v)
	if err != nil {
		writeError(w, problem(500, "INTERNAL_ERROR", "Request failed"))
		return
	}
	sum := sha256.Sum256(raw)
	if uiTagHeaders(w, r, sum, modified) {
		_, _ = w.Write(append(raw, '\n'))
	}
}

// uiTagHeaders writes the headers of a tagged answer whose body hashes to
// sum: the ETag, Last-Modified when modified is set, and 304 for a matching
// If-None-Match. It reports whether the caller is to write the body.
func uiTagHeaders(w http.ResponseWriter, r *http.Request, sum [sha256.Size]byte, modified *time.Time) bool {
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", etag)
	if modified != nil {
		w.Header().Set("Last-Modified", lastModified(*modified))
	}
	if h := r.Header.Get("If-None-Match"); h != "" && tagMatches(h, etag) {
		w.WriteHeader(http.StatusNotModified)
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	return true
}

// writeUIResults answers {"results": [...]} byte for byte as writeUITagged
// would, from pieces, the JSON of each entry in order. Repeated entries may
// share one slice, so the body is never held whole: a batch that repeats a
// name holds that object's answer once (D99-33).
func writeUIResults(w http.ResponseWriter, r *http.Request, pieces [][]byte) {
	body := func(out io.Writer) {
		_, _ = io.WriteString(out, `{"results":[`)
		for i, piece := range pieces {
			if i > 0 {
				_, _ = io.WriteString(out, ",")
			}
			_, _ = out.Write(piece)
		}
		_, _ = io.WriteString(out, "]}")
	}
	h := sha256.New()
	body(h)
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	if uiTagHeaders(w, r, sum, nil) {
		body(w)
		_, _ = io.WriteString(w, "\n")
	}
}

// uiErrorEntry is err as a batch entry: the status and body writeError
// would write for it.
func uiErrorEntry(err error) uiapi.Entry {
	var api *APIError
	if !errors.As(err, &api) {
		api = &APIError{Status: 500, Code: "SERVER_UNAVAILABLE", Message: "Request failed"}
	}
	return uiapi.Entry{StatusCode: api.Status, Result: api.List()}
}
