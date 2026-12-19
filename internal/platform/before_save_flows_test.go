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
	"salescompel/internal/validation"
)

func installSaveFlow(t *testing.T, f readFixture, object, entry, first, nodes string) {
	t.Helper()
	xml := "<Flow><label>Opportunity changes</label><processType>AutoLaunchedFlow</processType><start><triggerType>RecordBeforeSave</triggerType><recordTriggerType>CreateAndUpdate</recordTriggerType><object>" + object + "</object>" + entry + "<connector><targetReference>" + first + "</targetReference></connector></start>" + nodes + "</Flow>"
	ctx := t.Context()
	err := metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
		n, _, err := flow.AddVersion(ctx, tx, "BeforeWrite", []byte(xml), f.user)
		if err != nil {
			return err
		}
		report, err := flow.Activate(ctx, tx, "BeforeWrite", n)
		if err == nil && !report.Supported {
			return fmt.Errorf("activation: %+v", report.Reasons)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func saveAssignment(field, value string) string {
	return "<assignmentItems><assignToReference>$Record." + field + "</assignToReference><operator>Assign</operator><value><stringValue>" + value + "</stringValue></value></assignmentItems>"
}

func markSave(items string) string {
	return "<assignments><name>Mark</name>" + items + "</assignments>"
}

const wonFilter = "<filters><field>StageName</field><operator>EqualTo</operator><value><stringValue>Closed Won</stringValue></value></filters>"
const wonBody = `{"Name":"P68 sale","StageName":"Closed Won","CloseDate":"2027-01-01"}`

func installWonFlow(t *testing.T, f readFixture) {
	t.Helper()
	installSaveFlow(t, f, "Opportunity", wonFilter, "Mark", markSave(saveAssignment("Description", "won")+saveAssignment("LeadSource", "Web")))
}

func checkWon(t *testing.T, f readFixture, id string) {
	t.Helper()
	code, body := f.do("GET", "sobjects/Opportunity/"+id, "", false)
	row, _ := body.(map[string]any)
	if code != 200 || row["Description"] != "won" || row["LeadSource"] != "Web" {
		t.Fatalf("stored opportunity: %d %v", code, body)
	}
}

func TestBeforeSaveRest(t *testing.T) {
	f := newReadFixture(t)
	installWonFlow(t, f)
	checkWon(t, f, f.created("Opportunity", wonBody))
	id := f.created("Opportunity", strings.Replace(wonBody, "Closed Won", "Prospecting", 1))
	code, out := f.do("GET", "sobjects/Opportunity/"+id, "", false)
	row, ok := out.(map[string]any)
	if code != 200 || !ok || row["Description"] != nil || row["LeadSource"] != nil {
		t.Fatalf("opportunity before PATCH: %d %v", code, out)
	}
	code, out = f.do("PATCH", "sobjects/Opportunity/"+id, `{"StageName":"Closed Won"}`, false)
	if code != 204 {
		t.Fatal(code, out)
	}
	checkWon(t, f, id)
}

func TestBeforeSaveComposite(t *testing.T) {
	f := newReadFixture(t)
	installSaveFlow(t, f, "Opportunity", "", "Find", lookupNode)
	calls := observeLookupCharges(t, 100, 1, true)
	sub := `{"referenceId":"first","method":"POST","url":"/services/data/v65.0/sobjects/Opportunity","body":` + wonBody + `}`
	code, out := f.do("POST", "composite", `{"allOrNone":true,"compositeRequest":[`+sub+","+strings.Replace(sub, "first", "second", 1)+"]}", false)
	if code != 200 || *calls != 2 {
		t.Fatal(code, *calls, out)
	}
	responses := out.(map[string]any)["compositeResponse"].([]any)
	if len(responses) != 2 {
		t.Fatal(responses)
	}
	for _, result := range responses {
		row := result.(map[string]any)
		if row["httpStatusCode"] != float64(201) {
			t.Fatal(row)
		}
		id := row["body"].(map[string]any)["id"].(string)
		if got := f.one("SELECT Description FROM Opportunity WHERE Id = '"+id+"'", "Description"); got != "Read fixture" {
			t.Fatal(id, got)
		}
	}
}

func collectionRows(t *testing.T, f readFixture, method string, rows []map[string]any) []any {
	t.Helper()
	code, out := f.do(method, "composite/sobjects", probeJSON(t, map[string]any{"allOrNone": false, "records": rows}), false)
	results, ok := out.([]any)
	if code != 200 || !ok || len(results) != len(rows) {
		t.Fatalf("collection %s: %d %v", method, code, out)
	}
	return results
}

func TestBeforeSaveCollections(t *testing.T) {
	f := newReadFixture(t)
	// DATEVALUE reports a runtime evaluation fault only for the invalid input.
	nodes := `<formulas><name>AsDate</name><dataType>Date</dataType><expression>DATEVALUE({!$Record.Name})</expression></formulas>` + markSave(`<assignmentItems><assignToReference>$Record.CloseDate</assignToReference><operator>Assign</operator><value><elementReference>AsDate</elementReference></value></assignmentItems>`)
	installSaveFlow(t, f, "Opportunity", "", "Mark", nodes)
	var rows []map[string]any
	for _, name := range []string{"2027-01-02", "invalid", "2027-01-03"} {
		rows = append(rows, map[string]any{"attributes": map[string]string{"type": "Opportunity"}, "Name": name, "CloseDate": "2027-01-01", "StageName": "Prospecting"})
	}
	results := collectionRows(t, f, "POST", rows)
	for i, item := range results {
		row := item.(map[string]any)
		if i == 1 {
			want := []any{map[string]any{"statusCode": "CANNOT_EXECUTE_FLOW_TRIGGER", "message": "We can't save this record because the “Opportunity changes” process failed. Give your Salesforce admin these details. The formula could not be evaluated.", "fields": []any{}}}
			if row["success"] != false || !reflect.DeepEqual(row["errors"], want) {
				t.Fatal(row)
			}
		} else {
			if row["success"] != true {
				t.Fatal(row)
			}
			if got := f.one("SELECT CloseDate FROM Opportunity WHERE Id = '"+row["id"].(string)+"'", "CloseDate"); got != rows[i]["Name"] {
				t.Fatal(got)
			}
		}
	}
	if bad := f.rows("SELECT Id FROM Opportunity WHERE Name = 'invalid'"); len(bad) != 0 {
		t.Fatal(bad)
	}
}

func TestBeforeSaveDerivedValuesFollow(t *testing.T) {
	f := newReadFixture(t)
	f.formulaField("Opportunity", map[string]any{"name": "SavedStage__c", "label": "Saved Stage", "formula": "TEXT(StageName)", "returnType": "Text"})
	ruleObservation{Object: "Opportunity", Rules: []validation.Rule{{Name: "RejectProspecting", Formula: `ISPICKVAL(StageName,"Prospecting")`, Active: true, Message: "Still prospecting"}}}.install(t, f)
	body := strings.Replace(wonBody, "Closed Won", "Prospecting", 1)
	code, out := f.do("POST", "sobjects/Opportunity", body, false)
	wantREST(t, "before activation", code, out, 400, "FIELD_CUSTOM_VALIDATION_EXCEPTION")
	installSaveFlow(t, f, "Opportunity", "", "Mark", markSave(saveAssignment("StageName", "Closed Won")))
	id := f.created("Opportunity", body)
	code, out = f.do("GET", "sobjects/Opportunity/"+id, "", false)
	row, _ := out.(map[string]any)
	if code != 200 || row["StageName"] != "Closed Won" || row["Probability"] != float64(100) || row["SavedStage__c"] != "Closed Won" {
		t.Fatal(code, out)
	}
}

func TestBeforeSaveHiddenField(t *testing.T) {
	f := newWriteFixture(t)
	installSaveFlow(t, f.readFixture, "Account", "", "Mark", markSave(saveAssignment("Compat_Text__c", "hid")))
	user := f.newUser("hidden-flow", "Standard User")
	code, out := user.do("POST", "sobjects/Account", `{"Name":"P68 access"}`, false)
	if code != 201 {
		t.Fatal(code, out)
	}
	row := out.(map[string]any)
	if _, ok := row["Compat_Text__c"]; ok {
		t.Fatal(row)
	}
	id := row["id"].(string)
	code, out = user.do("GET", "sobjects/Account/"+id, "", false)
	row, _ = out.(map[string]any)
	if _, ok := row["Compat_Text__c"]; ok || code != 200 || row["Name"] != "P68 access" {
		t.Fatal(code, out)
	}
	if got := f.one("SELECT Compat_Text__c FROM Account WHERE Id = '"+id+"'", "Compat_Text__c"); got != "hid" {
		t.Fatal(got)
	}
}

func TestDataLoadRunsNoFlow(t *testing.T) {
	f := newLoadFixture(t, map[string]string{"Account.csv": "Id,Name,Description\n001000000000001AAA,P68 import,original\n"})
	installSaveFlow(t, readFixture{s: f.s, tenant: f.p.Tenant, user: f.p.User}, "Account", "", "Mark", markSave(saveAssignment("Description", "changed")))
	res, err := f.s.Load(f.ctx, f.opts())
	if err != nil || res.Exit != 0 {
		t.Fatal(res.Exit, err)
	}
	if n := f.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND name='P68 import' AND description='original'"); n != 1 {
		t.Fatalf("unchanged imports = %d", n)
	}
}

const lookupNode = `<recordLookups><name>Find</name><object>Account</object><getFirstRecordOnly>true</getFirstRecordOnly><filters><field>Name</field><operator>EqualTo</operator><value><stringValue>Read fixture</stringValue></value></filters><outputAssignments><assignToReference>$Record.Description</assignToReference><field>Name</field></outputAssignments></recordLookups>`

// Reserve checks available capacity without consuming it. Sample either side
// of the real flow to distinguish a missing charge from a repeated charge.
func observeLookupCharges(t *testing.T, limit, chunkSize int, sharedLimits bool) *int {
	t.Helper()
	t.Cleanup(records.ObserveStagesForTest(nil))
	calls := 0
	check := func(want int, a *records.Automation) error {
		if a.Reserve(limit-want, 0, 0) != nil || a.Reserve(limit-want+1, 0, 0) == nil {
			return fmt.Errorf("row %d: expected %d queries used", calls+1, want)
		}
		return nil
	}
	records.RegisterSlot(records.StageBeforeSaveFlows, "Opportunity", func(_ context.Context, a *records.Automation, _ records.SlotRow) error {
		want := 1
		if calls%chunkSize == 0 {
			want = 0
		}
		if sharedLimits {
			want += calls / chunkSize
		}
		return check(want, a)
	}, records.DeferredSnapshot)
	records.RegisterSlot(records.StageBeforeTriggers, "Opportunity", func(_ context.Context, a *records.Automation, row records.SlotRow) error {
		if row.New("Description") != "Read fixture" {
			return fmt.Errorf("row %d: lookup returned %v", calls+1, row.New("Description"))
		}
		want := 1
		if sharedLimits {
			want += calls / chunkSize
		}
		err := check(want, a)
		calls++
		return err
	})
	return &calls
}

func TestBulkLookupChargedOnce(t *testing.T) {
	f := newReadFixture(t)
	var rows []map[string]any
	for i := range 200 {
		rows = append(rows, map[string]any{"attributes": map[string]string{"type": "Opportunity"}, "Name": fmt.Sprintf("P68 %d", i), "StageName": "Prospecting", "CloseDate": "2027-01-01"})
	}
	for i, item := range collectionRows(t, f, "POST", rows) {
		row := item.(map[string]any)
		if row["success"] != true {
			t.Fatal(i, row)
		}
		rows[i] = map[string]any{"attributes": map[string]string{"type": "Opportunity"}, "Id": row["id"], "Description": "caller"}
	}
	installSaveFlow(t, f, "Opportunity", "", "Find", lookupNode)
	calls := observeLookupCharges(t, 100, 200, false)
	for i, item := range collectionRows(t, f, "PATCH", rows) {
		if item.(map[string]any)["success"] != true {
			t.Fatal(i, item)
		}
	}
	if *calls != 200 {
		t.Fatal(*calls)
	}
}

func TestBeforeSaveBulk(t *testing.T) {
	f := newReadFixture(t)
	installSaveFlow(t, f, "Opportunity", "", "Find", lookupNode)
	calls := observeLookupCharges(t, 200, 200, false)
	var csv strings.Builder
	csv.WriteString("Name,StageName,CloseDate\n")
	for i := range 400 {
		fmt.Fprintf(&csv, "P68 %d,Prospecting,2027-01-01\n", i)
	}
	id := f.closedIngest(`{"object":"Opportunity","operation":"insert"}`, csv.String())
	f.runBulkJob(id)
	job := f.bulkMap(f.bulkJSON("GET", "jobs/ingest/"+id, ""), 200)
	if *calls != 400 || job["state"] != "JobComplete" || job["numberRecordsProcessed"] != float64(400) || job["numberRecordsFailed"] != float64(0) {
		t.Fatal(*calls, job)
	}
}
