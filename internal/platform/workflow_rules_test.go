package platform

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

// setupWorkflowXML holds First, which runs without its email alert, and
// Second, whose only action is that alert, so it can't run.
const setupWorkflowXML = `<Workflow>
<fieldUpdates><fullName>Call</fullName><field>Description</field><operation>Literal</operation><literalValue>Set</literalValue></fieldUpdates>
<tasks><fullName>Call</fullName><subject>Call back</subject><assignedToType>owner</assignedToType><dueDateOffset>2</dueDateOffset><notifyAssignee>true</notifyAssignee></tasks>
<alerts><fullName>Call</fullName></alerts>
<rules><fullName>First</fullName><active>true</active><criteriaItems><field>%[1]s.Name</field><operation>equals</operation><value>Acme</value></criteriaItems><triggerType>onCreateOnly</triggerType>
<actions><type>FieldUpdate</type><name>Call</name></actions><actions><type>Alert</type><name>Call</name></actions>
<workflowTimeTriggers><timeLength>1</timeLength><workflowTimeTriggerUnit>Hours</workflowTimeTriggerUnit><actions><type>Task</type><name>Call</name></actions><actions><type>Alert</type><name>Call</name></actions></workflowTimeTriggers></rules>
<rules><fullName>Second</fullName><formula>TRUE</formula><triggerType>onCreateOnly</triggerType><actions><type>Alert</type><name>Call</name></actions></rules>
</Workflow>`

// installSetupWorkflow stores setupWorkflowXML for obj, creating a custom
// object first, and returns its rules in position order, all inactive.
func installSetupWorkflow(t *testing.T, f readFixture, obj string) []workflow.Rule {
	t.Helper()
	ctx := t.Context()
	set, err := workflow.Parse(obj, []byte(fmt.Sprintf(setupWorkflowXML, obj)))
	if err != nil {
		t.Fatal(err)
	}
	err = metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) (e error) {
		if strings.HasSuffix(obj, "__c") {
			if _, e = metadata.CreateObjectTx(ctx, tx, f.tenant, metadata.ObjectInput{Name: obj, Label: "Example", PluralLabel: "Examples"}); e != nil {
				return e
			}
		}
		if e = workflow.Merge(ctx, tx, set, f.user); e != nil {
			return e
		}
		set, e = workflow.Load(ctx, tx, obj)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	return set.Rules
}

func workflowRequest(t *testing.T, f readFixture, verb, path string, status int) any {
	t.Helper()
	code, out := f.do(verb, "candidate/workflowRules"+path, "", false)
	if code != status {
		t.Fatalf("%s %s: got %d %v, want %d", verb, path, code, out, status)
	}
	return out
}

