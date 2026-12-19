package dryrun

import (
	"fmt"
	"maps"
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
// their targets. Any other flow is left to the rule table, which reports
// flow-inactive.
func (v *MetadataView) flowRuns(snap *metadata.Snapshot, c metadeploy.Checked, files map[string][]byte, calls callTargets) bool {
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
	if len(content) == 0 {
		return false
	}
	g, report := flow.Compile(snap, content)
	if !report.Supported {
		return false
	}
	self := cp.FullName
	if cp.Type == "Flow" {
		self, _ = metadeploy.FlowName(self)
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
func flowTargets(r metadeploy.CheckResult) callTargets {
	calls := callTargets{known: map[string]flow.Target{}, unread: map[string]bool{}}
	maps.Copy(calls.known, r.StoredFlows)
	defined := map[string]int{} // the active version each definition names, 0 for none
	for _, c := range r.Components {
		if cp := c.Component; cp.Type == "FlowDefinition" && cp.Node != nil {
			n, _ := strconv.Atoi(strings.TrimSpace(cp.Node.Value("activeVersionNumber")))
			defined[strings.ToLower(cp.FullName)] = n
		}
	}
	active := map[string]bool{}
	for _, c := range r.Components { // a flow's versions come in order
		if c.Component.Type != "Flow" {
			continue
		}
		base, n := metadeploy.FlowName(c.Component.FullName)
		key := strings.ToLower(base)
		p, err := flow.Parse(r.Files[c.Component.FileName])
		if err != nil {
			calls.unread[key] = true
			continue
		}
		activates := p.Status == "Active"
		if want, ok := defined[key]; ok {
			activates = want > 0 && (n == want || n == 0)
		}
		if active[key] && !activates {
			continue
		}
		active[key] = activates
		calls.known[key] = flow.Target{ProcessType: p.ProcessType, TriggerType: p.TriggerType, RecordTriggerType: p.RecordTriggerType}
	}
	return calls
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
