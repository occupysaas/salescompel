package run

import (
	"errors"
	"testing"

	"salescompel/internal/flow"
	"salescompel/internal/records"
)

func launchStep(child, param, ref string) string {
	input := ""
	if param != "" {
		input = "<inputParameters><name>" + param + "</name><value><elementReference>" + ref + "</elementReference></value></inputParameters>"
	}
	return "<actionCalls><name>Step</name><actionType>flow</actionType><actionName>" + child + "</actionName>" + input + "</actionCalls>"
}

func invocable(body string) string {
	return "<Flow><label>Inner process</label><processType>InvocableProcess</processType><startElementReference>Step</startElementReference>" + body + "</Flow>"
}

func TestLaunchRuns(t *testing.T) {
	f := afterProbe(t)
	const row = "<variables><name>SObject</name><dataType>SObject</dataType><objectType>Account</objectType><isInput>true</isInput></variables>"
	const id = "<variables><name>SObjectId</name><dataType>String</dataType><isInput>true</isInput></variables>"
	lookup := "<recordLookups><name>Step</name><object>Account</object><filters><field>Id</field><operator>EqualTo</operator><value><elementReference>SObjectId</elementReference></value></filters><getFirstRecordOnly>true</getFirstRecordOnly><outputReference>SObject</outputReference>" + processConnector("Log") + "</recordLookups>"
	activateBefore(t, f, "LogAccount", invocable(id+row+lookup+processSubject("Log", "SObject.Name")))
	activateBefore(t, f, "LogById", processXML("Account", "onAllChanges", launchStep("LogAccount", "SObjectId", "current.Id"), true))
	update := "<recordUpdates><name>Step</name><object>Account</object><filters><field>Id</field><operator>EqualTo</operator><value><elementReference>SObject.Id</elementReference></value></filters><inputAssignments><field>Name</field><value><stringValue>saved by child</stringValue></value></inputAssignments></recordUpdates>"
	activateBefore(t, f, "UpdateFlow", "<Flow><processType>AutoLaunchedFlow</processType><start>"+processConnector("Step")+"</start>"+row+update+"</Flow>")
	activateBefore(t, f, "UpdateByRecord", processXML("Account", "onAllChanges", launchStep("UpdateFlow", "SObject", "current"), true))
	_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "original"})
	check(t, err)
	f.names(map[string]int{"saved by child": 1})
	wantTasks(t, f, "original", "saved by child", "saved by child", "saved by child", "saved by child", "saved by child")
}

func TestLaunchInactiveFailsForAdmin(t *testing.T) {
	f := afterProbe(t)
	activateBefore(t, f, "Child", invocable(createTask("Step", "should not run", "")))
	activateBefore(t, f, "Parent", processXML("Account", "onCreateOnly", launchStep("Child", "", ""), false))
	check(t, flow.Deactivate(t.Context(), f.db, "Child"))
	_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "fails"})
	var api *records.APIError
	if !errors.As(err, &api) || api.Code != "CANNOT_EXECUTE_FLOW_TRIGGER" || api.Message != flowPrefix("P74 Act")+"The flow Child has no active version." {
		t.Fatal(err)
	}
}

func TestLaunchErrorNamesOuterProcess(t *testing.T) {
	f := afterProbe(t)
	bad := "<recordCreates><name>Step</name><object>Contact</object><inputAssignments><field>FirstName</field><value><stringValue>bad</stringValue></value></inputAssignments></recordCreates>"
	activateBefore(t, f, "Inner", invocable(bad))
	activateBefore(t, f, "Middle", invocable(launchStep("Inner", "", "")))
	activateBefore(t, f, "Outer", processXML("Account", "onCreateOnly", launchStep("Middle", "", ""), false))
	_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "fails"})
	var api *records.APIError
	if !errors.As(err, &api) || api.Status != 400 || api.Code != "CANNOT_EXECUTE_FLOW_TRIGGER" || api.Message != flowPrefix("P74 Act")+missingLastName || api.Fields == nil || len(api.Fields) != 0 {
		t.Fatal(err)
	}
}
