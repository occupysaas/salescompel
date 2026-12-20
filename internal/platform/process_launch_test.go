package platform

import (
	"strings"
	"testing"

	"salescompel/internal/dryrun"
)

func TestInvocableProcessNotOffered(t *testing.T) {
	f := newReadFixture(t)
	seedAction(t, f, "Invocable", "<Flow><processType>InvocableProcess</processType><startElementReference>End</startElementReference><decisions><name>End</name></decisions><variables><name>recordId</name><dataType>String</dataType><isInput>true</isInput></variables></Flow>", true)
	expectFlowResponse(t, f, "GET", flowActionsPath, "", 200, map[string]any{"actions": []any{}})
	expectFlowResponse(t, f, "GET", screenAPI+"?recordId="+f.account, "", 200, map[string]any{"flows": []any{}})
}

func TestDryRunProcessLaunch(t *testing.T) {
	s := testStore(t)
	p := dryTenant(t, s)
	caller := func(target string) string {
		return "<Flow><status>Active</status><processType>InvocableProcess</processType><startElementReference>Call</startElementReference><actionCalls><name>Call</name><actionType>flow</actionType><actionName>" + target + "</actionName></actionCalls></Flow>"
	}
	good := "<Flow><status>Active</status><processType>AutoLaunchedFlow</processType><start/></Flow>"
	files := map[string]string{
		"flows/Z.flow":                            good,
		"flows/Bad.flow":                          strings.Replace(good, "<start/>", "<start/><unsupported><name>Refused</name></unsupported>", 1),
		"flows/Draft.flow":                        strings.Replace(good, "Active", "Draft", 1),
		"flows/Selected-1.flow":                   strings.Replace(good, "Active", "Draft", 1),
		"flows/Selected-2.flow":                   strings.Replace(good, "AutoLaunchedFlow", "Flow", 1),
		"flowDefinitions/Selected.flowDefinition": "<FlowDefinition><activeVersionNumber>1</activeVersionNumber></FlowDefinition>",
		"flows/Screen.flow":                       strings.Replace(good, "AutoLaunchedFlow", "Flow", 1),
		"flows/Cycle.flow":                        caller("CallsCycle"),
	}
	want := map[string]string{"Z": "", "Selected": "", "Bad": "can't run:", "CallsBad": "Bad can't run:", "Cycle": "cycle", "Draft": "isn't active", "Screen": "can't be launched by a process", "Missing": "doesn't exist"}
	for name := range want {
		files["flows/Calls"+name+".flow"] = caller(name)
	}
	rep := dryRunFlowFiles(t, s, p, files)
	for _, it := range rep.Items {
		name, ok := strings.CutPrefix(it.Name, "Calls")
		if !ok {
			continue
		}
		reason, ok := want[name]
		if !ok {
			continue
		}
		delete(want, name)
		if reason == "" && it.Classification != dryrun.Supported || reason != "" && (it.Code != "flow-inactive" || !strings.Contains(strings.ToLower(it.Message), strings.ToLower(reason))) {
			t.Errorf("%s: %+v", name, it)
		}
	}
	if len(want) > 0 {
		t.Fatal("missing items", want)
	}
}
