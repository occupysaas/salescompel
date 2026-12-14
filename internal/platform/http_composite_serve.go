package platform

import (
	"context"
	"net/http"
)

// serveComposite answers the Composite resources under apiBase: composite,
// composite/graph, composite/batch and composite/tree/{sObject}. Batch counts
// one API request per subrequest (D51-06), including the arrival count, and is
// refused whole when that passes the daily allowance.
func serveComposite(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 2 && parts[1] == "tree" {
		writeError(w, problem(404, "NOT_FOUND", "The requested resource does not exist"))
		return
	}
	if !method(w, r, "POST") {
		return
	}
	if len(parts) == 3 && parts[1] == "tree" {
		roots, e := decodeTree(r.Body)
		if e != nil {
			writeError(w, e)
			return
		}
		body, status, e := s.CompositeTree(ctx, p, parts[2], roots, apiVersion)
		if e != nil {
			writeError(w, e)
			return
		}
		writeJSON(w, status, body)
		return
	}
	if len(parts) == 2 && parts[1] == "batch" {
		req, e := decodeCompositeBatch(r.Body)
		if e != nil {
			writeError(w, e)
			return
		}
		if more := int64(len(req.BatchRequests) - 1); more > 0 {
			if refused := chargeRequests(ctx, s, p, w, more); refused != nil {
				writeError(w, refused)
				return
			}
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
