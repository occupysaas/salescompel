package dryrun

import (
	"fmt"
	"strconv"
	"strings"

	"salescompel/internal/flow"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
)

// shownFlowReasons is how many of the support check's reasons a Flow item's
// message names; the rest are counted.
const shownFlowReasons = 3

// activeVersionSet reports whether a FlowDefinition file names an active
// version (activeVersionNumber above 0).
func activeVersionSet(_ string, n *mdapi.Node) bool {
	if n == nil {
		return false
	}
	v, err := strconv.Atoi(strings.TrimSpace(n.Value("activeVersionNumber")))
	return err == nil && v > 0
}

// flowRuns adds a supported item for an active Flow, or an active
// FlowDefinition whose version file is in the deploy, that the runtime
// accepts when compiled with the target catalog, and reports true. It also
// reports true after adding flow-inactive for one whose subflows can't call
// their targets, for a process that can't run, or for a definition naming a
// version that won't exist. Any other flow is left to
// the rule table, which reports flow-inactive.
func (v *MetadataView) flowRuns(snap *metadata.Snapshot, c metadeploy.Checked, files map[string][]byte, archiveCalls func() callTargets) bool {
	cp := c.Component
	if c.Outcome == metadeploy.OutcomeApplied || cp.Node == nil {
		return false
	}
	var content []byte
	switch cp.Type {
	case "Flow":
		if !valueIs("Active", "status")(cp.FullName, cp.Node) {
			return false
		}
		content = files[cp.FileName]
	case "FlowDefinition":
		if !activeVersionSet(cp.FullName, cp.Node) {
			return false
		}
		content = files["flows/"+cp.FullName+".flow"]
	default:
		return false
	}
	if c.MissingVersion != 0 {
		v.classify(c, nil)
		v.Items[len(v.Items)-1].Message += fmt.Sprintf(" The flow has no version %d.", c.MissingVersion)
		return true
	}
	if c.FlowContent != nil {
		content = c.FlowContent
		snap = c.Catalog
	}
	if len(content) == 0 {
		return false
	}
	g, report := flow.Compile(snap, content)
	if !report.Supported {
		p, err := flow.Parse(content)
		if err != nil || p.ProcessType != "Workflow" && p.ProcessType != "InvocableProcess" {
			return false
		}
		v.classify(c, nil)
		v.Items[len(v.Items)-1].Message += processReasons(report.Reasons)
		return true
	}
	self := cp.FullName
	if cp.Type == "Flow" {
		self, _ = metadeploy.FlowName(self)
	}
	calls := callTargets{known: c.FlowTargets}
	if c.FlowTargets == nil && len(g.TargetNames()) != 0 {
		calls = archiveCalls()
		if g.IsProcess() {
			calls.unread = nil
		}
	}
	if reasons := flow.TargetReasons(g, self, calls.known, calls.unread); len(reasons) > 0 {
		v.classify(c, nil)
		it := &v.Items[len(v.Items)-1]
		for _, r := range reasons[:min(len(reasons), shownFlowReasons)] {
			it.Message += " " + r.Message
		}
		if more := len(reasons) - shownFlowReasons; more > 0 {
			it.Message += fmt.Sprintf(" And %d more.", more)
		}
		return true
	}
	v.add(Item{Area: "metadata", Type: cp.Type, Name: cp.FullName, Path: cp.FileName, Classification: Supported, Severity: Info, Message: flowRunsMessage})
	return true
}

// processReasons says why a process can't run. Unlike flowReasons it gives each
// reason's message: an admin whose process worked until now needs to know what
// is missing, such as the email templates of an alert.
func processReasons(reasons []flow.Reason) string {
	var parts []string
	for _, r := range reasons[:min(len(reasons), shownFlowReasons)] {
		part := strings.TrimSuffix(r.Message, ".")
		if r.Element != "" {
			part = flowReasonName(r) + ": " + part
		}
		parts = append(parts, part)
	}
	if more := len(reasons) - shownFlowReasons; more > 0 {
		parts = append(parts, fmt.Sprintf("and %d more", more))
	}
	return " It can't run: " + strings.Join(parts, "; ") + "."
}

const flowRunsMessage = "The runtime accepts this active flow."

// callTargets are the flows a subflow can name after the load, by lower-case
// name. unread ones are in the import but their file can't be read: they count
// as present, and are reported themselves.
type callTargets struct {
	known  map[string]flow.Target
	unread map[string]bool
}

// flowTargets lays the import's flows over the tenant's. Of several versions
// in the import it takes the one the load would activate, else the last.
func flowTargets(snap *metadata.Snapshot, r metadeploy.CheckResult) callTargets {
	known, unread := r.ImportFlowTargets(snap)
	return callTargets{known: known, unread: unread}
}

// flowReasons adds to the last item, a stored Flow, why SalesCompel can't
// run it: the support check's first reasons on the deployed file. Nothing
// is added without the file's bytes or for an applied or failed component.
func (v *MetadataView) flowReasons(content []byte) {
	if len(content) == 0 || len(v.Items) == 0 {
		return
	}
	it := &v.Items[len(v.Items)-1]
	if it.Type != "Flow" || (it.Code != "flow-inactive" && it.Code != "flow-stored") {
		return
	}
	reasons := flow.Check(content).Reasons
	if len(reasons) == 0 {
		return
	}
	names := make([]string, 0, shownFlowReasons)
	for _, r := range reasons[:min(len(reasons), shownFlowReasons)] {
		names = append(names, flowReasonName(r))
	}
	msg := " It can't run: " + strings.Join(names, ", ")
	if more := len(reasons) - shownFlowReasons; more > 0 {
		msg += fmt.Sprintf(" and %d more", more)
	}
	it.Message += msg + "."
}

// flowReasonName names one reason: its element and name, or its message
// when it names no element (a file that can't be read).
func flowReasonName(r flow.Reason) string {
	switch {
	case r.Element == "":
		return strings.TrimSuffix(r.Message, ".")
	case r.Name == "":
		return r.Element
	}
	return r.Element + " " + r.Name
}
