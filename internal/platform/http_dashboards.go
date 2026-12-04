package platform

import (
	"context"
	"encoding/json"
	"net/http"

	"salescompel/internal/dashboards"
	"salescompel/internal/policy"
)

// spec: dsh-01, dsh-02, dsh-03, fld-02
func serveDashboards(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	parts = parts[2:]
	allowed := []string{"GET", "POST"}
	switch {
	case len(parts) == 0:
	case len(parts) == 1:
		allowed = []string{"GET", "PATCH", "DELETE"}
	case len(parts) == 2 && parts[1] == "run":
		allowed = []string{"POST"}
	default:
		writeError(w, problem(404, "NOT_FOUND", "Dashboard not found"))
		return
	}
	if !method(w, r, allowed...) {
		return
	}
	status := 200
	var out any
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		snap := *p.Catalog
		if len(parts) == 0 {
			if r.Method == "GET" {
				var e error
				out, e = dashboards.List(ctx, s.tx, p, r.URL.Query().Get("folder"), r.URL.Query().Get("q"))
				return e
			}
			v, e := decodeDashboard(r, dashboards.Dashboard{})
			if e != nil {
				return e
			}
			id, e := dashboards.Create(ctx, s.tx, p, snap, v)
			out = map[string]any{"id": id}
			status = 201
			return e
		}
		if len(parts) == 2 {
			exec, e := policy.ForAPI(p, "65.0")
			if e != nil {
				return e
			}
			out, e = dashboards.Run(ctx, s.tx, exec, snap, p, parts[0])
			return e
		}
		v, e := dashboards.Get(ctx, s.tx, p, snap, parts[0])
		if e != nil {
			return e
		}
		switch r.Method {
		case "GET":
			out = v
			return nil
		case "DELETE":
			status = 204
			return dashboards.Delete(ctx, s.tx, p, v.ID)
		default:
			next, e := decodeDashboard(r, v)
			if e != nil {
				return e
			}
			status = 204
			return dashboards.Update(ctx, s.tx, p, snap, v.ID, next)
		}
	})
	if e != nil {
		writeError(w, e)
		return
	}
	writeJSON(w, status, out)
}

// spec: dsh-01, fld-02
func decodeDashboard(r *http.Request, v dashboards.Dashboard) (dashboards.Dashboard, error) {
	fields, e := body(r)
	if e != nil {
		return v, e
	}
	for k, value := range fields {
		raw, _ := json.Marshal(value)
		if value == nil {
			return v, invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid dashboard property")
		}
		var target any
		switch k {
		case "developerName":
			target = &v.DeveloperName
		case "label":
			target = &v.Label
		case "description":
			target = &v.Description
		case "folder":
			target = &v.Folder
		case "components":
			target = &v.Components
		default:
			return v, invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid dashboard property")
		}
		if json.Unmarshal(raw, target) != nil {
			return v, invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid dashboard property")
		}
	}
	return v, nil
}
