package dryrun

import (
	"regexp"
	"strings"

	"salescompel/internal/metadeploy"
)

var approvalCode = regexp.MustCompile(`\((approval-[a-z-]+)\)\.$`)

// approvalReasons rewrites the item classify added for an ApprovalProcess
// file by what the deploy check did with it (Plan 75). An applied process
// runs as declared; one forced inactive is a blocker naming why, unless the
// only reason is users the target doesn't have yet: the load creates users
// after the metadata, so that is a warning. Each part stored without running (an
// action, an approver or submitter type) adds a warning of its own code.
func (v *MetadataView) approvalReasons(c metadeploy.Checked) {
	cp := c.Component
	if len(v.Items) == 0 {
		return
	}
	it := &v.Items[len(v.Items)-1]
	if it.Type != cp.Type || it.Name != cp.FullName {
		return
	}
	var reasons []string
	codes := map[string]bool{}
	inactive := false
	for _, m := range c.Messages {
		switch {
		case strings.HasSuffix(m.Problem, " was stored inactive."):
			inactive = true
		case m.ProblemType == "Warning":
			if g := approvalCode.FindStringSubmatch(m.Problem); g != nil {
				reasons = append(reasons, strings.TrimSuffix(m.Problem, " ("+g[1]+")."))
				codes[g[1]] = true
			}
		}
	}
	if c.Outcome == metadeploy.OutcomeFailed {
		return
	}
	// Missing users alone: the load creates them after the metadata.
	onlyUsers := codes["approval-users-missing"] && !codes["approval-criteria-unsupported"]
	for _, r := range reasons {
		onlyUsers = onlyUsers && !strings.Contains(r, " has no approver ")
	}
	switch {
	case inactive && onlyUsers:
		it.Classification, it.Severity, it.Code, it.Message = StoredNotEnforced, Warning, "approval-users-missing", Codes["approval-users-missing"]
	case inactive:
		it.Classification, it.Severity, it.Code = StoredNotEnforced, Blocker, "automation-inactive"
		it.Message = Codes["automation-inactive"] + " It can't run: " + strings.Join(reasons[:min(len(reasons), shownFlowReasons)], "; ") + "."
		return
	case c.Outcome == metadeploy.OutcomeApplied:
		it.Classification, it.Severity, it.Code, it.Message = Supported, Info, "", appliedMessage
	}
	for _, code := range []string{"approval-action-not-run", "approval-approver-unsupported", "approval-submitter-unsupported"} {
		if codes[code] {
			v.add(Item{Area: "metadata", Type: cp.Type, Name: cp.FullName, Path: cp.FileName, Classification: StoredNotEnforced, Severity: Warning, Code: code})
		}
	}
}
