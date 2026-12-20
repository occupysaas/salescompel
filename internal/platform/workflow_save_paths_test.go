package platform

import (
	"encoding/csv"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

// Both rules match the refused Account. Its input Name is valid, but the
// second rule clears that required field. The first rule alone matches Acme.
const savePathWorkflow = `<Workflow>
<fieldUpdates><fullName>Mark</fullName><field>Description</field><operation>Literal</operation><literalValue>reviewed</literalValue></fieldUpdates>
<fieldUpdates><fullName>Clear</fullName><field>Name</field><operation>Null</operation></fieldUpdates>
<tasks><fullName>Call</fullName><assignedToType>owner</assignedToType><subject>Review account</subject><status>Not Started</status><priority>High</priority></tasks>
<rules><fullName>Review</fullName><active>true</active><formula>TRUE</formula><triggerType>onCreateOnly</triggerType>
<actions><type>FieldUpdate</type><name>Mark</name></actions><actions><type>Task</type><name>Call</name></actions>
<workflowTimeTriggers><timeLength>1</timeLength><workflowTimeTriggerUnit>Days</workflowTimeTriggerUnit><actions><type>Task</type><name>Call</name></actions></workflowTimeTriggers></rules>
<rules><fullName>Refuse</fullName><active>true</active><criteriaItems><field>Account.Name</field><operation>equals</operation><value>Refused</value></criteriaItems>
<triggerType>onCreateOnly</triggerType><actions><type>FieldUpdate</type><name>Clear</name></actions></rules>
</Workflow>`

type savePathFixture struct {
	readFixture
	rule workflow.Rule
}

func newSavePath(t *testing.T) savePathFixture {
	t.Helper()
	requireScheduledDB(t)
	return installSavePath(t, newWriteFixture(t).readFixture)
}

func installSavePath(t *testing.T, f readFixture) savePathFixture {
	t.Helper()
	ctx := t.Context()
	set, err := workflow.Parse("Account", []byte(savePathWorkflow))
	if err != nil {
		t.Fatal(err)
	}
	var review workflow.Rule
	err = metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
		if err := workflow.Merge(ctx, tx, set, f.user); err != nil {
			return err
		}
		stored, err := workflow.Load(ctx, tx, "Account")
		if err != nil {
			return err
		}
		for _, r := range stored.Rules {
			if r.Name == "Review" {
				review = r
			}
			if err := workflow.SetActive(ctx, tx, r.ID, true); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil || len(review.Timed) != 1 {
		t.Fatal(review, err)
	}
	return savePathFixture{f, review}
}

func (f savePathFixture) verify(id string, fired bool) {
	f.t.Helper()
	rows := f.rows("SELECT Id,Name,Description FROM Account WHERE Name IN ('Acme','Refused')")
	if len(rows) != 1 {
		f.t.Fatalf("saved accounts: %v", rows)
	}
	account := rows[0].(map[string]any)
	desc := "original"
	if fired {
		desc = "reviewed"
	}
	if account["Name"] != "Acme" || account["Description"] != desc || account["Id"] != id {
		f.t.Errorf("saved account %v, want Acme %s %s", account, id, desc)
	}
	tasks := f.rows("SELECT Subject,WhatId,Priority FROM Task")
	var total, matching int
	err := f.s.pool.QueryRow(f.t.Context(), `SELECT count(*),count(*) FILTER (WHERE record_id=$2 AND definition_id=$3 AND path_name=$4 AND state='pending' AND attempts=0)
 FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND kind='workflow'`, f.tenant, id, f.rule.ID, f.rule.Timed[0].ID).Scan(&total, &matching)
	if err != nil {
		f.t.Fatal(err)
	}
	want := 0
	if fired {
		want = 1
	}
	if total != want || matching != want {
		f.t.Errorf("workflow queue has %d items, %d matching; want %d of each", total, matching, want)
	}
	if len(tasks) != want {
		f.t.Fatalf("tasks: %v, want %d", tasks, want)
	}
	if fired {
		task := tasks[0].(map[string]any)
		if task["WhatId"] != id || task["Subject"] != "Review account" || task["Priority"] != "High" {
			f.t.Error(task)
		}
	}
}

func (f savePathFixture) post(path, body string, status int) any {
	f.t.Helper()
	code, out := f.do("POST", path, body, false)
	if code != status {
		f.t.Fatalf("POST %s: %d %v", path, code, out)
	}
	return out
}

func (f savePathFixture) success(row map[string]any) string {
	f.t.Helper()
	id, ok := row["id"].(string)
	errors, hasErrors := row["errors"].([]any)
	if !ok || id == "" || row["success"] != true || !hasErrors || len(errors) != 0 {
		f.t.Fatal(row)
	}
	return id
}

const saveAccountBody = `{"Name":"Acme","Description":"original"}`

func TestWorkflowREST(t *testing.T) {
	f := newSavePath(t)
	row := f.post("sobjects/Account", saveAccountBody, 201).(map[string]any)
	f.verify(f.success(row), true)
}

func TestWorkflowCollections(t *testing.T) {
	f := newSavePath(t)
	rows := f.post("composite/sobjects", `{"allOrNone":false,"records":[
 {"attributes":{"type":"Account"},"Name":"Refused","Description":"original"},
 {"attributes":{"type":"Account"},"Name":"Acme","Description":"original"}]}`, 200).([]any)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	bad := rows[0].(map[string]any)
	if bad["success"] != false || bad["id"] != nil || itemCode(bad) != "REQUIRED_FIELD_MISSING" {
		t.Error(bad)
	}
	f.verify(f.success(rows[1].(map[string]any)), true)
}

func TestWorkflowComposite(t *testing.T) {
	f := newSavePath(t)
	body := f.post("composite", `{"compositeRequest":[{"method":"POST","url":"/services/data/v65.0/sobjects/Account","referenceId":"created","body":`+saveAccountBody+`},
 {"method":"GET","url":"/services/data/v65.0/sobjects/Account/@{created.id}?fields=Name,Description","referenceId":"saved"}]}`, 200).(map[string]any)
	rows := body["compositeResponse"].([]any)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	create, read := rows[0].(map[string]any), rows[1].(map[string]any)
	if create["httpStatusCode"] != float64(201) || create["referenceId"] != "created" || read["httpStatusCode"] != float64(200) || read["referenceId"] != "saved" {
		t.Fatal(rows)
	}
	record := read["body"].(map[string]any)
	if record["Name"] != "Acme" || record["Description"] != "reviewed" {
		t.Error(record)
	}
	f.verify(f.success(create["body"].(map[string]any)), true)
}

func TestWorkflowBulk(t *testing.T) {
	f := newSavePath(t)
	job := f.closedIngest("", "Name,Description\nAcme,original\n")
	f.runBulkJob(job)
	path := "jobs/ingest/" + job
	result := f.bulkMap(f.bulkJSON("GET", path, ""), 200)
	if result["state"] != "JobComplete" || result["numberRecordsProcessed"] != float64(1) || result["numberRecordsFailed"] != float64(0) {
		t.Fatal(result)
	}
	rec := f.bulkJSON("GET", path+"/successfulResults", "")
	rows, err := csv.NewReader(rec.Body).ReadAll()
	if rec.Code != 200 || err != nil || len(rows) != 2 || len(rows[0]) != 4 || rows[0][0] != "sf__Id" || rows[0][1] != "sf__Created" || rows[1][1] != "true" || rows[1][2] != "Acme" || rows[1][3] != "original" {
		t.Fatal(rec.Code, rows, err)
	}
	f.verify(rows[1][0], true)
}

func TestWorkflowLoadSkips(t *testing.T) {
	requireScheduledDB(t)
	load := newLoadFixture(t, map[string]string{"Account.csv": "Id,Name,Description\n001000000000001AAA,Acme,original\n"})
	f := installSavePath(t, readFixture{t: t, s: load.s, h: NewHandler(load.s, ""), tenant: load.p.Tenant, user: load.p.User, token: "token-" + load.p.Tenant})
	res, err := load.s.Load(load.ctx, load.opts())
	if err != nil || res.Exit != 0 {
		t.Fatal(res.Exit, err)
	}
	var loaded int64
	for _, obj := range res.Report.Objects {
		if obj.Object == "Account" && obj.Phase == "records" {
			loaded += obj.Loaded
		}
	}
	if loaded != 1 {
		t.Fatal(res.Report.Objects)
	}
	id := f.one("SELECT Id FROM Account WHERE Name='Acme'", "Id")
	f.verify(id, false)
}
