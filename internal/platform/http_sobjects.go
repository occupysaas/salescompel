package platform

import (
	"context"
	"net/http"
	"strings"

	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// serveSObjects serves the sobjects routes: the global describe, an
// object's describe, layouts and changes, and record create, read, update,
// delete, upsert and blob reads.
func serveSObjects(s *Store, ctx context.Context, p Principal, catalog metadata.Snapshot, w http.ResponseWriter, r *http.Request, parts []string) {
	if parts[0] != "sobjects" {
		writeError(w, problem(404, "NOT_FOUND", "Resource not implemented by this candidate"))
		return
	}
	if len(parts) == 1 {
		if !method(w, r, "GET") {
			return
		}
		objects := []Object{}
		for _, object := range catalog.Objects {
			if !records.Readable(p, object.Name) {
				continue
			}
			d, dErr := records.Describe(p, object.Name)
			if dErr != nil {
				writeError(w, problem(500, "INTERNAL_ERROR", "Describe failed"))
				return
			}
			objects = append(objects, d)
		}
		changed, cErr := s.CatalogEpoch(ctx, p)
		if cErr != nil {
			writeError(w, problem(500, "INTERNAL_ERROR", "Describe failed"))
			return
		}
		writeDescribe(w, r, map[string]any{"sobjects": objects, "encoding": "UTF-8", "maxBatchSize": 1}, changed)
		return
	}
	definition, lookupErr := catalog.Object(parts[1])
	// D33-02: a hidden object is answered as an unknown one.
	object, known := definition.Name, lookupErr == nil && records.Readable(p, definition.Name)
	if !known {
		writeError(w, problem(404, "NOT_FOUND", "Object not found"))
		return
	}
	if len(parts) >= 4 && parts[2] == "describe" && parts[3] == "layouts" {
		handleDescribeLayouts(s, p, w, r, object, parts)
		return
	}
	if len(parts) == 3 && (parts[2] == "updated" || parts[2] == "deleted") {
		serveChanges(s, ctx, p, w, r, object, parts[2])
		return
	}
	if len(parts) == 3 && parts[2] == "describe" {
		if method(w, r, "GET") {
			d, dErr := s.Describe(ctx, p, object)
			if dErr != nil {
				writeError(w, problem(500, "INTERNAL_ERROR", "Describe failed"))
				return
			}
			changed, cErr := s.CatalogEpoch(ctx, p)
			if cErr != nil {
				writeError(w, problem(500, "INTERNAL_ERROR", "Describe failed"))
				return
			}
			writeDescribe(w, r, d, changed)
		}
		return
	}
	if len(parts) == 2 {
		if !method(w, r, "POST") {
			return
		}
		if _, blob := blobFields[object]; blob && strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/") {
			// Not observed (gap G45-04): only the JSON form is built.
			writeError(w, problem(415, "UNSUPPORTED_MEDIA_TYPE", "Multipart create is not supported by this candidate; send JSON with a base64 "+blobFields[object]))
			return
		}
		data, e := body(r)
		if e != nil {
			writeError(w, e)
			return
		}
		id, e := s.Create(ctx, p, object, data)
		if e != nil {
			writeError(w, e)
			return
		}
		writeJSON(w, 201, map[string]any{"id": id, "success": true, "errors": []any{}})
		return
	}
	if isBlobRoute(object, parts) {
		serveBlob(s, ctx, p, w, r, object, parts[2])
		return
	}
	if len(parts) == 4 && (r.Method == "PATCH" || records.IsExternalKey(definition, parts[2])) {
		serveUpsert(s, ctx, p, w, r, object, parts)
		return
	}
	if len(parts) != 3 {
		writeError(w, problem(404, "NOT_FOUND", "Resource not implemented"))
		return
	}
	serveRecord(s, ctx, p, w, r, object, parts[2])
}
