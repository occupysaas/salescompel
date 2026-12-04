package platform

import (
	"context"
	"encoding/json"
	"net/http"

	"salescompel/internal/policy"
	"salescompel/internal/reports"
)

// spec: rpt-01, rpt-02, rpt-03, rpt-06, rpt-08, fld-02
func serveReports(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	if parts[1] == "analytics" {
		serveAnalyticsPermissions(s, ctx, p, w, r, parts)
		return
	}
	parts = parts[2:]
	allowed := []string{"GET", "POST"}
	switch {
	case len(parts) == 0:
	case len(parts) == 1 && parts[0] == "fields":
		allowed = []string{"GET"}
	case len(parts) == 1 && parts[0] == "run":
		allowed = []string{"POST"}
	case len(parts) == 1:
		allowed = []string{"GET", "PATCH", "DELETE"}
	case len(parts) == 2 && parts[1] == "run":
		allowed = []string{"POST"}
	default:
		writeError(w, problem(404, "NOT_FOUND", "Report not found"))
		return
	}
	if !method(w, r, allowed...) {
		return
	}
	var out any
	status := 200
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		snap := *p.Catalog
		if len(parts) == 1 && parts[0] == "fields" {
			var e error
			out, e = reports.Fields(*p.Catalog, p, r.URL.Query().Get("object"))
			return e
		}
		if len(parts) == 0 {
			if r.Method == "GET" {
				rows, e := reports.List(ctx, s.tx, p, r.URL.Query().Get("folder"), r.URL.Query().Get("q"))
				if e != nil {
					return e
				}
				// List includes stored definitions; apply the same redaction as single GET.
				display := []reports.Report{}
				for _, row := range rows {
					v, e := reports.Get(ctx, s.tx, p, snap, row.ID)
					if e != nil {
						return e
					}
					display = append(display, v)
				}
				out = display
				return nil
			}
			v, e := decodeReport(r, reports.Report{})
			if e != nil {
				return e
			}
			id, e := reports.Create(ctx, s.tx, p, snap, v)
			out = map[string]any{"id": id}
			status = 201
			return e
		}
		if parts[0] == "run" || len(parts) == 2 {
			if len(parts) == 1 && !p.Perms.System().RunReports {
				return problem(403, "INSUFFICIENT_ACCESS", "Insufficient access to reports")
			}
			var d reports.Definition
			opt := reports.RunOptions{}
			var id string
			if len(parts) == 1 {
				fields, e := body(r)
				if e != nil {
					return e
				}
				raw, _ := json.Marshal(fields)
				d, e = reports.DecodeDefinition(raw)
				if e != nil {
					return invalid("JSON_PARSER_ERROR", "Invalid report definition")
				}
				opt.DetailLimit = 20
			} else {
				v, e := reports.LoadForRun(ctx, s.tx, p, parts[0])
				if e != nil {
					return e
				}
				d = v.Definition
				id = v.ID
			}
			exec, e := policy.ForAPI(p, "65.0")
			if e != nil {
				return e
			}
			out, e = reports.Run(ctx, s.tx, exec, snap, d, opt)
			if e != nil {
				return e
			}
			if id != "" {
				return reports.MarkRun(ctx, s.tx, p, id)
			}
			return nil
		}
		v, e := reports.Get(ctx, s.tx, p, snap, parts[0])
		if e != nil {
			return e
		}
		switch r.Method {
		case "GET":
			out = v
			return nil
		case "DELETE":
			status = 204
			return reports.Delete(ctx, s.tx, p, v.ID)
		default:
			next, e := decodeReport(r, v)
			if e != nil {
				return e
			}
			status = 204
			return reports.Update(ctx, s.tx, p, snap, v.ID, next)
		}
	})
	if e != nil {
		writeError(w, e)
		return
	}
	writeJSON(w, status, out)
}

// PATCH replaces supplied definition fields as a unit; omitted fields retain
// their stored values. DecodeDefinition retains explicit showDetails:false.
// spec: rpt-01, rpt-07
func decodeReport(r *http.Request, v reports.Report) (reports.Report, error) {
	fields, e := body(r)
	if e != nil {
		return v, e
	}
	for k, value := range fields {
		raw, _ := json.Marshal(value)
		if value == nil {
			return v, invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid report property")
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
		case "definition":
			v.Definition, e = reports.DecodeDefinition(raw)
			if e != nil {
				return v, invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid report definition")
			}
			continue
		default:
			return v, invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid report property")
		}
		if json.Unmarshal(raw, target) != nil {
			return v, invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid report property")
		}
	}
	return v, nil
}

// Candidate UI capability discovery; resource handlers still authorize writes.
func serveAnalyticsPermissions(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) != 3 || parts[2] != "permissions" {
		writeError(w, problem(404, "NOT_FOUND", "Analytics route not found"))
		return
	}
	if !method(w, r, "GET") {
		return
	}
	var out map[string]bool
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		perms := p.Perms.System()
		out = map[string]bool{
			"runReports":                perms.RunReports,
			"createCustomizeReports":    perms.CreateCustomizeReports,
			"createCustomizeDashboards": perms.CreateCustomizeDashboards,
			"manageReportsInPubFolders": perms.ManageReportsInPubFolders,
			"manageDashbdsInPubFolders": perms.ManageDashbdsInPubFolders,
		}
		return nil
	})
	if e != nil {
		writeError(w, e)
		return
	}
	writeJSON(w, 200, out)
}
