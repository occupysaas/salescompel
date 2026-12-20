package dryrun

import (
	"strings"
	"testing"

	"salescompel/internal/flow"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadeploy"
)

func dryProcess(processType, body string) string {
	meta := func(name, kind, val string) string {
		return "<processMetadataValues><name>" + name + "</name><value><" + kind + ">" + val + "</" + kind + "></value></processMetadataValues>"
	}
	record := func(name string) string {
		return "<variables><name>" + name + "</name><dataType>SObject</dataType><objectType>Account</objectType></variables>"
	}
	xml := "<Flow><status>Active</status><processType>" + processType + "</processType><startElementReference>First</startElementReference>" + body
	if processType == "Workflow" {
		xml += record("current") + record("prior") + meta("ObjectType", "stringValue", "Account") + meta("TriggerType", "stringValue", "onAllChanges") + meta("ObjectVariable", "elementReference", "current") + meta("OldObjectVariable", "elementReference", "prior")
	}
	return xml + "</Flow>"
}

func TestDryRunProcess(t *testing.T) {
	for _, name := range []string{"Workflow", "InvocableProcess"} {
		flow.RegisterType(name, "")
		t.Cleanup(func() { flow.UnregisterType(name, "") })
	}
	for _, name := range []string{"decisions", "actionCalls"} {
		flow.Register(name)
		t.Cleanup(func() { flow.Unregister(name) })
	}
	action := func(name, kind string) string {
		return "<actionCalls><name>" + name + "</name><actionName>" + name + "</actionName><actionType>" + kind + "</actionType></actionCalls>"
	}
	good := "<decisions><name>First</name></decisions>"
	alert := action("First", "emailAlert")
	alertReason := " It can't run: actionCalls First: Email alerts require email templates."
	many := good + action("A", "emailAlert") + action("B", "chatterPost") + action("C", "emailAlert") + action("D", "emailAlert") + action("E", "emailAlert")
	for _, tc := range []struct{ name, kind, xml, reasons string }{
		{"process", "Flow", dryProcess("Workflow", good), ""},
		{"invocable", "Flow", dryProcess("InvocableProcess", good), ""},
		{"email alert", "Flow", dryProcess("Workflow", alert), alertReason},
		{"invocable with email alert", "Flow", dryProcess("InvocableProcess", alert), alertReason},
		{"many", "Flow", dryProcess("Workflow", many), " It can't run: actionCalls A: Email alerts require email templates; actionCalls B: chatterPost actions aren't supported in flows yet; actionCalls C: Email alerts require email templates; and 2 more."},
		{"definition", "FlowDefinition", dryProcess("Workflow", alert), alertReason},
		{"definition of a process that runs", "FlowDefinition", dryProcess("Workflow", good), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := metadeploy.Checked{Component: mdapi.Component{Type: tc.kind, FullName: "P", FileName: "flows/P.flow", Node: node(t, tc.xml)}, Outcome: metadeploy.OutcomeStored}
			if tc.kind == "FlowDefinition" {
				c.Component.FileName, c.Component.Node = "flowDefinitions/P.flowDefinition", node(t, "<FlowDefinition><activeVersionNumber>1</activeVersionNumber></FlowDefinition>")
			}
			v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c}, Files: map[string][]byte{"flows/P.flow": []byte(tc.xml)}}, nil, "", nil)
			if len(v.Items) != 1 {
				t.Fatalf("%+v", v.Items)
			}
			it := v.Items[0]
			if tc.reasons == "" {
				if it.Classification != Supported || it.Severity != Info || it.Code != "" || it.Message != flowRunsMessage {
					t.Fatalf("%+v", it)
				}
				return
			}
			if it.Code != "flow-inactive" || it.Severity != Blocker || it.Classification != StoredNotEnforced || it.Message != Codes["flow-inactive"]+tc.reasons {
				t.Fatalf("%+v\nwant %q", it, Codes["flow-inactive"]+tc.reasons)
			}
		})
	}
	// An inactive process is only stored.
	draft := strings.Replace(dryProcess("Workflow", good), "Active", "Draft", 1)
	if v := flowCheck(t, "P", draft, map[string][]byte{"flows/P.flow": []byte(draft)}); v.Items[0].Code != "flow-stored" || v.Items[0].Message != Codes["flow-stored"] {
		t.Fatalf("%+v", v.Items)
	}
}
