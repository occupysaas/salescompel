package platform

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

const afterLabel = "Opportunity follow-up"

const afterPrefix = "We can't save this record because the “" + afterLabel + "” process failed. Give your Salesforce admin these details. "

// installAfterSaveFlow activates an after-save flow whose start connects to
// the element named Step.
func installAfterSaveFlow(t *testing.T, f readFixture, object, nodes string) {
	t.Helper()
	xml := "<Flow><label>" + afterLabel + "</label><processType>AutoLaunchedFlow</processType><start><triggerType>RecordAfterSave</triggerType><recordTriggerType>CreateAndUpdate</recordTriggerType><object>" + object + "</object><connector><targetReference>Step</targetReference></connector></start>" + nodes + "</Flow>"
	activateWriteFlow(t, f, "AfterWrite", xml)
}

func activateWriteFlow(t *testing.T, f readFixture, name, xml string) {
	t.Helper()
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

// relatedTask creates a Task on the triggering record, named after it.
func relatedTask(next string) string {
	connector := ""
	if next != "" {
		connector = "<connector><targetReference>" + next + "</targetReference></connector>"
	}
	return "<recordCreates><name>Step</name>" + connector + "<object>Task</object>" +
		"<inputAssignments><field>Subject</field><value><elementReference>$Record.Name</elementReference></value></inputAssignments>" +
		"<inputAssignments><field>WhatId</field><value><elementReference>$Record.Id</elementReference></value></inputAssignments></recordCreates>"
}

// markAccount marks the Opportunity's Account after the Task is created.
const markAccount = "<recordUpdates><name>MarkAccount</name><object>Account</object>" +
	"<filters><field>Id</field><operator>EqualTo</operator><value><elementReference>$Record.AccountId</elementReference></value></filters>" +
	"<inputAssignments><field>Description</field><value><stringValue>followed up</stringValue></value></inputAssignments></recordUpdates>"

func installFollowUp(t *testing.T, f readFixture) {
	t.Helper()
	f.do("PATCH", "sobjects/Account/"+f.account, `{"Description":"untouched"}`, false)
	installAfterSaveFlow(t, f, "Opportunity", relatedTask("MarkAccount")+markAccount)
}

func (f readFixture) oppBody(name string) string {
	return `{"Name":"` + name + `","StageName":"Prospecting","CloseDate":"2027-01-01","AccountId":"` + f.account + `"}`
}

func (f readFixture) oppRow(name string) map[string]any {
	return map[string]any{"attributes": map[string]string{"type": "Opportunity"}, "Name": name, "StageName": "Prospecting", "CloseDate": "2027-01-01", "AccountId": f.account}
}

// wantRelatedTasks checks the Subjects of the Tasks on one record.
func wantRelatedTasks(t *testing.T, f readFixture, id string, subjects ...string) {
	t.Helper()
	var got []string
	for _, r := range f.rows("SELECT Subject FROM Task WHERE WhatId = '" + id + "' ORDER BY Subject") {
		got = append(got, fmt.Sprint(r.(map[string]any)["Subject"]))
	}
	if strings.Join(got, "|") != strings.Join(subjects, "|") || len(got) != len(subjects) {
		t.Fatalf("tasks on %s = %q, want %q", id, got, subjects)
	}
}

func wantFollowedUp(t *testing.T, f readFixture) {
	t.Helper()
	if got := f.one("SELECT Description FROM Account WHERE Id = '"+f.account+"'", "Description"); got != "followed up" {
		t.Fatalf("account description = %q", got)
	}
}

// statementsUsed reads the unit's DML statement count without consuming any.
func statementsUsed(a *records.Automation) int {
	// 150 is maxDMLStatements in the records package.
	for k := 150; k >= 0; k-- {
		if a.Reserve(0, k, 0) == nil {
			return 150 - k
		}
	}
	return -1
}

// observeAfterCharges samples the DML statements used on each Opportunity
// save just before (processes) and just after (entitlement rules) the
// after-save flows.
func observeAfterCharges(t *testing.T) (before, after *[]int) {
	t.Helper()
	t.Cleanup(records.ObserveStagesForTest(nil))
	before, after = new([]int), new([]int)
	records.RegisterSlot(records.StageProcesses, "Opportunity", func(_ context.Context, a *records.Automation, _ records.SlotRow) error {
		*before = append(*before, statementsUsed(a))
		return nil
	})
	records.RegisterSlot(records.StageEntitlementRules, "Opportunity", func(_ context.Context, a *records.Automation, _ records.SlotRow) error {
		*after = append(*after, statementsUsed(a))
		return nil
	})
	return before, after
}

// wantCharged checks that every save ends its after-save flows with exactly
// elements statements more than its chunk started with.
func wantCharged(t *testing.T, before, after []int, saves, elements int) {
	t.Helper()
	if len(before) != saves || len(after) != saves {
		t.Fatalf("observed %d/%d saves, want %d", len(before), len(after), saves)
	}
	base := before[0]
	for i := range saves {
		if (before[i] != base && before[i] != base+elements) || after[i] != base+elements {
			t.Fatalf("save %d: statements %d before, %d after the flows; chunk base %d, want +%d", i, before[i], after[i], base, elements)
		}
	}
}

func TestAfterSaveRest(t *testing.T) {
	f := newReadFixture(t)
	installFollowUp(t, f)
	before, after := observeAfterCharges(t)
	id := f.created("Opportunity", f.oppBody("P69 rest"))
	wantRelatedTasks(t, f, id, "P69 rest")
	wantFollowedUp(t, f)
	f.do("PATCH", "sobjects/Account/"+f.account, `{"Description":"untouched"}`, false)
	code, out := f.do("PATCH", "sobjects/Opportunity/"+id, `{"Name":"P69 renamed"}`, false)
	if code != 204 {
		t.Fatal(code, out)
	}
	wantRelatedTasks(t, f, id, "P69 renamed", "P69 rest")
	wantFollowedUp(t, f)
	wantCharged(t, *before, *after, 2, 2)
}

func TestAfterSaveCollections(t *testing.T) {
	f := newReadFixture(t)
	installFollowUp(t, f)
	before, after := observeAfterCharges(t)
	names := []string{"P69 a", "P69 b", "P69 c"}
	var rows []map[string]any
	for _, name := range names {
		rows = append(rows, f.oppRow(name))
	}
	for i, item := range collectionRows(t, f, "POST", rows) {
		row := item.(map[string]any)
		if row["success"] != true {
			t.Fatal(i, row)
		}
		wantRelatedTasks(t, f, row["id"].(string), names[i])
	}
	wantFollowedUp(t, f)
	wantCharged(t, *before, *after, 3, 2)
}

func TestAfterSaveComposite(t *testing.T) {
	f := newReadFixture(t)
	installFollowUp(t, f)
	before, after := observeAfterCharges(t)
	sub := `{"referenceId":"first","method":"POST","url":"/services/data/v65.0/sobjects/Opportunity","body":` + f.oppBody("P69 first") + `}`
	second := strings.ReplaceAll(sub, "first", "second")
	code, out := f.do("POST", "composite", `{"allOrNone":true,"compositeRequest":[`+sub+","+second+"]}", false)
	if code != 200 {
		t.Fatal(code, out)
	}
	responses := out.(map[string]any)["compositeResponse"].([]any)
	if len(responses) != 2 {
		t.Fatal(responses)
	}
	for i, result := range responses {
		row := result.(map[string]any)
		if row["httpStatusCode"] != float64(201) {
			t.Fatal(row)
		}
		wantRelatedTasks(t, f, row["body"].(map[string]any)["id"].(string), []string{"P69 first", "P69 second"}[i])
	}
	wantFollowedUp(t, f)
	// The subrequests share the request's limits, and each subrequest is its
	// own chunk that charges each element once.
	if len(*after) != 2 || (*before)[1] != (*after)[0] || (*after)[0] != (*before)[0]+2 || (*after)[1] != (*before)[1]+2 {
		t.Fatal(*before, *after)
	}
}

func TestAfterSaveBulk(t *testing.T) {
	f := newReadFixture(t)
	installFollowUp(t, f)
	before, after := observeAfterCharges(t)
	var csv strings.Builder
	csv.WriteString("Name,StageName,CloseDate,AccountId\n")
	for i := range 400 {
		fmt.Fprintf(&csv, "P69 %03d,Prospecting,2027-01-01,%s\n", i, f.account)
	}
	id := f.closedIngest(`{"object":"Opportunity","operation":"insert"}`, csv.String())
	f.runBulkJob(id)
	job := f.bulkMap(f.bulkJSON("GET", "jobs/ingest/"+id, ""), 200)
	if job["state"] != "JobComplete" || job["numberRecordsProcessed"] != float64(400) || job["numberRecordsFailed"] != float64(0) {
		t.Fatal(job)
	}
	// Two chunks of 200; each charges each element once.
	wantCharged(t, *before, *after, 400, 2)
	if n := len(f.rows("SELECT Id FROM Task WHERE Subject LIKE 'P69 %'")); n != 400 {
		t.Fatalf("tasks = %d", n)
	}
	wantFollowedUp(t, f)
}

func TestAfterSaveCreateChargedOnce(t *testing.T) {
	f := newReadFixture(t)
	installAfterSaveFlow(t, f, "Opportunity", relatedTask(""))
	before, after := observeAfterCharges(t)
	var rows []map[string]any
	for i := range 200 {
		rows = append(rows, f.oppRow(fmt.Sprintf("P69 %03d", i)))
	}
	for i, item := range collectionRows(t, f, "POST", rows) {
		if item.(map[string]any)["success"] != true {
			t.Fatal(i, item)
		}
	}
	wantCharged(t, *before, *after, 200, 1)
	if n := len(f.rows("SELECT Id FROM Task WHERE Subject LIKE 'P69 %'")); n != 200 {
		t.Fatalf("tasks = %d", n)
	}
}

func TestPartialSuccessNoDuplicateRelated(t *testing.T) {
	f := newReadFixture(t)
	// The Contact takes its LastName from the Opportunity's Description, so the
	// flow faults only for the row without one.
	contact := "<recordCreates><name>AddContact</name><object>Contact</object><inputAssignments><field>LastName</field><value><elementReference>$Record.Description</elementReference></value></inputAssignments></recordCreates>"
	installAfterSaveFlow(t, f, "Opportunity", relatedTask("AddContact")+contact)
	var rows []map[string]any
	for _, d := range []string{"first", "", "third"} {
		row := f.oppRow("P69 " + d)
		if d != "" {
			row["Description"] = d
		}
		rows = append(rows, row)
	}
	results := collectionRows(t, f, "POST", rows)
	for i, item := range results {
		row := item.(map[string]any)
		if i == 1 {
			want := []any{map[string]any{"statusCode": "REQUIRED_FIELD_MISSING", "message": afterPrefix + "CANNOT_EXECUTE_FLOW_TRIGGER: This error occurred when the flow tried to create records: REQUIRED_FIELD_MISSING: Required fields are missing: [LastName]. You can look up ExceptionCode values in the SOAP API Developer Guide.", "fields": []any{}}}
			if row["success"] != false || !reflect.DeepEqual(row["errors"], want) {
				t.Fatal(row)
			}
			continue
		}
		if row["success"] != true {
			t.Fatal(i, row)
		}
		wantRelatedTasks(t, f, row["id"].(string), rows[i]["Name"].(string))
	}
	if n := len(f.rows("SELECT Id FROM Task")); n != 2 {
		t.Fatalf("tasks = %d", n)
	}
	if n := len(f.rows("SELECT Id FROM Contact WHERE LastName IN ('first','third')")); n != 2 {
		t.Fatalf("contacts = %d", n)
	}
	if bad := f.rows("SELECT Id FROM Opportunity WHERE Name = 'P69 '"); len(bad) != 0 {
		t.Fatal(bad)
	}
}

func TestAfterSaveDataLoadRunsNoFlow(t *testing.T) {
	f := newLoadFixture(t, map[string]string{"Account.csv": "Id,Name,Description\n001000000000001AAA,P69 import,original\n"})
	nodes := "<recordCreates><name>Step</name><connector><targetReference>Mark</targetReference></connector><object>Task</object><inputAssignments><field>Subject</field><value><stringValue>P69 imported</stringValue></value></inputAssignments></recordCreates>" +
		"<recordUpdates><name>Mark</name><inputReference>$Record</inputReference><inputAssignments><field>Description</field><value><stringValue>changed</stringValue></value></inputAssignments></recordUpdates>"
	rest := readFixture{t: t, s: f.s, h: NewHandler(f.s, ""), tenant: f.p.Tenant, user: f.p.User, token: "token-" + f.p.Tenant}
	installAfterSaveFlow(t, rest, "Account", nodes)
	res, err := f.s.Load(f.ctx, f.opts())
	if err != nil || res.Exit != 0 {
		t.Fatal(res.Exit, err)
	}
	if n := f.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND name='P69 import' AND description='original'"); n != 1 {
		t.Fatalf("unchanged imports = %d", n)
	}
	if n := f.count("SELECT count(*) FROM public.tasks WHERE tenant_id=$1"); n != 0 {
		t.Fatalf("tasks = %d", n)
	}
	id := rest.created("Account", `{"Name":"P69 REST control","Description":"original"}`)
	if got := rest.one("SELECT Description FROM Account WHERE Id = '"+id+"'", "Description"); got != "changed" {
		t.Fatalf("REST account description = %q, want changed", got)
	}
}

