package platform

import (
	"context"
	"net/http"
)

// serveComposite answers the Composite resources under apiBase.
func serveComposite(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	if !method(w, r, "POST") {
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
