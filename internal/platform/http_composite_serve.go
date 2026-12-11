package platform

import (
	"context"
	"net/http"
)

// serveComposite answers the Composite resources under apiBase: composite,
// composite/graph and composite/batch. A Batch request counts one API request
// per subrequest (D51-06); the request itself was counted on arrival.
func serveComposite(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 2 && parts[1] != "graph" && parts[1] != "batch" {
		writeError(w, problem(404, "NOT_FOUND", "The requested resource does not exist"))
		return
	}
	if !method(w, r, "POST") {
		return
	}
	if len(parts) == 2 && parts[1] == "batch" {
		req, e := decodeCompositeBatch(r.Body)
		if e != nil {
			writeError(w, e)
			return
		}
		if more := int64(len(req.BatchRequests) - 1); more > 0 {
			countMoreAndAnnounce(ctx, s, p.Tenant, w, more)
		}
		result, e := s.CompositeBatch(ctx, p, req)
		if e != nil {
			writeError(w, e)
			return
		}
		writeJSON(w, 200, result)
		return
	}
	if len(parts) == 2 {
		req, e := decodeCompositeGraph(r.Body)
		if e != nil {
			writeError(w, e)
			return
		}
		result, e := s.CompositeGraph(ctx, p, req)
		if e != nil {
			writeError(w, e)
			return
		}
		writeJSON(w, 200, result)
		return
	}
	req, e := decodeComposite(r.Body)
	if e != nil {
		writeError(w, e)
		return
	}
	result, e := s.Composite(ctx, p, req)
	if e != nil {
		writeError(w, e)
		return
	}
	writeJSON(w, 200, result)
}
