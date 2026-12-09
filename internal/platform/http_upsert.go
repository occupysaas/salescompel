package platform

import (
	"context"
	"errors"
	"net/http"

	"salescompel/internal/records"
)

// recordURL is a record's REST URL, as Location and the 300 body give it.
func recordURL(object, id string) string { return apiBase + "sobjects/" + object + "/" + id }

// multipleMatchURLs turns the IDs of a MultipleMatchError into the record
// URLs REST answers with, status 300 (D32-23). ok is false for other errors.
func multipleMatchURLs(object string, err error) (urls []string, ok bool) {
	var multi *records.MultipleMatchError
	if !errors.As(err, &multi) {
		return nil, false
	}
	urls = make([]string, len(multi.IDs))
	for i, id := range multi.IDs {
		urls[i] = recordURL(object, id)
	}
	return urls, true
}

// serveUpsert handles PATCH /sobjects/{object}/{field}/{value}: 201 for a
// new record, 200 with the same body for an update, both with Location.
func serveUpsert(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, object string, parts []string) {
	if !method(w, r, "PATCH") {
		return
	}
	data, e := body(r)
	if e != nil {
		writeError(w, e)
		return
	}
	id, created, e := s.UpsertBy(ctx, p, object, parts[2], parts[3], data, patchPrecondition(r))
	if urls, multiple := multipleMatchURLs(object, e); multiple {
		writeJSON(w, 300, urls)
		return
	}
	if e != nil {
		if !writePrecondition(w, e) {
			writeError(w, e)
		}
		return
	}
	status := 200
	if created {
		status = 201
	}
	w.Header().Set("Location", recordURL(object, id))
	writeJSON(w, status, map[string]any{"id": id, "created": created, "success": true, "errors": []any{}})
}
