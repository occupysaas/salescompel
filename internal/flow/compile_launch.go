package flow

import (
	"fmt"
	"strings"
)

func (c *compiler) processLaunch(e *xmlOption) bool {
	return c.g.IsProcess() && e.XMLName.Local == "actionCalls" && e.field("actionType") == "flow"
}

func (t Target) launchable() bool {
	return t.Active && t.Problem == "" && t.TriggerType == "" && t.RecordTriggerType == "" &&
		(t.ProcessType == "AutoLaunchedFlow" || t.ProcessType == "InvocableProcess")
}

func launchReason(n *Node, self string, t Target, found, trusted bool) Reason {
	name := n.Subflow.Flow
	prefix := fmt.Sprintf("%s (Action) - The flow %s ", n.Name, name)
	r := Reason{Element: n.Kind, Name: n.Name, Code: CodeUnsupportedOption}
	switch {
	case strings.EqualFold(name, self):
		r.Code, r.Message = CodeInvalidReference, prefix+"refers to itself. Process launch cycles are not allowed."
	case trusted || found && t.launchable():
		return Reason{}
	case !found:
		r.Code, r.Message = CodeInvalidReference, prefix+"doesn't exist."
	case !t.Active && t.Problem == "":
		r.Message = prefix + "isn't active."
	case t.TriggerType != "" || t.RecordTriggerType != "" || (t.ProcessType != "AutoLaunchedFlow" && t.ProcessType != "InvocableProcess"):
		r.Message = prefix + "can't be launched by a process."
	default:
		r.Message = prefix + "can't run: " + t.Problem
	}
	return r
}
