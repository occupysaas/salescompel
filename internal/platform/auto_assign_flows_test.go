package platform

import (
	"strings"
	"testing"
)

// Lead assignment rules beside the record-triggered flows of Plans 65-69.

// TestAfterSaveFlowSeesAssignedOwner: assignment rules run before the
// after-save flows, so a flow's $Record has the owner the rule set and its
// $Record__Prior the owner before the save.
func TestAfterSaveFlowSeesAssignedOwner(t *testing.T) {
	f := newAssignHTTP(t)
	id := f.postLead("Assign Flow", "Other", hdr("FALSE"))
	f.wantLeadOwner("created with FALSE", "Assign Flow", f.user)
	installAfterSaveFlow(t, f.readFixture, "Lead", "<recordCreates><name>Step</name><object>Task</object>"+
		"<inputAssignments><field>WhoId</field><value><elementReference>$Record.Id</elementReference></value></inputAssignments>"+
		"<inputAssignments><field>Subject</field><value><elementReference>$Record.OwnerId</elementReference></value></inputAssignments>"+
		"<inputAssignments><field>Description</field><value><elementReference>$Record__Prior.OwnerId</elementReference></value></inputAssignments>"+
		"</recordCreates>")
	// R1 gives A for Web.
	if code, out := f.assignDo("PATCH", "sobjects/Lead/"+id, `{"LeadSource":"Web"}`, nil); code != 204 {
		t.Fatalf("PATCH: %d %v", code, out)
	}
	f.wantLeadOwner("PATCH without header", "Assign Flow", f.ua.user)
	rows := f.rows("SELECT Subject, Description FROM Task WHERE WhoId = '" + id + "'")
	if len(rows) != 1 {
		t.Fatalf("tasks on the lead: %v", rows)
	}
	task := rows[0].(map[string]any)
	if task["Subject"] != f.ua.user || task["Description"] != f.user {
		t.Fatalf("flow saw $Record.OwnerId %v and $Record__Prior.OwnerId %v, want %s and %s",
			task["Subject"], task["Description"], f.ua.user, f.user)
	}
}

// TestAutoAssignCompositeSecondSave: one Composite request is one save unit,
// so a second save of a Lead created earlier in it is a recursive save and
// runs no assignment rule (G76-14, G69-08); the same PATCH of a Lead saved
// before the request assigns.
func TestAutoAssignCompositeSecondSave(t *testing.T) {
	f := newAssignHTTP(t)
	composite := func(subs ...string) {
		t.Helper()
		code, out := f.assignDo("POST", "composite", `{"allOrNone":true,"compositeRequest":[`+strings.Join(subs, ",")+`]}`, nil)
		if code != 200 {
			t.Fatalf("composite: %d %v", code, out)
		}
		for _, r := range out.(map[string]any)["compositeResponse"].([]any) {
			if c := r.(map[string]any)["httpStatusCode"].(float64); c >= 300 {
				t.Fatalf("subrequest failed: %v", r)
			}
		}
	}
	toWeb := func(id string) string {
		return `{"method":"PATCH","url":"/services/data/v65.0/sobjects/Lead/` + id + `","referenceId":"again","body":{"LeadSource":"Web"}}`
	}
	wantWeb := func(company string) {
		t.Helper()
		if got := f.one("SELECT LeadSource FROM Lead WHERE Company = '"+company+"'", "LeadSource"); got != "Web" {
			t.Fatalf("%s: LeadSource %q, want Web", company, got)
		}
	}

	// Control: a Lead saved before the request is assigned by a Composite PATCH.
	const before = "Assign Composite Before"
	id := f.postLead(before, "Other", hdr("FALSE"))
	composite(toWeb(id))
	wantWeb(before)
	f.wantLeadOwner("Composite PATCH of an earlier Lead", before, f.ua.user)

	const twice = "Assign Composite Twice"
	composite(`{"method":"POST","url":"/services/data/v65.0/sobjects/Lead","referenceId":"lead","body":{`+leadFields(twice, "Other")+`}}`,
		toWeb("@{lead.id}"))
	wantWeb(twice)
	// The create assigned B (R1's catch-all); the PATCH to Web would give A.
	f.wantLeadOwner("second save in one Composite request", twice, f.ub.user)
}