func TestProcessWritePaths(t *testing.T) {
	f := newReadFixture(t)
	xml := `<Flow><label>Process write paths</label><processType>Workflow</processType><startElementReference>Step</startElementReference>
	<processMetadataValues><name>TriggerType</name><value><stringValue>onAllChanges</stringValue></value></processMetadataValues>
	<processMetadataValues><name>ObjectType</name><value><stringValue>Opportunity</stringValue></value></processMetadataValues>
	<processMetadataValues><name>ObjectVariable</name><value><elementReference>current</elementReference></value></processMetadataValues>
	<processMetadataValues><name>OldObjectVariable</name><value><elementReference>prior</elementReference></value></processMetadataValues>
	<variables><name>current</name><dataType>SObject</dataType><objectType>Opportunity</objectType></variables>
	<variables><name>prior</name><dataType>SObject</dataType><objectType>Opportunity</objectType></variables>` +
		strings.ReplaceAll(relatedTask(""), "$Record.", "current.") + "</Flow>"
	activateWriteFlow(t, f, "WritePaths", xml)
	want := map[string]string{}
	want[f.created("Opportunity", f.oppBody("P74 REST"))] = "P74 REST"
	sub := `{"referenceId":"first","method":"POST","url":"/services/data/v65.0/sobjects/Opportunity","body":` + f.oppBody("P74 Composite") + `}`
	code, out := f.do("POST", "composite", `{"allOrNone":true,"compositeRequest":[`+sub+"]}", false)
	if code != 200 {
		t.Fatal(code, out)
	}
	res := out.(map[string]any)["compositeResponse"].([]any)[0].(map[string]any)
	if res["httpStatusCode"] != float64(201) {
		t.Fatal(res)
	}
	want[res["body"].(map[string]any)["id"].(string)] = "P74 Composite"
	var rows []map[string]any
	for i := range 200 {
		rows = append(rows, f.oppRow(fmt.Sprintf("P74 Collection %03d", i)))
	}
	results := collectionRows(t, f, "POST", rows)
	if len(results) != len(rows) {
		t.Fatal(len(results))
	}
	for i, result := range results {
		row := result.(map[string]any)
		if row["success"] != true {
			t.Fatal(i, row)
		}
		want[row["id"].(string)] = rows[i]["Name"].(string)
	}
	id := f.closedIngest(`{"object":"Opportunity","operation":"insert"}`, "Name,StageName,CloseDate\nP74 Bulk,Prospecting,2027-01-01\n")
	f.runBulkJob(id)
	job := f.bulkMap(f.bulkJSON("GET", "jobs/ingest/"+id, ""), 200)
	if job["state"] != "JobComplete" || job["numberRecordsProcessed"] != float64(1) || job["numberRecordsFailed"] != float64(0) {
		t.Fatal(job)
	}
	want[f.one("SELECT Id FROM Opportunity WHERE Name = 'P74 Bulk'", "Id")] = "P74 Bulk"
	for _, result := range f.rows("SELECT Subject,WhatId FROM Task WHERE Subject LIKE 'P74 %'") {
		row := result.(map[string]any)
		id := row["WhatId"].(string)
		if want[id] != row["Subject"] {
			t.Fatalf("unexpected or duplicate task: %v", row)
		}
		delete(want, id)
	}
	if len(want) != 0 {
		t.Fatalf("missing tasks on %d records", len(want))
	}
}
