package dryrun

import (
	"context"
	"fmt"
	"strings"

	"salescompel/internal/assignment"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
)

// assignmentReasons rewrites the last item, the one classify added for a
// Lead AssignmentRules file, by what SalesCompel does with the file's active
// rule. Other objects, a file without bytes, a file assignment.Parse refuses
// (the deploy check reports it as metadata-invalid) and a file without an
// active rule keep the item classify gave.
//
// The outcome is trusted as it stands: the deploy check already ran the
// rule's support check against the target tenant, users included, and
// applied the file only when the rule can run there. A stored outcome means
// the check refused the rule. The support check runs here again without
// users, against catalog (an empty catalog when there is none, so criteria
// and formulas count as refused): a reason it finds is a blocker. When it
// finds none but the rule assigns to a user, the deploy can only have refused
// it for users the target lacks; the load creates users later, so that is a
// warning to activate the rule in Setup afterwards.
func (v *MetadataView) assignmentReasons(c metadeploy.Checked, content []byte, catalog *metadata.Snapshot) {
	cp := c.Component
	if !strings.EqualFold(cp.FullName, "Lead") || len(content) == 0 || len(v.Items) == 0 {
		return
	}
	it := &v.Items[len(v.Items)-1]
	if it.Type != cp.Type || it.Name != cp.FullName {
		return
	}
	rules, err := assignment.Parse("Lead", content)
	if err != nil {
		return
	}
	var r assignment.Rule
	found := false
	for _, x := range rules {
		if x.DeclaredActive {
			r, found = x, true
			break
		}
	}
	if !found {
		return
	}
	applied := func() {
		it.Classification, it.Severity, it.Code, it.Message = Supported, Info, "", appliedMessage
	}
	if c.Outcome == metadeploy.OutcomeApplied {
		applied()
		v.assignmentEmail(cp.Type, cp.FullName, cp.FileName, r)
		return
	}
	snap := catalog
	if snap == nil {
		snap = &metadata.Snapshot{}
	}
	report := metadeploy.CheckAssignmentRule(context.Background(), nil, snap, r, false)
	switch {
	case !report.Runs:
		names := make([]string, 0, shownFlowReasons)
		for _, x := range report.Reasons[:min(len(report.Reasons), shownFlowReasons)] {
			names = append(names, x.Message)
		}
		msg := Codes["automation-inactive"] + " It can't run: " + strings.Join(names, ", ")
		if more := len(report.Reasons) - shownFlowReasons; more > 0 {
			msg += fmt.Sprintf(" and %d more", more)
		}
		it.Classification, it.Severity, it.Code, it.Message = StoredNotEnforced, Blocker, "automation-inactive", msg+"."
		return
	case assignsToUser(r):
		it.Classification, it.Severity, it.Code, it.Message = StoredNotEnforced, Warning, "assignment-users-missing", Codes["assignment-users-missing"]
	default:
		applied()
	}
	v.assignmentEmail(cp.Type, cp.FullName, cp.FileName, r)
}

// assignsToUser reports whether an entry of r assigns to a user rather than a
// queue.
func assignsToUser(r assignment.Rule) bool {
	for _, e := range r.Entries {
		if !strings.EqualFold(e.AssignedToType, "Queue") {
			return true
		}
	}
	return false
}

// assignmentEmail adds a warning when an entry of r names an email template:
// SalesCompel stores it but sends no assignment email.
func (v *MetadataView) assignmentEmail(kind, name, path string, r assignment.Rule) {
	for _, e := range r.Entries {
		if strings.TrimSpace(e.Template) != "" {
			v.add(Item{Area: "metadata", Type: kind, Name: name, Path: path, Classification: StoredNotEnforced, Severity: Warning, Code: "assignment-email-not-sent"})
			return
		}
	}
}
