package platform

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
)

const deleteLabel = "Opportunity clean-up"

// installDeleteFlow activates a before-delete flow whose start connects to
// the element named Step. start holds extra start children, such as filters.
func installDeleteFlow(t *testing.T, f readFixture, name, object, start, nodes string) {
	t.Helper()
	xml := "<Flow><label>" + deleteLabel + "</label><processType>AutoLaunchedFlow</processType><start><triggerType>RecordBeforeDelete</triggerType><recordTriggerType>Delete</recordTriggerType><object>" + object + "</object>" + start +
		"<connector><targetReference>Step</targetReference></connector></start>" + nodes + "</Flow>"
	ctx := t.Context()
	err := metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
		n, _, err := flow.AddVersion(ctx, tx, name, []byte(xml), f.user)
		if err != nil {
			return err
		}
		report, err := flow.Activate(ctx, tx, name, n)
		if err == nil && !report.Supported {
			return fmt.Errorf("activation: %+v", report.Reasons)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// logDeletion creates a Task named after the record being deleted.
func logDeletion(next string) string {
	connector := ""
	if next != "" {
		connector = "<connector><targetReference>" + next + "</targetReference></connector>"
	}
	return "<recordCreates><name>Step</name>" + connector + "<object>Task</object>" +
		"<inputAssignments><field>Subject</field><value><elementReference>$Record.Name</elementReference></value></inputAssignments></recordCreates>"
}

func deletionLogs(f readFixture, like string) int {
	return len(f.rows("SELECT Id FROM Task WHERE Subject LIKE '" + like + "'"))
}

func (f readFixture) stored(object, id string) bool {
	return len(f.rows("SELECT Id FROM "+object+" WHERE Id = '"+id+"'")) == 1
}

// A REST delete runs the flow before the record goes: the flow reads the
// record and writes to other records through the save pipeline.
func TestBeforeDeleteRest(t *testing.T) {
	f := newReadFixture(t)
	f.do("PATCH", "sobjects/Account/"+f.account, `{"Description":"untouched"}`, false)
	installDeleteFlow(t, f, "DeleteLog", "Opportunity", "", logDeletion("MarkAccount")+markAccount)
	id := f.created("Opportunity", f.oppBody("P87 rest"))
	if deletionLogs(f, "P87 %") != 0 {
		t.Fatal("the flow ran on create")
	}
	if code, out := f.do("PATCH", "sobjects/Opportunity/"+id, `{"Name":"P87 renamed"}`, false); code != 204 || deletionLogs(f, "P87 %") != 0 {
		t.Fatal(code, out)
	}
	if code, out := f.do("DELETE", "sobjects/Opportunity/"+id, "", false); code != 204 {
		t.Fatal(code, out)
	}
	if f.stored("Opportunity", id) || deletionLogs(f, "P87 renamed") != 1 {
		t.Fatal("deleted:", !f.stored("Opportunity", id), "logs:", deletionLogs(f, "P87 %"))
	}
	wantFollowedUp(t, f)
}

// Entry conditions choose the deletes the flow runs for, and two flows run
// in trigger order.
func TestBeforeDeleteEntryAndOrder(t *testing.T) {
	f := newReadFixture(t)
	won := "<filters><field>StageName</field><operator>EqualTo</operator><value><stringValue>Closed Won</stringValue></value></filters>"
	describe := func(text string) string {
		return "<recordUpdates><name>Step</name><object>Account</object>" +
			"<filters><field>Id</field><operator>EqualTo</operator><value><elementReference>$Record.AccountId</elementReference></value></filters>" +
			"<inputAssignments><field>Description</field><value><stringValue>" + text + "</stringValue></value></inputAssignments></recordUpdates>"
	}
	installDeleteFlow(t, f, "Second", "Opportunity", won, "<triggerOrder>20</triggerOrder>"+describe("second"))
	installDeleteFlow(t, f, "First", "Opportunity", won, "<triggerOrder>10</triggerOrder>"+describe("first"))
	description := func() string {
		return f.one("SELECT Description FROM Account WHERE Id = '"+f.account+"'", "Description")
	}
	f.do("PATCH", "sobjects/Account/"+f.account, `{"Description":"untouched"}`, false)
	open := f.created("Opportunity", f.oppBody("P87 open"))
	if code, out := f.do("DELETE", "sobjects/Opportunity/"+open, "", false); code != 204 || description() != "untouched" {
		t.Fatal(code, out, description())
	}
	closed := f.created("Opportunity", strings.Replace(f.oppBody("P87 won"), "Prospecting", "Closed Won", 1))
	if code, out := f.do("DELETE", "sobjects/Opportunity/"+closed, "", false); code != 204 || description() != "second" {
		t.Fatal(code, out, description())
	}
}

// A flow that fails blocks the delete and takes back what it wrote; the
// failure is logged as a before-delete failure.
func TestBeforeDeleteFaultBlocks(t *testing.T) {
	f := newReadFixture(t)
	noLastName := "<recordCreates><name>Bad</name><object>Contact</object>" +
		"<inputAssignments><field>FirstName</field><value><stringValue>nobody</stringValue></value></inputAssignments></recordCreates>"
	installDeleteFlow(t, f, "DeleteLog", "Opportunity", "", logDeletion("Bad")+noLastName)
	id := f.created("Opportunity", f.oppBody("P87 kept"))
	code, out := f.do("DELETE", "sobjects/Opportunity/"+id, "", false)
	errs, _ := out.([]any)
	if code != 400 || len(errs) != 1 {
		t.Fatal(code, out)
	}
	e := errs[0].(map[string]any)
	prefix := "We can't save this record because the “" + deleteLabel + "” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: "
	if e["errorCode"] != "REQUIRED_FIELD_MISSING" || !strings.HasPrefix(fmt.Sprint(e["message"]), prefix) {
		t.Fatal(e)
	}
	if !f.stored("Opportunity", id) || deletionLogs(f, "P87 kept") != 0 {
		t.Fatal("stored:", f.stored("Opportunity", id), "logs:", deletionLogs(f, "P87 kept"))
	}
	code, list := f.do("GET", flowFailuresPath, "", false)
	entries, _ := list.(map[string]any)["items"].([]any)
	if code != 200 || len(entries) != 1 {
		t.Fatal(code, list)
	}
	if entry := entries[0].(map[string]any); entry["source"] != "before-delete" || entry["recordId"] != id || entry["element"] != "Bad" {
		t.Fatal(entry)
	}
}

// A flow can't delete the record it runs for.
func TestBeforeDeleteSelfDelete(t *testing.T) {
	f := newReadFixture(t)
	installDeleteFlow(t, f, "Again", "Opportunity", "", "<recordDeletes><name>Step</name><inputReference>$Record</inputReference></recordDeletes>")
	id := f.created("Opportunity", f.oppBody("P87 self"))
	code, out := f.do("DELETE", "sobjects/Opportunity/"+id, "", false)
	errs, _ := out.([]any)
	if code != 400 || len(errs) != 1 || errs[0].(map[string]any)["errorCode"] != "SELF_REFERENCE_FROM_TRIGGER" || !f.stored("Opportunity", id) {
		t.Fatal(code, out)
	} // The short form of the ID names the same record: the flows run once.
	code, out = f.do("DELETE", "sobjects/Opportunity/"+id[:15], "", false)
	if errs, _ = out.([]any); code != 400 || len(errs) != 1 || errs[0].(map[string]any)["errorCode"] != "SELF_REFERENCE_FROM_TRIGGER" || strings.Count(fmt.Sprint(errs[0].(map[string]any)["message"]), "process failed") != 1 {
		t.Fatal(code, out)
	}
	// An ID that names no record is answered as without a flow.
	without, _ := f.do("DELETE", "sobjects/Contact/not-an-id", "", false)
	if code, out = f.do("DELETE", "sobjects/Opportunity/not-an-id", "", false); code != without || code >= 500 {
		t.Fatal(code, without, out)
	}
	if code, out = f.do("DELETE", "sobjects/Opportunity/"+f.account, "", false); code != 404 {
		t.Fatal(code, out)
	}
}

// A delete that another flow's Delete Records element issues runs the flows
// too, and an Update Records on $Record saves the record before it goes.
func TestBeforeDeleteFromFlowAndSelfUpdate(t *testing.T) {
	f := newReadFixture(t)
	rename := "<recordUpdates><name>Step</name><connector><targetReference>Log</targetReference></connector><inputReference>$Record</inputReference>" +
		"<inputAssignments><field>Description</field><value><stringValue>P87 last words</stringValue></value></inputAssignments></recordUpdates>"
	relog := "<recordLookups><name>Log</name><connector><targetReference>Write</targetReference></connector><object>Opportunity</object><filters><field>Id</field><operator>EqualTo</operator><value><elementReference>$Record.Id</elementReference></value></filters><getFirstRecordOnly>true</getFirstRecordOnly><storeOutputAutomatically>true</storeOutputAutomatically></recordLookups>" +
		"<recordCreates><name>Write</name><object>Task</object><inputAssignments><field>Subject</field><value><elementReference>Log.Description</elementReference></value></inputAssignments></recordCreates>"
	installDeleteFlow(t, f, "DeleteLog", "Opportunity", "", rename+relog)
	// Deleting the Account's contact deletes the Opportunity named like it.
	sweep := "<recordDeletes><name>Step</name><object>Opportunity</object><filters><field>Name</field><operator>EqualTo</operator><value><elementReference>$Record.LastName</elementReference></value></filters></recordDeletes>"
	installDeleteFlow(t, f, "Sweep", "Contact", "", sweep)
	opp := f.created("Opportunity", f.oppBody("P87 swept"))
	contact := f.created("Contact", `{"LastName":"P87 swept"}`)
	if code, out := f.do("DELETE", "sobjects/Contact/"+contact, "", false); code != 204 {
		t.Fatal(code, out)
	}
	if f.stored("Opportunity", opp) || deletionLogs(f, "P87 last words") != 1 {
		t.Fatal("stored:", f.stored("Opportunity", opp), "logs:", deletionLogs(f, "P87 last words"))
	}
}

// Collections, Composite and both Bulk delete operations run the flow once
// for every record.
func TestBeforeDeleteOtherPaths(t *testing.T) {
	f := newReadFixture(t)
	installDeleteFlow(t, f, "DeleteLog", "Opportunity", "", logDeletion(""))
	make := func(prefix string, n int) []string {
		var ids []string
		for i := range n {
			ids = append(ids, f.created("Opportunity", f.oppBody(fmt.Sprintf("%s %d", prefix, i))))
		}
		return ids
	}
	ids := make("P87 coll", 3)
	if code, out := f.do("DELETE", "composite/sobjects?ids="+strings.Join(ids, ","), "", false); code != 200 || deletionLogs(f, "P87 coll %") != 3 {
		t.Fatal(code, out, deletionLogs(f, "P87 coll %"))
	}
	ids = make("P87 comp", 2)
	body := `{"allOrNone":true,"compositeRequest":[{"method":"DELETE","url":"/services/data/v65.0/sobjects/Opportunity/` + ids[0] + `","referenceId":"a"},{"method":"DELETE","url":"/services/data/v65.0/sobjects/Opportunity/` + ids[1] + `","referenceId":"b"}]}`
	if code, out := f.do("POST", "composite", body, false); code != 200 || deletionLogs(f, "P87 comp %") != 2 {
		t.Fatal(code, out, deletionLogs(f, "P87 comp %"))
	}
	for _, operation := range []string{"delete", "hardDelete"} {
		ids = make("P87 "+operation, 3)
		job := f.closedIngest(`{"object":"Opportunity","operation":"`+operation+`"}`, "Id\n"+strings.Join(ids, "\n")+"\n")
		f.runBulkJob(job)
		state := f.bulkMap(f.bulkJSON("GET", "jobs/ingest/"+job, ""), 200)
		if state["state"] != "JobComplete" || state["numberRecordsFailed"] != float64(0) || deletionLogs(f, "P87 "+operation+" %") != 3 {
			t.Fatal(operation, state, deletionLogs(f, "P87 "+operation+" %"))
		}
	}
}

// Records deleted with their parent don't run their own delete flows (D87-05).
func TestBeforeDeleteCascadeRunsParentOnly(t *testing.T) {
	f := newReadFixture(t)
	installDeleteFlow(t, f, "DeleteLog", "Opportunity", "", logDeletion(""))
	installDeleteFlow(t, f, "AccountLog", "Account", "", logDeletion(""))
	account := f.created("Account", `{"Name":"P87 parent"}`)
	child := f.created("Opportunity", strings.Replace(f.oppBody("P87 child"), f.account, account, 1))
	if code, out := f.do("DELETE", "sobjects/Account/"+account, "", false); code != 204 {
		t.Fatal(code, out)
	}
	if f.stored("Opportunity", child) || deletionLogs(f, "P87 parent") != 1 || deletionLogs(f, "P87 child") != 0 {
		t.Fatal("child stored:", f.stored("Opportunity", child), deletionLogs(f, "P87 parent"), deletionLogs(f, "P87 child"))
	}
}

// A flow can't take the record it runs for with it by deleting its parent.
func TestBeforeDeleteParentCascade(t *testing.T) {
	f := newReadFixture(t)
	installDeleteFlow(t, f, "Parent", "Opportunity", "", "<recordDeletes><name>Step</name><object>Account</object>"+
		"<filters><field>Id</field><operator>EqualTo</operator><value><elementReference>$Record.AccountId</elementReference></value></filters></recordDeletes>")
	id := f.created("Opportunity", f.oppBody("P87 parent"))
	code, out := f.do("DELETE", "sobjects/Opportunity/"+id, "", false)
	errs, _ := out.([]any)
	if code != 400 || len(errs) != 1 || errs[0].(map[string]any)["errorCode"] != "SELF_REFERENCE_FROM_TRIGGER" || !f.stored("Opportunity", id) {
		t.Fatal(code, out)
	}
}
