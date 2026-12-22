package platform

import (
	"net/http"

	"salescompel/internal/bulk"
)

// limitsBody builds the /limits response (D30-26): DailyApiRequests is the
// real counter, the three Bulk keys report real usage (D32-27), two of them
// against the tenant's maxima (D48-11), SingleEmail is the real daily email count (D52-17), MassEmail the real daily
// list email count apart from it (D80-18), every other key reports its default
// with nothing used.
func limitsBody(used, max int64, usage bulk.Usage, maxima bulk.Maxima, emails, mass [2]int64) map[string]any {
	out := make(map[string]any, len(limitDefaults)+1)
	for _, d := range limitDefaults {
		m, n := d.max, 0
		switch d.name {
		case "DailyBulkApiBatches":
			m, n = int64(maxima.Batches), usage.Batches
		case "DailyBulkV2QueryJobs":
			m, n = int64(maxima.QueryJobs), usage.QueryJobs
		case "DailyBulkV2QueryFileStorageMB":
			n = usage.QueryStorageMB
		case "SingleEmail", "MassEmail":
			c := emails
			if d.name == "MassEmail" {
				c = mass
			}
			out[d.name] = map[string]any{"Max": c[1], "Remaining": max64(c[1]-c[0], 0)}
			continue
		}
		out[d.name] = map[string]any{"Max": m, "Remaining": max64(m-int64(n), 0)}
	}
	remaining := max - used
	if remaining < 0 {
		remaining = 0
	}
	out["DailyApiRequests"] = map[string]any{"Max": max, "Remaining": remaining}
	out["PermissionSets"] = map[string]any{"Max": int64(1500), "Remaining": int64(1500), "CreateCustom": map[string]any{"Max": int64(12), "Remaining": int64(12)}}
	return out
}

func max64(a, b int64) int64 {
	if a < b {
		return b
	}
	return a
}

func serveLimits(s *Store, o Options, w http.ResponseWriter, r *http.Request, tenant string) {
	if !method(w, r, "GET") {
		return
	}
	used, max, e := usageToday(r.Context(), s, tenant)
	if e != nil {
		writeError(w, problem(503, "SERVER_UNAVAILABLE", "Request failed"))
		return
	}
	usage, maxima, e := s.Bulk().Usage(r.Context(), tenant)
	if e != nil {
		writeError(w, problem(503, "SERVER_UNAVAILABLE", "Request failed"))
		return
	}
	emailsUsed, emailsMax, e := emailUsage(r.Context(), s, tenant, o.now())
	if e != nil {
		writeError(w, problem(503, "SERVER_UNAVAILABLE", "Request failed"))
		return
	}
	massUsed, massMax, e := massEmailUsage(r.Context(), s, tenant, o.now())
	if e != nil {
		writeError(w, problem(503, "SERVER_UNAVAILABLE", "Request failed"))
		return
	}
	writeJSON(w, 200, limitsBody(used, max, usage, maxima, [2]int64{emailsUsed, emailsMax}, [2]int64{massUsed, massMax}))
}
