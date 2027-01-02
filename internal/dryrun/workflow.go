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
// The deploy check gives the file's rules with the actions the target already
// has (c.Workflow), and the catalog with the export's own objects and fields
// (c.Catalog). SplitCode lists the file whole, so a narrow package.xml hides
// no rule. Without them the file is judged by itself
// against catalog, the target's.
func (v *MetadataView) workflowRules(c metadeploy.Checked, content []byte, catalog *metadata.Snapshot) bool {
	cp := c.Component
	var set workflow.Set
	if c.Workflow != nil {
		set = *c.Workflow
	} else {
		var err error
		if set, err = workflow.Parse(cp.FullName, content); err != nil {
			return false
		}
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

// outboundMessages adds one item per outbound message that sends nothing after
// the load, used by a rule or not: its switch is off (D98-04), or it has a
// field that can't be sent (D98-13).
func (v *MetadataView) outboundMessages(c metadeploy.Checked) {
	item := func(name, code string, class Class) {
		v.add(Item{Area: "metadata", Type: "WorkflowOutboundMessage", Name: c.Component.FullName + "." + name, Path: c.Component.FileName,
			Classification: class, Severity: Warning, Code: code})
	}
	for _, name := range c.HeldMessages {
		item(name, "outbound-held", Supported)
	}
	for _, name := range c.UnsentMessages {
		item(name, "outbound-field-unsupported", StoredNotEnforced)
	}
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
