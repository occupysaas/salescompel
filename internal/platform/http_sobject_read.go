package platform

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
)

// restFields splits a REST ?fields= value the way the standalone record GET
// does (D33-03): nil when absent or empty, otherwise the comma-separated names.
func restFields(v string) []string {
	if v == "" {
		return nil
	}
	return strings.Split(v, ",")
}

func splitFields(raw string) []string {
	out := []string{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	return append(out, strings.Split(raw, ",")...)
}

// serveRecord handles GET, PATCH and DELETE on /sobjects/{object}/{id}.
func serveRecord(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, object, id string) {
	if !method(w, r, "GET", "PATCH", "DELETE") {
		return
	}
	switch r.Method {
	case "GET":
		row, st, stamped, e := s.ReadStamped(ctx, p, object, id, restFields(r.URL.Query().Get("fields"))...)
		if e != nil {
			writeError(w, s.withMigrationHint(ctx, p, object, id, e))
			return
		}
		if stamped { // the tag is the record's, not the projection's
			if answer, withETag := notModified(r, recordETag(st.ID, st.System), st.Modified); answer {
				serveNotModified(w, st, withETag)
				return
			}
			recordHeaders(w, st)
		}
		writeJSON(w, 200, row)
	case "PATCH":
		data, e := body(r)
		if e != nil {
			writeError(w, e)
			return
		}
		if e = s.UpdateIf(ctx, p, object, id, data, patchPrecondition(r)); e != nil {
			if !writePrecondition(w, e) {
				writeError(w, e)
			}
			return
		}
		writeJSON(w, 204, nil)
	case "DELETE":
		if e := s.Delete(ctx, p, object, id); e != nil {
			writeError(w, e)
			return
		}
		writeJSON(w, 204, nil)
	}
}

func (s *Store) withMigrationHint(ctx context.Context, p Principal, object, id string, readErr error) error {
	// A non-retrieveable object also answers NOT_FOUND. Only a missing
	// record can carry a migration hint.
	var api *APIError
	if !errors.As(readErr, &api) || api.Status != 404 || api.Code != "NOT_FOUND" || api.Message != "The requested resource does not exist" {
		return readErr
	}
	target, ok, err := s.MigratedAs(ctx, p.Tenant, id)
	if err != nil {
		log.Printf("migration lookup failed for tenant %s: %v", p.Tenant, err)
		return readErr
	}
	if !ok {
		return readErr
	}
	if name, known := objectOf(p, target); !known || name != object {
		return readErr
	}
	return problem(404, "NOT_FOUND", api.Message+". This record was migrated as "+target)
}