// seedWorkflowItem queues an item for r's time trigger in the given state.
func seedWorkflowItem(t *testing.T, f readFixture, r workflow.Rule, n int, state string) string {
	t.Helper()
	id := addScheduledItem(t, f, r.ID, n, "workflow", state, time.Date(2030, 1, 2, 3, 4, n%60, 0, time.UTC), 1, "sample")
	err := metadata.OwnerTx(t.Context(), f.s.pool, f.tenant, func(tx pgx.Tx) error {
		_, e := tx.Exec(t.Context(), "UPDATE sc_flow.scheduled_items SET path_name=$3 WHERE tenant_id=$1 AND id=$2", f.tenant, id, r.Timed[0].ID)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestWorkflowRulesAPI(t *testing.T) {
	f := newWriteFixture(t).readFixture
	if got := workflowRequest(t, f, "GET", "", 200).([]any); len(got) != 0 {
		t.Fatal(got)
	}
	leads := installSetupWorkflow(t, f, "Lead")
	accounts := installSetupWorkflow(t, f, "Account")
	// First omits both alert references. Its task and update share the alert's
	// name, but both run and only the task omits a notification.
	row := func(r workflow.Rule, object, name string, declared, runs bool) any {
		result := map[string]any{"missingTypes": []any{"Alert"}, "id": r.ID, "object": object, "name": name, "active": false, "declaredActive": declared, "trigger": "onCreateOnly", "runs": runs, "missing": float64(1)}
		if runs {
			result["missing"] = float64(2)
		} else {
			result["firstReason"] = map[string]any{"action": "", "code": "no-runnable-action", "message": "No runnable workflow action"}
		}
		return result
	}
	wantLeads := []any{row(leads[0], "Lead", "First", true, true), row(leads[1], "Lead", "Second", false, false)}
	want := append([]any{row(accounts[0], "Account", "First", true, true), row(accounts[1], "Account", "Second", false, false)}, wantLeads...)
	if got := workflowRequest(t, f, "GET", "", 200); !reflect.DeepEqual(got, want) {
		t.Fatalf("list: %v\nwant %v", got, want)
	}
	if got := workflowRequest(t, f, "GET", "?object=lead", 200); !reflect.DeepEqual(got, wantLeads) {
		t.Fatalf("filtered: %v\nwant %v", got, wantLeads)
	}
	if got := workflowRequest(t, f, "GET", "?object=Contact", 200).([]any); len(got) != 0 {
		t.Fatal(got)
	}

	d := workflowRequest(t, f, "GET", "/"+leads[0].ID, 200).(map[string]any)
	report := d["report"].(map[string]any)
	if report["runs"] != true || len(report["reasons"].([]any)) != 0 || len(report["missing"].([]any)) != 3 {
		t.Fatalf("report: %v", report)
	}
	delete(d, "report")
	wantDetail := row(leads[0], "Lead", "First", true, true).(map[string]any)
	wantDetail["booleanFilter"], wantDetail["formula"], wantDetail["items"] = "", "", []any{}
	wantDetail["criteria"] = []any{map[string]any{"field": "Lead.Name", "operation": "equals", "value": "Acme", "valueField": ""}}
	wantDetail["actions"] = []any{
		map[string]any{"type": "FieldUpdate", "name": "Call", "runs": true, "field": "Description", "operation": "Literal", "value": "Set", "formula": "", "lookupValue": "", "lookupValueType": "", "targetObject": ""},
		map[string]any{"type": "Alert", "name": "Call", "runs": false, "code": "email-not-sent", "message": "Email alert is not sent"},
	}
	wantDetail["timeTriggers"] = []any{map[string]any{"id": leads[0].Timed[0].ID, "offset": float64(1), "unit": "Hours", "field": "", "actions": []any{
		map[string]any{"notificationNotSent": true, "type": "Task", "name": "Call", "runs": true, "subject": "Call back", "assignedTo": "", "assignedToType": "owner", "offsetFromField": "", "dueDateOffset": float64(2)},
		map[string]any{"type": "Alert", "name": "Call", "runs": false, "code": "email-not-sent", "message": "Email alert is not sent"},
	}}}
	if !reflect.DeepEqual(d, wantDetail) {
		t.Fatalf("detail: %v\nwant %v", d, wantDetail)
	}

	other := newWriteFixture(t).readFixture
	for _, x := range [][2]string{{"GET", ""}, {"POST", "/activate"}, {"POST", "/deactivate"}} {
		code, out := other.do(x[0], "candidate/workflowRules/"+leads[0].ID+x[1], "", false)
		wantFailure(t, x[0]+x[1], code, out, 404, "NOT_FOUND")
		if got := failureMessage(out); got != "Workflow rule not found" {
			t.Fatalf("%s %s: message %q", x[0], x[1], got)
		}
	}
	if got := workflowRequest(t, other, "GET", "", 200).([]any); len(got) != 0 {
		t.Fatalf("other tenant's list: %v", got)
	}
	workflowRequest(t, f, "GET", "/"+leads[0].ID+"/other", 404)
	workflowRequest(t, f, "GET", "/"+leads[0].ID+"/activate", 405)
	workflowRequest(t, f, "POST", "", 405)
}

// TestWorkflowRulesBlockedAction: an action of a rule that can't run names
// the action that stops it.
func TestWorkflowRulesBlockedAction(t *testing.T) {
	f := newWriteFixture(t).readFixture
	ctx := t.Context()
	set, err := workflow.Parse("Lead", []byte(`<Workflow>
<fieldUpdates><fullName>Bad</fullName><field>Absent__c</field><operation>Null</operation></fieldUpdates>
<tasks><fullName>Call</fullName><subject>Call back</subject><assignedToType>owner</assignedToType></tasks>
<rules><fullName>Blocked</fullName><active>true</active><formula>TRUE</formula><triggerType>onCreateOnly</triggerType><actions><type>Task</type><name>Call</name></actions><actions><type>FieldUpdate</type><name>Bad</name></actions></rules></Workflow>`))
	if err != nil {
		t.Fatal(err)
	}
	if err = metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) (e error) {
		if e = workflow.Merge(ctx, tx, set, f.user); e == nil {
			set, e = workflow.Load(ctx, tx, "Lead")
		}
		return e
	}); err != nil {
		t.Fatal(err)
	}
	actions := workflowRequest(t, f, "GET", "/"+set.Rules[0].ID, 200).(map[string]any)["actions"].([]any)
	for i, message := range []string{"Bad: Invalid target field for field update.", "Invalid target field for field update."} {
		if a := actions[i].(map[string]any); a["runs"] != false || a["code"] != "field-not-updateable" || a["message"] != message {
			t.Fatalf("action %d: %v", i, a)
		}
	}
}

func TestWorkflowRulesAccess(t *testing.T) {
	f := newWriteFixture(t)
	r := installSetupWorkflow(t, f.readFixture, "Lead")[0]
	item := seedWorkflowItem(t, f.readFixture, r, 1, "pending")
	u := flowViewUser(f, "workflow-view", "Workflow_View", "PermissionsViewAllData")
	for _, x := range [][2]string{{"GET", ""}, {"GET", "/" + r.ID}, {"POST", "/" + r.ID + "/activate"}, {"POST", "/" + r.ID + "/deactivate"}, {"DELETE", "/" + r.ID + "/items/" + item}} {
		code, out := u.do(x[0], "candidate/workflowRules"+x[1], "", false)
		wantFailure(t, x[0]+" "+x[1], code, out, 403, "INSUFFICIENT_ACCESS")
	}
	if scheduledItemCount(t, f.readFixture, item) != 1 {
		t.Fatal("a refused delete removed the item")
	}
}

func TestWorkflowRulesActivate(t *testing.T) {
	f := newWriteFixture(t).readFixture
	r := installSetupWorkflow(t, f, "Lead")
	startRuleWorker(t, f.s, f.tenant)
	active := func(i int) any {
		return workflowRequest(t, f, "GET", "", 200).([]any)[i].(map[string]any)["active"]
	}
	for _, verb := range []string{"activate", "deactivate"} {
		d := workflowRequest(t, f, "POST", "/"+r[0].ID+"/"+verb, 200).(map[string]any)
		if d["id"] != r[0].ID || d["active"] != (verb == "activate") || active(0) != d["active"] || len(d["actions"].([]any)) != 2 {
			t.Fatal(d)
		}
	}
	d := workflowRequest(t, f, "POST", "/"+r[1].ID+"/activate", 409).(map[string]any)
	report := d["report"].(map[string]any)
	if d["errorCode"] != "WORKFLOW_RULE_NOT_SUPPORTED" || report["runs"] != false || report["reasons"].([]any)[0].(map[string]any)["code"] != "no-runnable-action" || len(report["missing"].([]any)) != 1 {
		t.Fatal(d)
	}
	if active(1) != false {
		t.Fatal("a refused rule was activated")
	}
}

// TestWorkflowRulesActivateUnknown has no worker: an unknown rule is refused
// before a job is queued.
func TestWorkflowRulesActivateUnknown(t *testing.T) {
	f := newWriteFixture(t).readFixture
	workflowRequest(t, f, "POST", "/01Q000000000000AAA/activate", 404)
	var jobs int
	if err := f.s.pool.QueryRow(t.Context(), "SELECT count(*) FROM sc_setup.metadata_jobs WHERE tenant_id=$1 AND kind='workflow-activation'", f.tenant).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatal(jobs, err)
	}
}

