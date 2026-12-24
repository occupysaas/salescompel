package platform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"salescompel/internal/uiapi"
)

// serveUIAPI routes the User Interface API (Plan 99) under ui-api/. Every
// path it does not serve answers as REST answers a path it does not serve.
func serveUIAPI(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	switch {
	case len(parts) == 3 && parts[1] == "records" && parts[2] != "batch":
		if method(w, r, "GET") {
			serveUIRecord(s, ctx, p, w, r, parts[2])
		}
	case len(parts) == 4 && parts[1] == "records" && parts[2] == "batch":
		if method(w, r, "GET") {
			serveUIRecordBatch(s, ctx, p, w, r, parts[3])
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
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", etag)
	if modified != nil {
		w.Header().Set("Last-Modified", lastModified(*modified))
	}
	if h := r.Header.Get("If-None-Match"); h != "" && tagMatches(h, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(raw, '\n'))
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
