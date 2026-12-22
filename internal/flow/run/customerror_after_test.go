package run

import (
	"fmt"
	"testing"

	"salescompel/internal/records"
)

func TestAfterSaveCustomError(t *testing.T) {
	f := afterProbe(t)
	installAfter(t, f, "Guard", "Account", "Create", "", "", createTask("Step", "Written", "Stop")+customElement("Stop", windowMessage("Stopped {!$Record.Name}")))
	err := saveInUnit(t, f, createIn("Account", map[string]any{"Name": "acme"}))
	// No flow prefix and no further messages: the element is the author's refusal.
	wantSaveError(t, err, &records.APIError{Status: 400, Code: "FIELD_CUSTOM_VALIDATION_EXCEPTION", Message: "Stopped acme", Fields: []string{}})
	customRows(t, f, "Account", 0)
	customRows(t, f, "Task", 0)
}

func TestAfterSaveCustomErrorRollsBack(t *testing.T) {
	f := afterProbe(t)
	installAfter(t, f, "First", "Account", "Create", "<triggerOrder>1</triggerOrder>", "", createTask("Step", "First", ""))
	installAfter(t, f, "Second", "Account", "Create", "<triggerOrder>2</triggerOrder>", "", customElement("Step", windowMessage("Second stops")))
	err := saveInUnit(t, f, createIn("Account", map[string]any{"Name": "acme"}))
	wantSaveError(t, err, &records.APIError{Status: 400, Code: "FIELD_CUSTOM_VALIDATION_EXCEPTION", Message: "Second stops", Fields: []string{}})
	// The earlier flow's Task goes with the record.
	customRows(t, f, "Account", 0)
	customRows(t, f, "Task", 0)
}

func TestCustomErrorFromFaultPath(t *testing.T) {
	f := afterProbe(t)
	body := "<recordCreates><name>Step</name><faultConnector><targetReference>Stop</targetReference></faultConnector><inputAssignments><field>FirstName</field><value><stringValue>No last name</stringValue></value></inputAssignments><object>Contact</object></recordCreates>" +
		customElement("Stop", windowMessage("{!$Flow.FaultMessage}"))
	installAfter(t, f, "Rescue", "Account", "Create", "", "", body)
	err := saveInUnit(t, f, createIn("Account", map[string]any{"Name": "acme"}))
	// The same text TestRunAfterSaveFaultConnector stores from a fault path.
	const want = "This error occurred when the flow tried to create records: REQUIRED_FIELD_MISSING: Required fields are missing: [LastName]. You can look up ExceptionCode values in the <a href='https://developer.salesforce.com/docs/atlas.en-us.api.meta/api/sforce_api_calls_concepts_core_data_objects.htm#'>SOAP API Developer Guide</a>."
	wantSaveError(t, err, &records.APIError{Status: 400, Code: "FIELD_CUSTOM_VALIDATION_EXCEPTION", Message: want, Fields: []string{}})
	customRows(t, f, "Contact", 0)
	customRows(t, f, "Account", 0)
}

func TestCustomErrorInRelatedSave(t *testing.T) {
	f := afterProbe(t)
	entry := "<filters><field>Description</field><operator>EqualTo</operator><value><stringValue>blocked</stringValue></value></filters>"
	customBefore(t, f, "Gate", entry, customElement("Step", windowMessage("Stop here")))
	installAfter(t, f, "Touch", "Contact", "Create", "", "",
		`<recordUpdates><name>Step</name><object>Account</object><filters><field>Id</field><operator>EqualTo</operator><value><elementReference>$Record.AccountId</elementReference></value></filters><inputAssignments><field>Description</field><value><stringValue>blocked</stringValue></value></inputAssignments></recordUpdates>`)
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "acct", "Description": "open"})
	check(t, err)
	err = saveInUnit(t, f, createIn("Contact", map[string]any{"LastName": "contact", "AccountId": id}))
	want := fmt.Sprintf(afterPrefix, "Touch") + "This error occurred when the flow tried to update records: FIELD_CUSTOM_VALIDATION_EXCEPTION: Stop here. You can look up ExceptionCode values in the SOAP API Developer Guide."
	wantSaveError(t, err, &records.APIError{Status: 400, Code: "FIELD_CUSTOM_VALIDATION_EXCEPTION", Message: want, Fields: []string{}})
	beforeValue(t, f, "open")
	customRows(t, f, "Contact", 0)
}

func TestCustomErrorNoScheduledWork(t *testing.T) {
	f := afterProbe(t)
	path := "<scheduledPaths><connector><targetReference>Later</targetReference></connector><pathType>AsyncAfterCommit</pathType></scheduledPaths>"
	installAfter(t, f, "Deferred", "Account", "Create", "", path, customElement("Step", windowMessage("No later work"))+createTask("Later", "Later", ""))
	err := saveInUnit(t, f, createIn("Account", map[string]any{"Name": "acme"}))
	wantSaveError(t, err, &records.APIError{Status: 400, Code: "FIELD_CUSTOM_VALIDATION_EXCEPTION", Message: "No later work", Fields: []string{}})
	var queued int
	check(t, f.db.QueryRow(t.Context(), "SELECT count(*) FROM sc_flow.scheduled_items WHERE tenant_id=$1", f.p.Tenant).Scan(&queued))
	if queued != 0 {
		t.Fatalf("scheduled items = %d, want 0", queued)
	}
	customRows(t, f, "Account", 0)
	customRows(t, f, "Task", 0)
}

// TestCustomErrorInProcessSave: a process whose action meets a Custom Error
// fails the outer save under its own code (D86-09), and everything rolls back.
func TestCustomErrorInProcessSave(t *testing.T) {
	f := afterProbe(t)
	entry := "<filters><field>Description</field><operator>EqualTo</operator><value><stringValue>blocked</stringValue></value></filters>"
	customBefore(t, f, "Gate", entry, customElement("Step", windowMessage("Stop here"), fieldMessage("Not this one", "Description")))
	create := `<recordCreates><name>Blocked</name><object>Account</object><inputAssignments><field>Name</field><value><stringValue>made</stringValue></value></inputAssignments><inputAssignments><field>Description</field><value><stringValue>blocked</stringValue></value></inputAssignments></recordCreates>`
	activateBefore(t, f, "Maker", processXML("Contact", "onAllChanges", processUpdate("Step", "Description", "<stringValue>touched</stringValue>", "Blocked")+create, false))
	err := saveInUnit(t, f, createIn("Contact", map[string]any{"LastName": "contact"}))
	want := flowPrefix("P74 Act") + "This error occurred when the flow tried to create records: FIELD_CUSTOM_VALIDATION_EXCEPTION: Stop here. You can look up ExceptionCode values in the SOAP API Developer Guide."
	wantSaveError(t, err, &records.APIError{Status: 400, Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: want, Fields: []string{}})
	customRows(t, f, "Account", 0)
	customRows(t, f, "Contact", 0)
}
