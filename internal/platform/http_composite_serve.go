package platform

import (
	"context"
	"net/http"
)

// serveComposite answers the Composite resources under apiBase:
// composite and composite/graph. composite/batch is not served yet.
func serveComposite(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 2 && parts[1] != "graph" {
		writeError(w, problem(404, "NOT_FOUND", "The requested resource does not exist"))
		return
	}
	if !method(w, r, "POST") {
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
