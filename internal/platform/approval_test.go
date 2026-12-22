package platform

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/approval"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

const approvalActionsXML = `<Workflow>
<fieldUpdates><fullName>P75_Pending</fullName><field>Description</field><operation>Literal</operation><literalValue>Pending</literalValue></fieldUpdates>
<fieldUpdates><fullName>P75_Approved</fullName><field>Description</field><operation>Literal</operation><literalValue>Approved</literalValue></fieldUpdates>
<fieldUpdates><fullName>P75_Rejected</fullName><field>Description</field><operation>Literal</operation><literalValue>Rejected</literalValue></fieldUpdates>
<fieldUpdates><fullName>P75_Recalled</fullName><field>Description</field><operation>Literal</operation><literalValue>Recalled</literalValue></fieldUpdates>
<tasks><fullName>P75_Follow</fullName><subject>Follow up the approval</subject><assignedToType>owner</assignedToType><dueDateOffset>1</dueDateOffset></tasks>
<alerts><fullName>P75_Mail</fullName></alerts>
</Workflow>`

// approvalProcessXML: two steps. The first goes to boss; the second to top
// and second, unanimously, and returns to the first on rejection.
func approvalProcessXML(boss, top, second string) string {
	return `<ApprovalProcess xmlns="http://soap.sforce.com/2006/04/metadata">
<active>true</active><allowRecall>true</allowRecall>
<allowedSubmitters><type>owner</type></allowedSubmitters>
<approvalStep><allowDelegate>false</allowDelegate><assignedApprover><approver><name>` + boss + `</name><type>user</type></approver></assignedApprover>
 <label>Manager</label><name>Manager</name></approvalStep>
<approvalStep><allowDelegate>false</allowDelegate>
 <approvalActions><action><name>P75_Follow</name><type>Task</type></action></approvalActions>
 <assignedApprover><approver><name>` + top + `</name><type>user</type></approver><approver><name>` + second + `</name><type>user</type></approver>
 <whenMultipleApprovers>Unanimous</whenMultipleApprovers></assignedApprover>
 <label>Directors</label><name>Directors</name><rejectBehavior><type>BackToPrevious</type></rejectBehavior></approvalStep>
<entryCriteria><criteriaItems><field>Account.Name</field><operation>startsWith</operation><value>AP</value></criteriaItems></entryCriteria>
<finalApprovalActions><action><name>P75_Approved</name><type>FieldUpdate</type></action><action><name>P75_Mail</name><type>Alert</type></action></finalApprovalActions>
<finalApprovalRecordLock>false</finalApprovalRecordLock>
<finalRejectionActions><action><name>P75_Rejected</name><type>FieldUpdate</type></action></finalRejectionActions>
<finalRejectionRecordLock>true</finalRejectionRecordLock>
<initialSubmissionActions><action><name>P75_Pending</name><type>FieldUpdate</type></action></initialSubmissionActions>
<label>Big deal</label>
<recallActions><action><name>P75_Recalled</name><type>FieldUpdate</type></action></recallActions>
<recordEditability>AdminOnly</recordEditability>
</ApprovalProcess>`
}

