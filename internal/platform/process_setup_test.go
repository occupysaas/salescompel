package platform

import (
	"strings"
	"testing"
	"time"

	"salescompel/internal/dryrun"
)

// A parked action has no due time. It comes after the dated ones, so that
// actions which can't run never hide those that will.
func TestScheduledListParkedItem(t *testing.T) {
	requireScheduledDB(t)
	f := newWriteFixture(t)
	x, _ := deployFlowVersions(t, f.readFixture, "X", "one")
	due := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	add := func(n int, state string) string {
		id := addScheduledItem(t, f.readFixture, x, n, "process", "pending", due.Add(time.Duration(n)*time.Hour), 0, "")
		f.sqlAs("UPDATE sc_flow.scheduled_items SET state=$3,pending_slot=id WHERE tenant_id=$1 AND id=$2", f.tenant, id, state)
		return id
	}
	failed, sooner, later, parked, parkedToo := add(1, "failed"), add(2, "pending"), add(3, "running"), add(4, "pending"), add(5, "pending")
	f.sqlAs("UPDATE sc_flow.scheduled_items SET due_at=NULL WHERE tenant_id=$1 AND id IN ($2,$3)", f.tenant, parked, parkedToo)
	list := func() []any {
		t.Helper()
		return flowRequest(t, f.readFixture, "GET", "/X/scheduled", 200).(map[string]any)["items"].([]any)
	}
	var got []string
	for _, it := range list() {
		got = append(got, it.(map[string]any)["id"].(string))
	}
	if want := []string{failed, later, sooner, parkedToo, parked}; strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("order %v, want %v", got, want)
	}
	last := list()[4].(map[string]any)
	if v, ok := last["dueAt"]; !ok || v != nil || last["kind"] != "process" || last["state"] != "pending" {
		t.Fatalf("parked item %v", last)
	}
	if v := list()[1].(map[string]any)["dueAt"]; v != "2030-01-02T06:04:05Z" {
		t.Fatal(v)
	}
	// 200 more parked ones fill the list but leave the dated ones in it.
	f.sqlAs(`INSERT INTO sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,pending_slot)
 SELECT $1,'0Sd'||lpad(g::text,15,'0'),'process',$2,'v','Later','006000000000001AAA',$3,g::text FROM generate_series(1,200) g`, f.tenant, x, f.user)
	if items := list(); len(items) != 200 || items[2].(map[string]any)["id"] != sooner || items[3].(map[string]any)["dueAt"] != nil {
		t.Fatalf("%d items, third %v", len(items), items[2])
	}
	if code, body := f.do("DELETE", flowsPath+"/X/scheduled/"+parked, "", false); code != 204 || scheduledItemCount(t, f.readFixture, parked) != 0 {
		t.Fatal(code, body)
	}
}

// A process's failed run is logged under the process and the element that failed.
func TestProcessFailureInLog(t *testing.T) {
	f := newReadFixture(t)
	meta := func(name, kind, val string) string {
		return "<processMetadataValues><name>" + name + "</name><value><" + kind + ">" + val + "</" + kind + "></value></processMetadataValues>"
	}
	record := func(name string) string {
		return "<variables><name>" + name + "</name><dataType>SObject</dataType><objectType>Opportunity</objectType></variables>"
	}
	activateWriteFlow(t, f, "Deal_Process", "<Flow><label>Deal process</label><processType>Workflow</processType><startElementReference>Add_Contact</startElementReference>"+
		meta("ObjectType", "stringValue", "Opportunity")+meta("TriggerType", "stringValue", "onAllChanges")+meta("ObjectVariable", "elementReference", "current")+meta("OldObjectVariable", "elementReference", "prior")+record("current")+record("prior")+
		"<recordCreates><name>Add_Contact</name><object>Contact</object><inputAssignments><field>FirstName</field><value><stringValue>x</stringValue></value></inputAssignments></recordCreates></Flow>")
	code, out := f.do("POST", "sobjects/Opportunity", f.oppBody("refused"), false)
	wantFailure(t, "save", code, out, 400, "CANNOT_EXECUTE_FLOW_TRIGGER")
	code, out = f.do("GET", flowFailuresPath+"?flow=deal_process", "", false)
	if code != 200 {
		t.Fatal(code, out)
	}
	items := out.(map[string]any)["items"].([]any)
	if len(items) != 1 {
		t.Fatal(items)
	}
	it := items[0].(map[string]any)
	for k, want := range map[string]any{"flow": "Deal_Process", "version": float64(1), "source": "after-save", "element": "Add_Contact", "elementKind": "recordCreates", "code": "REQUIRED_FIELD_MISSING", "runAs": f.user} {
		if it[k] != want {
			t.Errorf("%s: %v, want %v", k, it[k], want)
		}
	}
}

// The whole dry run, with the runtime's own registrations and the tenant's catalog.
func TestDryRunProcessFiles(t *testing.T) {
	s := testStore(t)
	p := dryTenant(t, s)
	file := func(body string) string {
		return "<Flow><status>Active</status><processType>InvocableProcess</processType><startElementReference>First</startElementReference>" + body + "</Flow>"
	}
	update := func(field string) string {
		return "<recordUpdates><name>First</name><object>Account</object><filters><field>Name</field><operator>EqualTo</operator><value><stringValue>x</stringValue></value></filters><inputAssignments><field>" + field + "</field><value><stringValue>x</stringValue></value></inputAssignments></recordUpdates>"
	}
	rep := dryRunFlowFiles(t, s, p, map[string]string{
		"flows/Runs.flow":  file(update("Description")),
		"flows/Field.flow": file(update("Nowhere__c")),
		"flows/Alert.flow": file("<actionCalls><name>First</name><actionName>Account.Mail</actionName><actionType>emailAlert</actionType></actionCalls>"),
	})
	want := map[string]string{"Runs": "", "Field": "Nowhere__c", "Alert": "Email alerts require email templates"}
	for _, it := range rep.Items {
		reason, ok := want[it.Name]
		if !ok || it.Type != "Flow" {
			continue
		}
		delete(want, it.Name)
		if reason == "" && it.Classification != dryrun.Supported || reason != "" && (it.Code != "flow-inactive" || !strings.Contains(it.Message, "It can't run: ") || !strings.Contains(it.Message, reason)) {
			t.Errorf("%+v", it)
		}
	}
	if len(want) > 0 {
		t.Fatal("no items for", want)
	}
}
