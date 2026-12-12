package platform

import (
	"net/http"

	"salescompel/internal/bulk"
)

// limitsBody builds the /limits response (D30-26): DailyApiRequests is the
// real counter, the three Bulk keys report real usage (D32-27), every other
// key reports its default with nothing used.
func limitsBody(used, max int64, usage bulk.Usage) map[string]any {
	out := make(map[string]any, len(limitDefaults)+1)
	for _, d := range limitDefaults {
		out[d.name] = map[string]any{"Max": d.max, "Remaining": d.max}
	}
	for name, n := range map[string]int{"DailyBulkApiBatches": usage.Batches, "DailyBulkV2QueryJobs": usage.QueryJobs, "DailyBulkV2QueryFileStorageMB": usage.QueryStorageMB} {
		for _, d := range limitDefaults {
			if d.name == name {
				out[name] = map[string]any{"Max": d.max, "Remaining": max64(d.max-int64(n), 0)}
			}
		}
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

func serveLimits(s *Store, w http.ResponseWriter, r *http.Request, tenant string) {
	if !method(w, r, "GET") {
		return
	}
	used, max, e := usageToday(r.Context(), s, tenant)
	if e != nil {
		writeError(w, problem(503, "SERVER_UNAVAILABLE", "Request failed"))
		return
	}
	usage, e := s.Bulk().Usage(r.Context(), tenant)
	if e != nil {
		writeError(w, e)
		return
	}
	writeJSON(w, 200, limitsBody(used, max, usage))
}