// installApproval stores the Account workflow actions and one process file
// as a deploy does.
func installApproval(t *testing.T, f readFixture, fullName, xml string, active bool) string {
	return installApprovalActions(t, f, fullName, xml, active, approvalActionsXML)
}
func installApprovalActions(t *testing.T, f readFixture, fullName, xml string, active bool, actions string) string {
	t.Helper()
	ctx := t.Context()
	p, err := approval.Parse(fullName, []byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	var id string
	err = metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
		set, e := workflow.Parse(p.Object, []byte(actions))
		if e != nil {
			return e
		}
		if e = workflow.Merge(ctx, tx, set, f.user); e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by) VALUES($1,'ApprovalProcess',$2,$3,$4,$5,$6)
 ON CONFLICT(tenant_id,type,full_name) DO UPDATE SET content=excluded.content,sha256=excluded.sha256`,
			f.tenant, fullName, "approvalProcesses/"+fullName+".approvalProcess", []byte(xml), fmt.Sprintf("%x", sha256.Sum256([]byte(xml))), f.user); e != nil {
			return e
		}
		id, e = approval.Put(ctx, tx, p, active, f.user)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func usernameOf(f readFixture, user string) string {
	f.t.Helper()
	var name string
	f.sqlScan(&name, "SELECT username FROM sc_setup.users WHERE tenant_id=$1 AND id=$2", f.tenant, user)
	return name
}

// approve posts one request and returns its result.
func approve(t *testing.T, as readFixture, body string) map[string]any {
	t.Helper()
	code, out := as.do("POST", "process/approvals", `{"requests":[`+body+`]}`, false)
	if code != 200 {
		t.Fatalf("process/approvals: %d %v", code, out)
	}
	return out.([]any)[0].(map[string]any)
}

func approvalError(res map[string]any) string {
	if res["success"] == true {
		return ""
	}
	return res["errors"].([]any)[0].(map[string]any)["statusCode"].(string)
}

func workitem(res map[string]any, i int) string { return res["newWorkitemIds"].([]any)[i].(string) }

// D75-01 to D75-13 end to end: submit, lock, two steps, back to the
// previous step, final approval with its actions, history through SOQL.
func TestApprovalProcessFlow(t *testing.T) {
	f := newWriteFixture(t)
	rep, boss := f.newUser("p75-rep", "Standard User"), f.newUser("p75-boss", "Standard User")
	top, second := f.newUser("p75-top", "Standard User"), f.newUser("p75-second", "Standard User")
	installApproval(t, f.readFixture, "Account.Big_Deal", approvalProcessXML(usernameOf(f.readFixture, boss.user), usernameOf(f.readFixture, top.user), usernameOf(f.readFixture, second.user)), true)

	code, list := rep.do("GET", "process/approvals", "", false)
	accounts, _ := list.(map[string]any)["approvals"].(map[string]any)["Account"].([]any)
	if code != 200 || len(accounts) != 1 || accounts[0].(map[string]any)["name"] != "Big deal" || !strings.HasPrefix(accounts[0].(map[string]any)["id"].(string), "04a") {
		t.Fatalf("list: %d %v", code, list)
	}
	other := rep.created("Account", `{"Name":"Small"}`)
	if got := approvalError(approve(t, rep, `{"actionType":"Submit","contextId":"`+other+`"}`)); got != "NO_APPLICABLE_PROCESS" {
		t.Fatalf("criteria not met: %s", got)
	}
	acct := rep.created("Account", `{"Name":"AP One"}`)
	if got := approvalError(approve(t, boss, `{"actionType":"Submit","contextId":"`+acct+`"}`)); got != "NO_APPLICABLE_PROCESS" {
		t.Fatalf("a submitter who isn't the owner: %s", got)
	}
	res := approve(t, rep, `{"actionType":"Submit","contextId":"`+acct+`","comments":"please"}`)
	if res["success"] != true || res["instanceStatus"] != "Pending" || res["entityId"] != acct || fmt.Sprint(res["actorIds"]) != "["+boss.user+"]" || len(res["newWorkitemIds"].([]any)) != 1 {
		t.Fatalf("submit: %v", res)
	}
	instance := res["instanceId"].(string)
	if got := rep.one("SELECT Description FROM Account WHERE Id = '"+acct+"'", "Description"); got != "Pending" {
		t.Fatalf("initial action: %q", got)
	}
	if got := approvalError(approve(t, rep, `{"actionType":"Submit","contextId":"`+acct+`"}`)); got != "ALREADY_IN_PROCESS" {
		t.Fatalf("second submit: %s", got)
	}
	// Locked: the owner can't edit or delete it, an admin can.
	if code, body := rep.do("PATCH", "sobjects/Account/"+acct, `{"Phone":"1"}`, false); code != 400 || !strings.Contains(fmt.Sprint(body), "ENTITY_IS_LOCKED") {
		t.Fatalf("owner edits a locked record: %d %v", code, body)
	}
	if code, body := rep.do("DELETE", "sobjects/Account/"+acct, "", false); code != 400 || !strings.Contains(fmt.Sprint(body), "ENTITY_IS_LOCKED") {
		t.Fatalf("owner deletes a locked record: %d %v", code, body)
	}
	if code, body := f.do("PATCH", "sobjects/Account/"+acct, `{"Phone":"2"}`, false); code != 204 {
		t.Fatalf("admin edits a locked record: %d %v", code, body)
	}
	if code, body := rep.do("PATCH", "composite/sobjects", `{"records":[{"attributes":{"type":"Account"},"id":"`+acct+`","Phone":"3"}]}`, false); code != 200 || !strings.Contains(fmt.Sprint(body), "ENTITY_IS_LOCKED") {
		t.Fatalf("collections update of a locked record: %d %v", code, body)
	}

	// Only the approver answers.
	item := workitem(res, 0)
	if got := approvalError(approve(t, rep, `{"actionType":"Approve","contextId":"`+item+`"}`)); got != "INSUFFICIENT_ACCESS_OR_READONLY" {
		t.Fatalf("submitter approves: %s", got)
	}
	res = approve(t, boss, `{"actionType":"Approve","contextId":"`+item+`","comments":"ok"}`)
	if res["instanceStatus"] != "Pending" || len(res["newWorkitemIds"].([]any)) != 2 {
		t.Fatalf("step 1 approved: %v", res)
	}
	directors := map[string]string{}
	for _, r := range f.rows("SELECT Id, ActorId FROM ProcessInstanceWorkitem WHERE ProcessInstanceId = '" + instance + "'") {
		m := r.(map[string]any)
		directors[m["ActorId"].(string)] = m["Id"].(string)
	}
	// Unanimous: one approval leaves the other pending; a rejection goes back.
	if res = approve(t, top, `{"actionType":"Approve","contextId":"`+directors[top.user]+`"}`); res["instanceStatus"] != "Pending" || len(res["newWorkitemIds"].([]any)) != 0 {
		t.Fatalf("one director: %v", res)
	}
	res = approve(t, second, `{"actionType":"Reject","contextId":"`+directors[second.user]+`","comments":"not yet"}`)
	if res["instanceStatus"] != "Pending" || fmt.Sprint(res["actorIds"]) != "["+boss.user+"]" {
		t.Fatalf("back to the manager: %v", res)
	}
	res = approve(t, boss, `{"actionType":"Approve","contextId":"`+workitem(res, 0)+`"}`)
	for _, r := range f.rows("SELECT Id, ActorId FROM ProcessInstanceWorkitem WHERE ProcessInstanceId = '" + instance + "'") {
		m := r.(map[string]any)
		directors[m["ActorId"].(string)] = m["Id"].(string)
	}
	approve(t, top, `{"actionType":"Approve","contextId":"`+directors[top.user]+`"}`)
	res = approve(t, second, `{"actionType":"Approve","contextId":"`+directors[second.user]+`"}`)
	if res["instanceStatus"] != "Approved" || res["actorIds"] != nil {
		t.Fatalf("approved: %v", res)
	}
	if got := rep.one("SELECT Description FROM Account WHERE Id = '"+acct+"'", "Description"); got != "Approved" {
		t.Fatalf("final action: %q", got)
	}
	if got := f.rows("SELECT Id FROM Task WHERE WhatId = '" + acct + "' AND Subject = 'Follow up the approval'"); len(got) != 1 {
		t.Fatalf("step action task: %v", got)
	}
	// Unlocked after approval (finalApprovalRecordLock false).
	if code, body := rep.do("PATCH", "sobjects/Account/"+acct, `{"Phone":"4"}`, false); code != 204 {
		t.Fatalf("owner edits after approval: %d %v", code, body)
	}

	// History through SOQL, as the owner reads it.
	got := rep.rows("SELECT Status, SubmittedById, LastActorId, CompletedDate, TargetObjectId, ProcessDefinition.DeveloperName, (SELECT StepStatus, ActorId, Comments FROM Steps ORDER BY CreatedDate, Id), (SELECT Id FROM Workitems), (SELECT StepStatus, IsPending FROM StepsAndWorkitems) FROM ProcessInstance WHERE TargetObjectId = '" + acct + "'")
	if len(got) != 1 {
		t.Fatalf("instances: %v", got)
	}
	m := got[0].(map[string]any)
	if m["Status"] != "Approved" || m["SubmittedById"] != rep.user || m["LastActorId"] != second.user || m["CompletedDate"] == nil || m["ProcessDefinition"].(map[string]any)["DeveloperName"] != "Big_Deal" {
		t.Fatalf("instance: %v", m)
	}
	var steps []string
	for _, s := range m["Steps"].(map[string]any)["records"].([]any) {
		steps = append(steps, s.(map[string]any)["StepStatus"].(string))
	}
	if strings.Join(steps, ",") != "Started,Approved,Approved,Rejected,Approved,Approved,Approved" {
		t.Fatalf("steps: %v", steps)
	}
	if m["Workitems"] != nil {
		t.Fatalf("work items left: %v", m["Workitems"])
	}
	if n := len(m["StepsAndWorkitems"].(map[string]any)["records"].([]any)); n != 7 {
		t.Fatalf("history: %d", n)
	}
	// A user who can't read the record reads none of its history.
	setOWD(t, f, "Account", "None")
	outsider := f.newUser("p75-out", "Standard User")
	if got := outsider.rows("SELECT Id FROM ProcessInstance WHERE TargetObjectId = '" + acct + "'"); len(got) != 0 {
		t.Fatalf("outsider reads history: %v", got)
	}
	if got := outsider.rows("SELECT Id FROM ProcessInstanceStep WHERE ProcessInstanceId = '" + instance + "'"); len(got) != 0 {
		t.Fatalf("outsider reads steps: %v", got)
	}
	if got := rep.rows("SELECT Id FROM ProcessInstanceStep WHERE ProcessInstanceId = '" + instance + "'"); len(got) != 7 {
		t.Fatalf("owner reads steps: %d", len(got))
	}
	if got := outsider.rows("SELECT DeveloperName, State, LockType, TableEnumOrId FROM ProcessDefinition"); len(got) != 1 || got[0].(map[string]any)["LockType"] != "Admin" {
		t.Fatalf("definitions: %v", got)
	}
}

// D75-10, D75-11, D75-12: recall, reassign, rejection lock.
func TestApprovalRecallReassignReject(t *testing.T) {
	f := newWriteFixture(t)
	rep, boss := f.newUser("p75r-rep", "Standard User"), f.newUser("p75r-boss", "Standard User")
	top, second := f.newUser("p75r-top", "Standard User"), f.newUser("p75r-second", "Standard User")
	installApproval(t, f.readFixture, "Account.Big_Deal", approvalProcessXML(usernameOf(f.readFixture, boss.user), usernameOf(f.readFixture, top.user), usernameOf(f.readFixture, second.user)), true)
	acct := rep.created("Account", `{"Name":"AP Two"}`)

	res := approve(t, rep, `{"actionType":"Submit","contextId":"`+acct+`"}`)
	if got := approvalError(approve(t, boss, `{"actionType":"Removed","contextId":"`+workitem(res, 0)+`"}`)); got != "INSUFFICIENT_ACCESS_OR_READONLY" {
		t.Fatalf("approver recalls: %s", got)
	}
	if res = approve(t, rep, `{"actionType":"Removed","contextId":"`+workitem(res, 0)+`","comments":"oops"}`); res["instanceStatus"] != "Removed" {
		t.Fatalf("submitter recalls: %v", res)
	}
	if got := rep.one("SELECT Description FROM Account WHERE Id = '"+acct+"'", "Description"); got != "Recalled" {
		t.Fatalf("recall action: %q", got)
	}
	if code, body := rep.do("PATCH", "sobjects/Account/"+acct, `{"Phone":"1"}`, false); code != 204 {
		t.Fatalf("edit after recall: %d %v", code, body)
	}

	// Reassign: the approver hands the item on; a bystander can't.
	res = approve(t, rep, `{"actionType":"Submit","contextId":"`+acct+`"}`)
	item := workitem(res, 0)
	if code, body := top.do("PATCH", "sobjects/ProcessInstanceWorkitem/"+item, `{"ActorId":"`+top.user+`"}`, false); code != 403 {
		t.Fatalf("bystander reassigns: %d %v", code, body)
	}
	if code, body := boss.do("PATCH", "sobjects/ProcessInstanceWorkitem/"+item, `{"ActorId":"`+second.user+`"}`, false); code != 204 {
		t.Fatalf("approver reassigns: %d %v", code, body)
	}
	if got := f.one("SELECT ActorId FROM ProcessInstanceWorkitem WHERE Id = '"+item+"'", "ActorId"); got != second.user {
		t.Fatalf("actor: %s", got)
	}
	if got := f.one("SELECT OriginalActorId FROM ProcessInstanceWorkitem WHERE Id = '"+item+"'", "OriginalActorId"); got != boss.user {
		t.Fatalf("original actor: %s", got)
	}
	if got := approvalError(approve(t, boss, `{"actionType":"Reject","contextId":"`+item+`"}`)); got != "INSUFFICIENT_ACCESS_OR_READONLY" {
		t.Fatalf("old approver answers: %s", got)
	}
	// Rejected on the first step: rejected, and locked (finalRejectionRecordLock).
	if res = approve(t, second, `{"actionType":"Reject","contextId":"`+item+`"}`); res["instanceStatus"] != "Rejected" {
		t.Fatalf("reject: %v", res)
	}
	if got := rep.one("SELECT Description FROM Account WHERE Id = '"+acct+"'", "Description"); got != "Rejected" {
		t.Fatalf("rejection action: %q", got)
	}
	if code, _ := rep.do("PATCH", "sobjects/Account/"+acct, `{"Phone":"2"}`, false); code != 400 {
		t.Fatalf("edit after rejection: %d", code)
	}
	var steps []string
	for _, r := range f.rows("SELECT StepStatus FROM ProcessInstanceStep WHERE ProcessInstance.TargetObjectId = '" + acct + "' ORDER BY CreatedDate, StepStatus") {
		steps = append(steps, r.(map[string]any)["StepStatus"].(string))
	}
	if strings.Join(steps, ",") != "Started,Removed,Started,Reassigned,Rejected" {
		t.Fatalf("steps: %v", steps)
	}
	// An inactive process takes nothing; a named one can skip its criteria.
	other := rep.created("Account", `{"Name":"Other"}`)
	if got := approvalError(approve(t, rep, `{"actionType":"Submit","contextId":"`+other+`","skipEntryCriteria":true}`)); got != "INVALID_OPERATION" {
		t.Fatalf("skip without a process: %s", got)
	}
	if res = approve(t, rep, `{"actionType":"Submit","contextId":"`+other+`","processDefinitionNameOrId":"Big_Deal","skipEntryCriteria":"true"}`); res["success"] != true {
		t.Fatalf("named and skipped: %v", res)
	}
}

// Security safeguards: a parent's delete can't take a locked child, and the
// submitter can't choose themselves as the approver.
func TestApprovalCascadeLockAndChosenApprover(t *testing.T) {
	f := newWriteFixture(t)
	rep, boss := f.newUser("p75c-rep", "Standard User"), f.newUser("p75c-boss", "Standard User")
	installApproval(t, f.readFixture, "Opportunity.Chosen", `<ApprovalProcess xmlns="http://soap.sforce.com/2006/04/metadata">
<active>true</active><allowRecall>false</allowRecall>
<approvalStep><allowDelegate>false</allowDelegate><assignedApprover><approver><type>adhoc</type></approver></assignedApprover><label>Pick</label><name>Pick</name></approvalStep>
<finalApprovalRecordLock>true</finalApprovalRecordLock><finalRejectionRecordLock>false</finalRejectionRecordLock>
<label>Chosen</label><recordEditability>AdminOnly</recordEditability></ApprovalProcess>`, true)
	acct := rep.created("Account", `{"Name":"P75 cascade"}`)
	opp := rep.created("Opportunity", `{"Name":"P75 opp","StageName":"Prospecting","CloseDate":"2031-01-01","AccountId":"`+acct+`"}`)
	if got := approvalError(approve(t, rep, `{"actionType":"Submit","contextId":"`+opp+`","nextApproverIds":["`+rep.user+`"]}`)); got != "INVALID_OPERATION" {
		t.Fatalf("submitter chooses themselves: %s", got)
	}
	if res := approve(t, rep, `{"actionType":"Submit","contextId":"`+opp+`","nextApproverIds":["`+boss.user+`"]}`); res["success"] != true || fmt.Sprint(res["actorIds"]) != "["+boss.user+"]" {
		t.Fatalf("submit with a chosen approver: %v", res)
	}
	if code, body := rep.do("DELETE", "sobjects/Account/"+acct, "", false); code != 400 || !strings.Contains(fmt.Sprint(body), "ENTITY_IS_LOCKED") {
		t.Fatalf("delete the parent of a locked record: %d %v", code, body)
	}
	if got := rep.one("SELECT Id FROM Opportunity WHERE Id = '"+opp+"'", "Id"); got != opp {
		t.Fatalf("locked child gone: %q", got)
	}
	if code, body := f.do("DELETE", "sobjects/Account/"+acct, "", false); code != 204 {
		t.Fatalf("admin deletes the parent: %d %v", code, body)
	}
}
