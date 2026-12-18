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
// accepts when compiled with the target catalog, and reports true. Any
// other flow is left to the rule table, which reports flow-inactive.
func (v *MetadataView) flowRuns(snap *metadata.Snapshot, c metadeploy.Checked, files map[string][]byte) bool {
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
	if _, report := flow.Compile(snap, content); !report.Supported {
		return false
	}
	v.add(Item{Area: "metadata", Type: cp.Type, Name: cp.FullName, Path: cp.FileName, Classification: Supported, Severity: Info, Message: flowRunsMessage})
	return true
}

const flowRunsMessage = "The runtime accepts this active flow."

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
