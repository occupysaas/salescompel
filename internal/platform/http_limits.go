package platform

import "net/http"

// limitsBody builds the /limits response (D30-26): DailyApiRequests is the
// real counter, every other key reports its default with nothing used.
func limitsBody(used, max int64) map[string]any {
	out := make(map[string]any, len(limitDefaults)+1)
	for _, d := range limitDefaults {
		out[d.name] = map[string]any{"Max": d.max, "Remaining": d.max}
	}
	remaining := max - used
	if remaining < 0 {
		remaining = 0
	}
	out["DailyApiRequests"] = map[string]any{"Max": max, "Remaining": remaining}
	out["PermissionSets"] = map[string]any{"Max": int64(1500), "Remaining": int64(1500), "CreateCustom": map[string]any{"Max": int64(12), "Remaining": int64(12)}}
	return out
}

func serveLimits(w http.ResponseWriter, r *http.Request, used, max int64, counted bool) {
	if !method(w, r, "GET") {
		return
	}
	if !counted {
		writeError(w, problem(503, "SERVER_UNAVAILABLE", "Request failed"))
		return
	}
	writeJSON(w, 200, limitsBody(used, max))
}