// TestWorkflowRulesActivateTimeout: without a metadata worker an activation
// gives up with a 503.
func TestWorkflowRulesActivateTimeout(t *testing.T) {
	f := newWriteFixture(t).readFixture
	r := installSetupWorkflow(t, f, "Lead")[0]
	previous := ruleDeployWait
	ruleDeployWait = 300 * time.Millisecond
	t.Cleanup(func() { ruleDeployWait = previous })
	code, out := f.do("POST", "candidate/workflowRules/"+r.ID+"/activate", "", false)
	wantFailure(t, "POST activate", code, out, 503, "SERVER_UNAVAILABLE")
	if d := workflowRequest(t, f, "GET", "/"+r.ID, 200).(map[string]any); d["active"] != false {
		t.Fatalf("a queued activation changed the rule: %v", d)
	}
}

func TestWorkflowItemDelete(t *testing.T) {
	f := newWriteFixture(t).readFixture
	r := installSetupWorkflow(t, f, "Lead")
	path := "/" + r[0].ID
	pending := seedWorkflowItem(t, f, r[0], 1, "pending")
	running := seedWorkflowItem(t, f, r[0], 2, "running")
	failed := seedWorkflowItem(t, f, r[0], 3, "failed")
	foreign := addScheduledItem(t, f, r[0].ID, 4, "path", "pending", time.Now(), 0, "")
	items := workflowRequest(t, f, "GET", path, 200).(map[string]any)["items"]
	want := []any{
		map[string]any{"id": failed, "recordId": "006000000000001AAA", "dueAt": "2030-01-02T03:04:03Z", "state": "failed", "attempts": float64(1), "error": "sample"},
		map[string]any{"id": pending, "recordId": "006000000000001AAA", "dueAt": "2030-01-02T03:04:01Z", "state": "pending", "attempts": float64(1), "error": "sample"},
	}
	if !reflect.DeepEqual(items, want) {
		t.Fatalf("items: %v\nwant %v", items, want)
	}
	workflowRequest(t, newWriteFixture(t).readFixture, "DELETE", path+"/items/"+pending, 404)
	workflowRequest(t, f, "DELETE", "/"+r[1].ID+"/items/"+pending, 404)
	for _, x := range []struct {
		id     string
		status int
	}{{foreign, 404}, {running, 409}, {pending, 204}, {pending, 404}, {failed, 204}} {
		workflowRequest(t, f, "DELETE", path+"/items/"+x.id, x.status)
	}
	for id, n := range map[string]int{foreign: 1, running: 1, pending: 0, failed: 0} {
		if got := scheduledItemCount(t, f, id); got != n {
			t.Fatalf("item %s: %d rows, want %d", id, got, n)
		}
	}
}

