package dryrun

import (
	"fmt"
	"strings"

	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
	"salescompel/internal/workflow"
)

// workflowRules adds one item per declared-active rule of a Workflow file and
// reports whether it added any. A file workflow.Parse refuses and one without
// an active rule add none: classify handles them.
//
// Each rule is checked against the catalog with the export's own objects and
// fields (c.Catalog), or the target's when the check gave none.
func (v *MetadataView) workflowRules(c metadeploy.Checked, content []byte, catalog *metadata.Snapshot) bool {
	cp := c.Component
	set, err := workflow.Parse(cp.FullName, content)
	if err != nil {
		return false
	}
	if c.Catalog != nil {
		catalog = c.Catalog
	}
	if catalog == nil {
		catalog = &metadata.Snapshot{}
	}
	active := false
	for _, r := range set.Rules {
		if !r.DeclaredActive {
			continue
		}
		active = true
		report := metadeploy.CheckWorkflowRule(catalog, set, r)
		it := Item{Area: "metadata", Type: cp.Type, Name: cp.FullName + "." + r.Name, Path: cp.FileName, Classification: Supported, Severity: Info, Message: appliedMessage}
		switch {
		case !report.Runs:
			it.Classification, it.Severity, it.Code = StoredNotEnforced, Blocker, "automation-inactive"
			it.Message = Codes[it.Code] + " It can't run: " + workflowReasons(report.Reasons) + "."
		case len(report.Missing) > 0:
			it.Severity, it.Code = Warning, "workflow-action-not-run"
			it.Message = Codes[it.Code] + " Not run: " + workflowMissing(report.Missing) + "."
		}
		v.add(it)
	}
	return active
}

// workflowReasons joins the first reasons and counts the rest.
func workflowReasons(reasons []metadeploy.WorkflowReason) string {
	var texts []string
	for _, r := range reasons[:min(len(reasons), shownFlowReasons)] {
		text := strings.TrimSuffix(r.Message, ".")
		if r.Action != "" {
			text = r.Action + ": " + text
		}
		texts = append(texts, text)
	}
	out := strings.Join(texts, ", ")
	if more := len(reasons) - shownFlowReasons; more > 0 {
		out += fmt.Sprintf(" and %d more", more)
	}
	return out
}

// workflowMissing names the actions left out, and apart from them the ones
// that run without notifying their assignee.
func workflowMissing(missing []metadeploy.WorkflowReason) string {
	var names []string
	for _, m := range missing {
		name := m.Action
		if m.Code == "notification-not-sent" {
			name += " (assignee notification)"
		}
		names = append(names, name)
	}
	return strings.Join(names, ", ")
}
