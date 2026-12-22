package platform

import (
	"errors"
	"fmt"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"strings"
	"testing"
)

func TestPersonApprovalLifecycle(t *testing.T) {
	f, rt := personPlatform(t)
	for _, in := range []metadata.FieldInput{{Object: "Contact", Name: "Tier__c", Label: "Tier", Type: "Text", Length: 40}, {Object: "Contact", Name: "Reviewer__c", Label: "Reviewer", Type: "Lookup", ReferenceTo: "User", ChildRelationshipName: "Reviewed__r"}} {
		if _, err := metadata.CreateField(t.Context(), f.s.pool, f.tenant, in); err != nil {
			t.Fatal(err)
		}
	}
	f.sqlAs(`INSERT INTO sc_setup.field_permissions(id,tenant_id,parent_id,sobject_type,field,permissions_read,permissions_edit)
 SELECT 'fp-person',tenant_id,permission_set_id,'Account','Account.PersonEmail',true,true FROM sc_setup.profiles WHERE tenant_id=$1 AND name='Standard User' ON CONFLICT DO NOTHING`, f.tenant)
	rep := f.newUser("person-rep", "Standard User")
	outsider := f.newUser("person-out", "Standard User")
	setOWD(t, f, "Account", "None")
	criterion := func(field, value string) string {
		return "<criteriaItems><field>Account." + field + "</field><operation>equals</operation><value>" + value + "</value></criteriaItems>"
	}
	entry := criterion("RecordTypeId", "Person Account") + criterion("RecordTypeId", "Business Account,Person Account") + criterion("RecordTypeId", "PersonAccount") + criterion("RecordTypeId", rt) + criterion("IsPersonAccount", "true") + criterion("PersonEmail", "ada@example.org") + criterion("Tier__pc", "gold")
	step := strings.NewReplacer("ada@example.org", "pending@example.org", ">Person Account<", ">"+rt[:15]+"<").Replace(entry)
	action := func(tag, name string) string {
		return "<" + tag + "><action><name>" + name + "</name><type>FieldUpdate</type></action></" + tag + ">"
	}
	xml := "<ApprovalProcess><active>true</active><allowRecall>true</allowRecall><recordEditability>AdminOnly</recordEditability><label>Person</label><entryCriteria>" + entry + "</entryCriteria><approvalStep><name>Review</name><label>Review</label><entryCriteria>" + step + "</entryCriteria><assignedApprover><approver><name>Reviewer__pc</name><type>relatedUserField</type></approver></assignedApprover>" + action("approvalActions", "First") + "</approvalStep>" + action("initialSubmissionActions", "Email") + action("finalApprovalActions", "Last") + action("finalRejectionActions", "Rejected") + action("recallActions", "Recall") + "</ApprovalProcess>"
	actions := "<Workflow>"
	for _, u := range [][3]string{{"Email", "PersonEmail", "pending@example.org"}, {"First", "FirstName", "Grace"}, {"Last", "LastName", "Jones"}, {"Rejected", "Tier__pc", "silver"}, {"Recall", "LastName", "Recall"}} {
		actions += fmt.Sprintf("<fieldUpdates><fullName>%s</fullName><field>%s</field><operation>Literal</operation><literalValue>%s</literalValue></fieldUpdates>", u[0], u[1], u[2])
	}
	actions = strings.Replace(actions, "<field>FirstName</field>", "<field>FirstName</field><reevaluateOnChange>true</reevaluateOnChange>", 1)
	actions += "</Workflow>"
	installApprovalActions(t, f.readFixture, "Account.Person", xml, true, actions)
	installReviewWorkflow(t, f.readFixture, "Account", `<rules><fullName>ReviewName</fullName><active>true</active><triggerType>onAllChanges</triggerType>`+criterion("FirstName", "Grace")+`<actions><type>FieldUpdate</type><name>Reviewed</name></actions></rules>`)
	submit := func(id string) map[string]any { return approve(t, rep, `{"actionType":"Submit","contextId":"`+id+`"}`) }
	businessRT := f.one("SELECT Id FROM RecordType WHERE SobjectType='Account' AND DeveloperName='Business_Account'", "Id")
	business := f.created("Account", `{"Name":"Business","RecordTypeId":"`+businessRT+`","OwnerId":"`+rep.user+`"}`)
	if r := submit(business); approvalError(r) != "NO_APPLICABLE_PROCESS" {
		t.Fatal(r)
	}
	for _, mismatch := range []struct{ email, tier string }{{"other@example.org", "gold"}, {"ada@example.org", "bronze"}} {
		id := f.created("Account", fmt.Sprintf(`{"OwnerId":"%s","RecordTypeId":"%s","LastName":"Mismatch","PersonEmail":"%s","Tier__pc":"%s","Reviewer__pc":"%s"}`, rep.user, rt, mismatch.email, mismatch.tier, f.user))
		if r := submit(id); approvalError(r) != "NO_APPLICABLE_PROCESS" {
			t.Fatal(mismatch, r)
		}
	}
	for _, answer := range []string{"Approve", "Reject", "Removed"} {
		id := f.created("Account", fmt.Sprintf(`{"OwnerId":"%s","RecordTypeId":"%s","LastName":"Smith","PersonEmail":"ada@example.org","Tier__pc":"gold","Reviewer__pc":"%s"}`, rep.user, rt, f.user))
		cid := f.one("SELECT PersonContactId FROM Account WHERE Id='"+id+"'", "PersonContactId")
		if r := submit(cid); approvalError(r) != "FIELD_INTEGRITY_EXCEPTION" || !strings.Contains(fmt.Sprint(r), "person account") {
			t.Error(r)
		}
		r := submit(id)
		if r["instanceStatus"] != "Pending" || fmt.Sprint(r["actorIds"]) != "["+f.user+"]" {
			t.Fatal(r)
		}
		inst := r["instanceId"].(string)
		for _, q := range []string{"SELECT Id FROM ProcessInstance WHERE TargetObjectId='" + id + "'", "SELECT Id FROM ProcessInstanceWorkitem WHERE ProcessInstanceId='" + inst + "'", "SELECT Id FROM ProcessInstanceStep WHERE ProcessInstanceId='" + inst + "'"} {
			if len(rep.rows(q)) != 1 || len(outsider.rows(q)) != 0 {
				t.Fatal(q)
			}
		}
		for _, edit := range []struct {
			as               readFixture
			path, body, want string
		}{
			{rep, "Account/" + id, `{"PersonEmail":"bad@example.org"}`, "ENTITY_IS_LOCKED"},
			{rep, "Account/" + id, `{"OwnerId":"` + f.user + `"}`, "ENTITY_IS_LOCKED"},
			{rep, "Contact/" + cid, `{"Email":"bad@example.org"}`, "FIELD_INTEGRITY_EXCEPTION"},
		} {
			code, v := edit.as.do("PATCH", "sobjects/"+edit.path, edit.body, false)
			if code != 400 || !strings.Contains(fmt.Sprint(v), edit.want) {
				t.Errorf("%s: %d %v", edit.body, code, v)
			}
		}
		if code, v := f.do("PATCH", "sobjects/Account/"+id, `{"PersonEmail":"admin@example.org"}`, false); code != 204 || f.one("SELECT Email FROM Contact WHERE Id='"+cid+"'", "Email") != "admin@example.org" {
			t.Error(code, v)
		}
		for _, user := range []string{rep.user, f.user} {
			_, err := convertAs(t, f, user, records.ConvertRequest{ConvertedStatus: "Qualified", LeadID: f.created("Lead", `{"LastName":"Lead","OwnerId":"`+rep.user+`"}`), AccountID: id})
			if user == f.user {
				if err != nil {
					t.Error(err)
				}
				continue
			}
			var api *records.APIError
			if !errors.As(err, &api) || api.Code != "ENTITY_IS_LOCKED" {
				t.Error(err)
			}
		}
		as := f.readFixture
		if answer == "Removed" {
			as = rep
		}
		result := approve(t, as, `{"actionType":"`+answer+`","contextId":"`+workitem(r, 0)+`"}`)
		if result["instanceStatus"] != map[string]string{"Approve": "Approved", "Reject": "Rejected", "Removed": "Removed"}[answer] {
			t.Fatal(result)
		}
		a := personRow(t, f, "SELECT Name,Description,Tier__pc,PersonEmail FROM Account WHERE Id='"+id+"'")
		c := personRow(t, f, "SELECT FirstName,LastName,Tier__c,Email FROM Contact WHERE Id='"+cid+"'")
		if a["PersonEmail"] != "admin@example.org" || c["Email"] != a["PersonEmail"] || a["Tier__pc"] != c["Tier__c"] || answer == "Approve" && (a["Description"] != "Reviewed" || a["Name"] != "Grace Jones" || c["FirstName"] != "Grace" || c["LastName"] != "Jones") || answer == "Reject" && c["Tier__c"] != "silver" || answer == "Removed" && (a["Name"] != "Recall" || c["LastName"] != "Recall") {
			t.Error(a, c)
		}
		if code, v := f.do("DELETE", "sobjects/Account/"+id, "", false); code != 204 {
			t.Fatal(code, v)
		}
		history := "SELECT Id FROM ProcessInstance WHERE TargetObjectId='" + id + "'"
		contact := "SELECT Id FROM Contact WHERE Id='" + cid + "'"
		if len(f.rows(history))+len(f.rows(contact)) != 0 {
			t.Fatal("delete")
		}
		undeleteAs(t, f, id)
		if len(f.rows(history)) != 0 || len(f.rows(contact)) != 1 {
			t.Fatal("undelete")
		}
	}
	businessXML := strings.Replace(xml, entry, criterion("RecordTypeId", "Business_Account"), 1)
	installApprovalActions(t, f.readFixture, "Account.Business", businessXML, true, actions)
	if r := submit(business); approvalError(r) != "INVALID_FIELD_FOR_INSERT_UPDATE" {
		t.Fatal(r)
	}
	if len(f.rows("SELECT Id FROM ProcessInstance WHERE TargetObjectId='"+business+"'")) != 0 {
		t.Fatal("failed action left a request")
	}

	// Let submission succeed and fail the final person field update instead.
	businessXML = strings.Replace(businessXML, action("initialSubmissionActions", "Email"), "", 1)
	businessXML = strings.Replace(businessXML, action("approvalActions", "First"), "", 1)
	businessXML = strings.Replace(businessXML, step, criterion("RecordTypeId", "Business_Account"), 1)
	businessXML = strings.Replace(businessXML, "Reviewer__pc</name><type>relatedUserField", usernameOf(f.readFixture, f.user)+"</name><type>user", 1)
	installApprovalActions(t, f.readFixture, "Account.Business", businessXML, true, actions)
	r := submit(business)
	if r["instanceStatus"] != "Pending" {
		t.Fatal(r)
	}
	item := workitem(r, 0)
	if result := approve(t, f.readFixture, `{"actionType":"Approve","contextId":"`+item+`"}`); approvalError(result) != "INVALID_FIELD_FOR_INSERT_UPDATE" {
		t.Fatal(result)
	}
	if f.one("SELECT Status FROM ProcessInstance WHERE TargetObjectId='"+business+"'", "Status") != "Pending" || len(f.rows("SELECT Id FROM ProcessInstanceWorkitem WHERE Id='"+item+"'")) != 1 {
		t.Fatal("approval did not roll back")
	}
}