// TestWorkflowItemDeleteWaits: a delete that meets the worker's uncommitted
// claim waits for it and then refuses the running item.
func TestWorkflowItemDeleteWaits(t *testing.T) {
	f := newWriteFixture(t).readFixture
	ctx := t.Context()
	r := installSetupWorkflow(t, f, "Lead")[0]
	item := seedWorkflowItem(t, f, r, 1, "pending")
	// A plain transaction: OwnerTx would hold the catalog lock as well, and the
	// delete would wait for that instead.
	tx, err := f.s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var pid int
	if err = tx.QueryRow(ctx, "UPDATE sc_flow.scheduled_items SET state='running' WHERE tenant_id=$1 AND id=$2 RETURNING pg_backend_pid()", f.tenant, item).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	codes := make(chan int, 1)
	go func() {
		code, _ := f.do("DELETE", "candidate/workflowRules/"+r.ID+"/items/"+item, "", false)
		codes <- code
	}()
	for deadline, waiting := time.Now().Add(time.Minute), false; !waiting; time.Sleep(10 * time.Millisecond) {
		if err = f.s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))", pid).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatal("the delete never waited for the claim")
		}
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if code := <-codes; code != 409 || scheduledItemCount(t, f, item) != 1 {
		t.Fatalf("delete during a claim: %d", code)
	}
}

