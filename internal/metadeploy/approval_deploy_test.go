package metadeploy

import (
	"strings"
	"testing"

	"salescompel/internal/mdapi"
)

const approvalWorkflowFile = `<Workflow xmlns="http://soap.sforce.com/2006/04/metadata">
<fieldUpdates><fullName>P75_Set</fullName><field>Description</field><operation>Literal</operation><literalValue>Done</literalValue></fieldUpdates>
<tasks><fullName>Call</fullName><assignedToType>owner</assignedToType><subject>Call</subject></tasks>
<alerts><fullName>P75_Mail</fullName></alerts>
</Workflow>`

// approvalFile is an Account process; step holds the approver XML.
func approvalFile(active bool, step, extra string) string {
	a := "false"
	if active {
		a = "true"
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<ApprovalProcess xmlns="http://soap.sforce.com/2006/04/metadata">
    <active>` + a + `</active>
    <allowedSubmitters><type>owner</type></allowedSubmitters>
    <approvalStep><allowDelegate>false</allowDelegate><assignedApprover>` + step + `</assignedApprover><label>One</label><name>One</name></approvalStep>
    <finalApprovalActions><action><name>P75_Set</name><type>FieldUpdate</type></action><action><name>P75_Mail</name><type>Alert</type></action></finalApprovalActions>
    <label>Discount</label>
    <recordEditability>AdminOnly</recordEditability>` + extra + `
</ApprovalProcess>
`
}

func (f fixture) deployApproval(files map[string]string) mdapi.DeployResult {
	f.t.Helper()
	types := []string{"ApprovalProcess"}
	for name := range files {
		if strings.HasPrefix(name, "workflows/") {
			types = append(types, "Workflow")
		}
	}
	files["package.xml"] = manifestOf(types...)
	return f.deploy(archive(f.t, files), rollbackOnError)
}

func (f fixture) approvalState(name string) string {
	f.t.Helper()
	var state, lock string
	if err := f.Pool.QueryRow(f.ctx, "select state,lock_type from sc_setup.process_definitions where tenant_id=$1 and developer_name=$2", f.tenant, name).Scan(&state, &lock); err != nil {
		return "missing"
	}
	return state + "/" + lock
}

func problemsOf(r mdapi.DeployResult) string {
	var out []string
	for _, m := range append(r.Details.ComponentFailures, r.Details.ComponentSuccesses...) {
		if m.Problem != "" {
			out = append(out, m.ProblemType+": "+m.Problem)
		}
	}
	return strings.Join(out, " | ")
}

// D75-02 to D75-05: deploy, warnings, inactive storage, retrieve, delete.
func TestDeployApprovalProcess(t *testing.T) {
	f := setup(t)
	_, boss := f.leadUser("Standard User")
	userStep := `<approver><name>` + boss + `</name><type>user</type></approver>`
	file := approvalFile(true, userStep, "<initialSubmissionActions><action><name>Call</name><type>Task</type></action></initialSubmissionActions>")
	r := f.deployApproval(map[string]string{"workflows/Account.workflow": approvalWorkflowFile, "approvalProcesses/Account.Discount.approvalProcess": file})
	if !r.Success || f.approvalState("Discount") != "Active/Admin" {
		t.Fatalf("deploy: %s, %s", problemsOf(r), f.approvalState("Discount"))
	}
	if p := problemsOf(r); !strings.Contains(p, "approval-action-not-run") {
		t.Fatalf("alert warning: %s", p)
	}
	a, rr := f.retrieve(member("ApprovalProcess", "Account.Discount"))
	if got := string(a.Files["approvalProcesses/Account.Discount.approvalProcess"]); got != file {
		t.Fatalf("retrieve: %v\n%s", rr.Messages, got)
	}

	// Refusals.
	for name, c := range map[string]struct{ file, want string }{
		"missing action":          {strings.Replace(file, "P75_Set", "P75_Nope", 1), "no WorkflowFieldUpdate named Account.P75_Nope"},
		"no label":                {strings.Replace(file, "<label>Discount</label>", "", 1), "Required field is missing: label"},
		"reject first":            {strings.Replace(file, "<name>One</name>", "<name>One</name><rejectBehavior><type>RejectRequest</type></rejectBehavior>", 1), "rejectBehavior is not allowed on the first step"},
		"both criteria":           {approvalFile(true, userStep, `<entryCriteria><formula>TRUE</formula><criteriaItems><field>Account.Name</field><operation>equals</operation><value>x</value></criteriaItems></entryCriteria>`), "not both"},
		"bad formula":             {approvalFile(true, userStep, `<entryCriteria><formula>Nope__c = 1</formula></entryCriteria>`), "entryCriteria"},
		"changed when was active": {strings.Replace(file, "<name>One</name>", "<name>Two</name>", 1), "can't be added, deleted or reordered"},
	} {
		r := f.deployApproval(map[string]string{"approvalProcesses/Account.Discount.approvalProcess": c.file})
		if r.Success || !strings.Contains(problemsOf(r), c.want) {
			t.Fatalf("%s: %v %s", name, r.Success, problemsOf(r))
		}
	}

	// A user the org lacks: stored inactive, as a load deploys before users.
	missing := strings.Replace(approvalFile(true, `<approver><name>nobody@example.invalid</name><type>user</type></approver>`, ""), "Discount", "Later", 1)
	r = f.deployApproval(map[string]string{"approvalProcesses/Account.Later.approvalProcess": missing})
	if !r.Success || f.approvalState("Later") != "Inactive/Admin" || !strings.Contains(problemsOf(r), "approval-users-missing") {
		t.Fatalf("missing user: %v %s %s", r.Success, problemsOf(r), f.approvalState("Later"))
	}

	// A queue approver deploys, with a warning, and the process stays inactive.
	queue := approvalFile(true, `<approver><name>Some_Queue</name><type>queue</type></approver>`, "")
	r = f.deployApproval(map[string]string{"approvalProcesses/Account.Queued.approvalProcess": strings.Replace(queue, "Discount", "Queued", 1)})
	if !r.Success || f.approvalState("Queued") != "Inactive/Admin" || !strings.Contains(problemsOf(r), "approval-approver-unsupported") {
		t.Fatalf("queue: %v %s %s", r.Success, problemsOf(r), f.approvalState("Queued"))
	}

	for mode, want := range map[string]string{"Unanimous": "Inactive/Admin", "FirstResponse": "Active/Admin"} {
		mixed := strings.Replace(queue, "</assignedApprover>", userStep+"<whenMultipleApprovers>"+mode+"</whenMultipleApprovers></assignedApprover>", 1)
		r = f.deployApproval(map[string]string{"approvalProcesses/Account." + mode + ".approvalProcess": mixed})
		if !r.Success || f.approvalState(mode) != want || !strings.Contains(problemsOf(r), "approval-approver-unsupported") {
			t.Errorf("%s: %s %s", mode, f.approvalState(mode), problemsOf(r))
		}
	}
	for _, action := range []struct{ kind, name string }{{"WorkflowTask", "Account.Call"}, {"WorkflowFieldUpdate", "Account.P75_Set"}} {
		drop := mdapi.Package{Types: []mdapi.PackageType{{Name: action.kind, Members: []string{action.name}}}}
		r = f.deploy(archive(t, map[string]string{"destructiveChanges.xml": string(drop.Marshal()), "package.xml": manifestOf()}), rollbackOnError)
		if r.Success || !strings.Contains(problemsOf(r), "approval process") {
			t.Errorf("drop action: %v %s", r.Success, problemsOf(r))
		}
	}
	// Destructive changes delete it; with a request it can't go.
	p := mdapi.Package{Types: []mdapi.PackageType{{Name: "ApprovalProcess", Members: []string{"Account.Queued"}}}}
	files := map[string]string{"destructiveChanges.xml": string(p.Marshal()), "package.xml": manifestOf()}
	if r = f.deploy(archive(t, files), rollbackOnError); !r.Success || f.approvalState("Queued") != "missing" {
		t.Fatalf("delete: %s %s", problemsOf(r), f.approvalState("Queued"))
	}
	var def string
	if err := f.Pool.QueryRow(f.ctx, "select id from sc_setup.approval_processes where tenant_id=$1 and name='Discount'", f.tenant).Scan(&def); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Pool.Exec(f.ctx, `insert into sc_setup.process_instance_rows(tenant_id,id,process_definition_id,target_object_id,status,locked,created_date,created_by_id,last_modified_date,last_modified_by_id,system_modstamp)
 values($1,'04g000000000001AAA',$2,'001000000000001AAA','Approved',false,now(),'005000000000001AAA',now(),'005000000000001AAA',now())`, f.tenant, def); err != nil {
		t.Fatal(err)
	}
	p.Types[0].Members = []string{"Account.Discount"}
	files = map[string]string{"destructiveChanges.xml": string(p.Marshal()), "package.xml": manifestOf()}
	if r = f.deploy(archive(t, files), rollbackOnError); r.Success || !strings.Contains(problemsOf(r), "has approval requests") {
		t.Fatalf("delete with requests: %v %s", r.Success, problemsOf(r))
	}
}
