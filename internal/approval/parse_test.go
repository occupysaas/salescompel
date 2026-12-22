package approval

import (
	"strings"
	"testing"
)

const sample = `<?xml version="1.0" encoding="UTF-8"?>
<ApprovalProcess xmlns="http://soap.sforce.com/2006/04/metadata">
 <active>true</active><allowRecall>true</allowRecall>
 <allowedSubmitters><type>owner</type></allowedSubmitters>
 <allowedSubmitters><submitter>Sales</submitter><type>role</type></allowedSubmitters>
 <approvalStep><allowDelegate>false</allowDelegate>
  <approvalActions><action><name>T1</name><type>Task</type></action></approvalActions>
  <assignedApprover><approver><type>adhoc</type></approver></assignedApprover>
  <label>Step1</label><name>Step1</name></approvalStep>
 <approvalStep><allowDelegate>true</allowDelegate>
  <assignedApprover><approver><name>Owner_Field__c</name><type>relatedUserField</type></approver><approver><name>Q</name><type>queue</type></approver>
   <whenMultipleApprovers>FirstResponse</whenMultipleApprovers></assignedApprover>
  <entryCriteria><formula>Amount > 10</formula></entryCriteria><ifCriteriaNotMet>ApproveRecord</ifCriteriaNotMet>
  <label>Step 2</label><name>Step2</name><rejectBehavior><type>BackToPrevious</type></rejectBehavior></approvalStep>
 <entryCriteria><booleanFilter>1 OR 2</booleanFilter>
  <criteriaItems><field>Opportunity.Amount</field><operation>greaterThan</operation><value>5</value></criteriaItems>
  <criteriaItems><field>Opportunity.Name</field><operation>equals</operation><value>X</value></criteriaItems></entryCriteria>
 <finalApprovalRecordLock>true</finalApprovalRecordLock>
 <label>Deal desk</label><processOrder>2</processOrder>
 <recallActions><action><name>U1</name><type>FieldUpdate</type></action></recallActions>
 <recordEditability>AdminOrCurrentApprover</recordEditability>
</ApprovalProcess>`

func TestParseApprovalProcess(t *testing.T) {
	p, err := Parse("Opportunity.Deal_Desk", []byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if p.Object != "Opportunity" || p.Name != "Deal_Desk" || p.Label != "Deal desk" || !p.Active || !p.AllowRecall || p.Order != 2 ||
		!p.FinalApprovalLock || p.FinalRejectionLock || p.Editability != AdminOrCurrentApprover || len(p.Submitters) != 2 || p.Submitters[1].Submitter != "Sales" {
		t.Fatalf("%+v", p)
	}
	if len(p.Entry.Items) != 2 || p.Entry.BooleanFilter != "1 OR 2" || len(p.Steps) != 2 {
		t.Fatalf("%+v", p)
	}
	s := p.Steps[1]
	if !s.FirstResponse() || s.RejectBehavior != "BackToPrevious" || s.IfCriteriaNotMet != "ApproveRecord" || s.Entry.Formula != "Amount > 10" || len(s.Approvers) != 2 || s.Approvers[0].Type != "relatedUserField" {
		t.Fatalf("%+v", s)
	}
	if got := len(p.Actions()); got != 2 {
		t.Fatalf("actions %d", got)
	}
	if p.Shape() != "Step1||;Step2|BackToPrevious|ApproveRecord;" {
		t.Fatal(p.Shape())
	}
}

func TestParseApprovalRefusals(t *testing.T) {
	for want, file := range map[string]string{
		"not Object.ProcessName":                         "",
		"Required field is missing: active":              strings.Replace(sample, "<active>true</active>", "", 1),
		"recordEditability":                              strings.Replace(sample, "AdminOrCurrentApprover", "Anyone", 1),
		"not a submitter type":                           strings.Replace(sample, "<type>owner</type>", "<type>nobody</type>", 1),
		"Required field is missing: rejectBehavior":      strings.Replace(sample, "<rejectBehavior><type>BackToPrevious</type></rejectBehavior>", "", 1),
		"RejectRecord is allowed only on the first step": strings.Replace(sample, "ApproveRecord", "RejectRecord", 1),
		"is used twice":                                  strings.Replace(sample, "<name>Step2</name>", "<name>step1</name>", 1),
		"valueField":                                     strings.Replace(sample, "<value>X</value>", "<valueField>Opportunity.Id</valueField>", 1),
		"not a valid step name":                          strings.Replace(sample, "<name>Step1</name>", "<name>Step__1</name>", 1),
		"expected an ApprovalProcess root":               "<Workflow/>",
	} {
		name := "Opportunity.Deal_Desk"
		if file == "" {
			name, file = "Deal_Desk", sample
		}
		if _, err := Parse(name, []byte(file)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}