// TestWorkflowItemsLimit: the detail holds 200 items, failed ones first.
func TestWorkflowItemsLimit(t *testing.T) {
	f := newWriteFixture(t).readFixture
	r := installSetupWorkflow(t, f, "Lead")[0]
	failed := seedWorkflowItem(t, f, r, 1, "failed")
	err := metadata.OwnerTx(t.Context(), f.s.pool, f.tenant, func(tx pgx.Tx) error {
		_, e := tx.Exec(t.Context(), `INSERT INTO sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at,state,attempts)
 SELECT $1,'0Sc'||lpad(n::text,15,'0'),'workflow',$2,'v',$3,'00Q'||lpad(n::text,12,'0')||'AAA',$4,'2031-01-01Z','pending',0 FROM generate_series(2,202) n`, f.tenant, r.ID, r.Timed[0].ID, f.user)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	items := workflowRequest(t, f, "GET", "/"+r.ID, 200).(map[string]any)["items"].([]any)
	if len(items) != 200 || items[0].(map[string]any)["id"] != failed {
		t.Fatalf("%d items, first %v", len(items), items[0])
	}
}

func TestWorkflowDeleteObjectCleanup(t *testing.T) {
	f := newWriteFixture(t).readFixture
	r := installSetupWorkflow(t, f, "Example__c")
	kept := installSetupWorkflow(t, f, "Lead")
	gone := seedWorkflowItem(t, f, r[0], 1, "pending")
	stays := seedWorkflowItem(t, f, kept[0], 2, "pending")
	err := metadata.OwnerTx(t.Context(), f.s.pool, f.tenant, func(tx pgx.Tx) error {
		return metadata.DeleteObjectTx(t.Context(), tx, f.tenant, "Example__c")
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"workflow_rules", "workflow_actions"} {
		var deleted, other int
		if err := f.s.pool.QueryRow(t.Context(), "SELECT count(*) FILTER (WHERE sobject_type='Example__c'),count(*) FILTER (WHERE sobject_type='Lead') FROM sc_setup."+table+" WHERE tenant_id=$1", f.tenant).Scan(&deleted, &other); err != nil || deleted != 0 || other == 0 {
			t.Fatalf("%s: %d of the object, %d of Lead, %v", table, deleted, other, err)
		}
	}
	if scheduledItemCount(t, f, gone) != 0 || scheduledItemCount(t, f, stays) != 1 {
		t.Fatal("wrong queued items deleted")
	}
}

// TestOpenAPIDescribesWorkflowRules sends every candidate/workflowRules route
// through the candidate OpenAPI traffic validator.
func TestOpenAPIDescribesWorkflowRules(t *testing.T) {
	nodeDir, err := filepath.Abs("../../compat/clients/node")
	if err != nil {
		t.Fatal(err)
	}
	f := newWriteFixture(t)
	r := installSetupWorkflow(t, f.readFixture, "Lead")
	startRuleWorker(t, f.s, f.tenant)
	pending := seedWorkflowItem(t, f.readFixture, r[0], 1, "pending")
	running := seedWorkflowItem(t, f.readFixture, r[0], 2, "running")
	viewer := flowViewUser(f, "workflow-openapi-view", "Workflow_OpenAPI_View", "PermissionsViewAllData")
	var exchanges []map[string]any
	exchange := func(fx readFixture, verb, path string, status int) {
		t.Helper()
		full := apiBase + "candidate/workflowRules" + path
		w := bodyValidationRequest(t, fx.h, verb, full, "", fx.token)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", verb, path, w.Code, w.Body.String())
		}
		var contentType any
		if h := w.Header().Get("Content-Type"); h != "" {
			contentType = h
		}
		exchanges = append(exchanges, map[string]any{"method": verb, "path": full, "request": map[string]any{"contentType": nil}, "response": map[string]any{"status": w.Code, "contentType": contentType, "body": w.Body.String()}})
	}
	a, first, second := f.readFixture, "/"+r[0].ID, "/"+r[1].ID
	exchange(a, "GET", "", 200)
	exchange(a, "GET", "?object=Lead", 200)
	exchange(a, "GET", first, 200)
	exchange(a, "GET", second, 200)
	exchange(a, "GET", "/unknown", 404)
	exchange(a, "POST", first+"/activate", 200)
	exchange(a, "POST", first+"/deactivate", 200)
	exchange(a, "POST", second+"/activate", 409)
	exchange(a, "DELETE", first+"/items/"+running, 409)
	exchange(a, "DELETE", first+"/items/"+pending, 204)
	exchange(a, "DELETE", first+"/items/"+pending, 404)
	exchange(viewer, "GET", "", 403)
	b, err := json.Marshal(exchanges)
	if err != nil {
		t.Fatal(err)
	}
	script := `import {readFileSync} from 'node:fs';
import {loadCandidateOpenAPI} from './src/candidate-openapi-contract.ts';
import {createCandidateTrafficValidator} from './src/candidate-openapi-traffic.ts';
const validator=await createCandidateTrafficValidator(await loadCandidateOpenAPI());
for (const exchange of JSON.parse(readFileSync(0,'utf8'))) {
 exchange.response.body=new TextEncoder().encode(exchange.response.body);
 const result=validator.validate(exchange);
 if (result.requestIssues.length || result.responseIssues.length) throw new Error(JSON.stringify({method:exchange.method,path:exchange.path,...result,body:new TextDecoder().decode(exchange.response.body)}));
}`
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", script)
	cmd.Dir = nodeDir
	cmd.Stdin = bytes.NewReader(b)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("traffic validation (needs npm ci in compat/clients/node): %v\n%s", err, out)
	}
}

// Exercise startup's full privilege matrix for both runtime logins.
func TestWorkflowTablesSafe(t *testing.T) {
	owner := testStore(t)
	ctx := t.Context()
	for _, table := range []string{"workflow_rules", "workflow_actions", "workflow_time_triggers", "workflow_action_refs"} {
		var present bool
		if err := owner.pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", "sc_setup."+table).Scan(&present); err != nil || !present {
			t.Fatal(table, err)
		}
	}
	urls := limitedURLs(t)
	store, err := OpenRuntime(ctx, StoreConfig{RecordsURL: urls[0], IdentityURL: urls[1]})
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
}

