package platform

import (
	"net/http"
	"strings"

	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

// autoAssignHeader reads the request's Sforce-Auto-Assign header (Plan 76,
// D76-09). Absent, empty or TRUE (any case) runs the active Lead rule; FALSE
// runs none; any other value names an AssignmentRule, which the records stage
// runs only when it is the active Lead rule. A 15-character ID is
// widened to 18; a value that is no ID at all is passed on unchanged, so the
// records stage refuses it at the first Lead write and other objects ignore it.
func autoAssignHeader(r *http.Request) records.AutoAssign {
	v := strings.TrimSpace(r.Header.Get("Sforce-Auto-Assign"))
	switch {
	case v == "" || strings.EqualFold(v, "true"):
		return records.AutoAssign{Mode: records.AutoAssignActive}
	case strings.EqualFold(v, "false"):
		return records.AutoAssign{Mode: records.AutoAssignNone}
	}
	if id, err := recordid.Normalize("01Q", v); err == nil {
		v = id
	}
	return records.AutoAssign{Mode: records.AutoAssignRule, RuleID: v}
}
