package metadeploy

import (
	"salescompel/internal/metadata"
	"strings"
	"testing"
)

func TestPersonApprovalDeploy(t *testing.T) {
	f := setup(t)
	_, boss := f.leadUser("Standard User")
	deploy := func(name, step string) string {
		file := approvalFile(true, step, "<entryCriteria><criteriaItems><field>Account.RecordTypeId</field><operation>equals</operation><value>PersonAccount</value></criteriaItems><criteriaItems><field>Account.PersonEmail</field><operation>equals</operation><value>a@example.org</value></criteriaItems></entryCriteria>")
		file = strings.Replace(file, "<action><name>P75_Mail</name><type>Alert</type></action>", "", 1)
		r := f.deployApproval(map[string]string{"workflows/Account.workflow": approvalWorkflowFile, "approvalProcesses/Account." + name + ".approvalProcess": file})
		if !r.Success {
			t.Fatal(problemsOf(r))
		}
		return problemsOf(r)
	}
	user := "<approver><name>" + boss + "</name><type>user</type></approver>"
	if p := deploy("Disabled", user); !strings.Contains(p, "PersonEmail") || !strings.Contains(p, "approval-criteria-unsupported") || f.approvalState("Disabled") != "Inactive/Admin" {
		t.Fatal(p)
	}
	if err := metadata.EnablePersonAccounts(f.ctx, f.Pool, f.tenant); err != nil {
		t.Fatal(err)
	}
	if f.approvalState("Disabled") != "Inactive/Admin" {
		t.Fatal("activated on enable")
	}
	if _, err := metadata.CreateField(f.ctx, f.Pool, f.tenant, metadata.FieldInput{Object: "Contact", Name: "Reviewer__c", Label: "Reviewer", Type: "Lookup", ReferenceTo: "User", ChildRelationshipName: "Reviewed__r"}); err != nil {
		t.Fatal(err)
	}
	if p := deploy("Enabled", "<approver><name>Reviewer__pc</name><type>relatedUserField</type></approver>"); p != "" || f.approvalState("Enabled") != "Active/Admin" {
		t.Fatal(p)
	}
}