func installReviewWorkflow(t *testing.T, f readFixture, obj, rule string) {
	t.Helper()
	ctx := t.Context()
	set, err := workflow.Parse(obj, []byte(`<Workflow><fieldUpdates><fullName>Reviewed</fullName><field>Description</field><operation>Literal</operation><literalValue>Reviewed</literalValue></fieldUpdates>`+rule+`</Workflow>`))
	if err != nil {
		t.Fatal(err)
	}
	err = metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
		if err := workflow.Merge(ctx, tx, set, f.user); err != nil {
			return err
		}
		stored, err := workflow.Load(ctx, tx, obj)
		if err != nil {
			return err
		}
		return workflow.SetActive(ctx, tx, stored.Rules[0].ID, true)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestOpportunityWorkflowRecordType(t *testing.T) {
	f := newWriteFixture(t)
	rt := rtFixture(t, f.readFixture, "Opportunity", true, true, false)
	f.sqlAs("UPDATE sc_setup.record_types SET name='Renewal Deal' WHERE tenant_id=$1 AND id=$2", f.tenant, rt)
	installReviewWorkflow(t, f.readFixture, "Opportunity", `<rules><fullName>Type</fullName><active>true</active><triggerType>onCreateOnly</triggerType><criteriaItems><field>Opportunity.RecordTypeId</field><operation>equals</operation><value>New Deal, renewal DEAL</value></criteriaItems><actions><type>FieldUpdate</type><name>Reviewed</name></actions></rules>`)
	id := f.created("Opportunity", `{"Name":"Deal","StageName":"Prospecting","CloseDate":"2030-01-01","RecordTypeId":"`+rt+`"}`)
	if got := f.one("SELECT Description FROM Opportunity WHERE Id='"+id+"'", "Description"); got != "Reviewed" {
		t.Fatal(got)
	}
}
