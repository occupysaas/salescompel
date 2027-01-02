package metadeploy

import (
	"strings"
	"testing"

	"salescompel/internal/mdapi"
)

func (f fixture) otherDeploy() mdapi.DeployResult {
	f.t.Helper()
	return f.files(map[string]string{"objects/Opportunity.object": "<CustomObject>" + fieldXML("Other__c", "Text", "<length>80</length>") + "</CustomObject>"})
}

// makeStale changes a message as an older server does, without a new result.
func (f fixture) makeStale() {
	f.t.Helper()
	f.exec("update sc_setup.workflow_actions set source=$2 where tenant_id=$1 and kind='OutboundMessage'", outboundXML("Sent", "<fields>Gone__c</fields>"))
}

// A rule whose only action is a message that already couldn't be sent has
// nothing to run, and later deploys are not to blame for it.
func TestIdleRuleStopsNoDeploy(t *testing.T) {
	f := setup(t)
	f.expectWorkflow(outboundXML("Sent", "")+wfRule("R", outboundRef), 1, "")
	f.makeStale()
	if r := f.otherDeploy(); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	f.message().expect(t, true, false)
	if n := f.count("select count(*) from sc_setup.workflow_rules where tenant_id=$1 and active"); n != 1 {
		t.Error("the rule is no longer active")
	}
}

// An idle rule still refuses a deploy that breaks its criteria.
func TestIdleRuleKeepsItsCriteria(t *testing.T) {
	f := setup(t)
	if r := f.otherDeploy(); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	f.expectWorkflow(outboundXML("Sent", "")+strings.Replace(wfRule("R", outboundRef), "<formula>TRUE", "<formula>ISBLANK(Other__c)", 1), 1, "")
	f.makeStale()
	r := f.files(map[string]string{"destructiveChangesPost.xml": manifest("CustomField", "Opportunity.Other__c")})
	if r.Success || !strings.Contains(r.ErrorMessage, "(formula-invalid)") {
		t.Fatal(r.Success, r.ErrorMessage)
	}
}

// The same rule with a task still ran, so a deploy that takes the task away is
// refused.
func TestLastRunnableActionIsKept(t *testing.T) {
	f := setup(t)
	task := func(assignee string) string {
		return "<tasks><fullName>Call</fullName><assignedToType>" + assignee + "</assignedToType><dueDateOffset>1</dueDateOffset><notifyAssignee>false</notifyAssignee><priority>Normal</priority><protected>false</protected><status>Not Started</status><subject>Call</subject></tasks>"
	}
	f.expectWorkflow(outboundXML("Sent", "")+task("owner")+wfRule("R", "<actions><type>Task</type><name>Call</name></actions>"+outboundRef), 1, "")
	f.makeStale()
	if r := f.otherDeploy(); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	if r := f.workflowDeploy(task("partnerUser")); r.Success || !strings.Contains(r.ErrorMessage, "(no-runnable-action)") {
		t.Fatal(r.Success, r.ErrorMessage)
	}
}

// A deploy can't bring a message and delete a field that it sends.
func TestCarriedMessageKeepsItsFields(t *testing.T) {
	const field = "Note__c"
	object := "<CustomObject>" + fieldXML(field, "Text", "<length>80</length>") + "</CustomObject>"
	message := outboundXML("Sent", "<fields>"+field+"</fields>")
	for _, stored := range []bool{false, true} {
		f := setup(t)
		if r := f.files(map[string]string{"objects/Opportunity.object": object}); !r.Success {
			t.Fatal(r.ErrorMessage, r.Details)
		}
		if stored {
			if r := f.workflowDeploy(message); !r.Success {
				t.Fatal(outboundTexts(r))
			}
		}
		first := f.message()
		r := f.files(map[string]string{"package.xml": manifestOf("Workflow"), "workflows/Opportunity.workflow": "<Workflow>" + message + "</Workflow>",
			"destructiveChangesPost.xml": manifest("CustomField", "Opportunity."+field)})
		if r.Success || !strings.Contains(r.ErrorMessage, "outbound message Opportunity.Sent of this deploy") || !strings.Contains(r.ErrorMessage, "(outbound-incomplete)") || strings.Contains(r.ErrorMessage, "marker") {
			t.Fatalf("stored %v: %v %s", stored, r.Success, r.ErrorMessage)
		}
		if m := f.message(); m.ID != first.ID || stored != (m.ID != "") {
			t.Fatalf("stored %v: got %+v after %+v", stored, m, first)
		}
	}
}

// An import that gives a message another endpoint, other fields or another user
// to send as turns its switch off, and the warning says which. Any
// other redeploy leaves the switch as it is.
func TestImportOfAnotherEndpointTurnsOff(t *testing.T) {
	same := outboundXML("Sent", "<fields>name</fields><fields>Id</fields><fields>StageName</fields>")
	stored := outboundXML("Sent", "<fields>StageName</fields><fields>Name</fields>")
	more := outboundXML("Sent", "<fields>Name</fields><fields>StageName</fields><fields>Amount</fields>")
	fewer := outboundXML("Sent", "<fields>Name</fields>")
	user := strings.Replace(stored, "sender@example.com", "admin@example.com", 1)
	other := strings.Replace(strings.Replace(stored, "<fullName>Sent", "<fullName>SENT", 1), "example.com/hook", "example.org/hook", 1)
	for name, c := range map[string]struct {
		body string
		held bool
		on   bool
		why  string // The start of the warning, when it isn't the endpoint.
		// before changes the stored state, and pre is deleted first.
		before func(f fixture)
		pre    string
	}{
		"import, same content":   {body: same, held: true, on: true},
		"import, same user":      {body: strings.Replace(stored, "sender@", "Sender@", 1), held: true, on: true},
		"import, one more field": {body: more, held: true, why: "The fields changed"},
		"import, one field less": {body: fewer, held: true, why: "The fields changed"},
		"import, another user":   {body: user, held: true, why: "The user to send as changed"},
		"import, all of it": {body: strings.NewReplacer("example.com/hook", "example.org/hook", "sender@", "admin@").Replace(more), held: true,
			why: "The endpoint and the fields and the user to send as changed, so"},
		"deploy, one more field":   {body: more, on: true, why: "The fields changed"},
		"deploy, another user":     {body: user, on: true, why: "The user to send as changed"},
		"import, another endpoint": {body: other, held: true},
		"deploy, another endpoint": {body: other, on: true},
		// What can't be read may have been any endpoint.
		"import over an unreadable message": {body: same, held: true, why: "The stored message can't be read", before: func(f fixture) {
			f.exec("update sc_setup.workflow_actions set source='<outboundMessages>' where tenant_id=$1 and kind='OutboundMessage'")
		}},
		"import after a delete on the object": {body: other, held: true, pre: "Opportunity.Next"},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			if r := f.workflowDeploy(wfUpdate + stored); !r.Success {
				t.Fatal(outboundTexts(r))
			}
			first := f.message()
			f.queueDeliveries(first.ID, 1)
			if c.before != nil {
				c.before(f)
			}
			files := map[string]string{"package.xml": manifestOf("Workflow"), wfPath: "<Workflow>" + c.body + "</Workflow>"}
			if c.pre != "" {
				files["destructiveChangesPre.xml"] = manifest("WorkflowFieldUpdate", c.pre)
			}
			raw := archive(t, files)
			// The dry run, which speaks for an import, says the same.
			held := checked(t, f.check(raw), "Workflow", "Opportunity").HeldMessages
			if wantHeld := c.body == other || c.before != nil || c.why != ""; (len(held) == 1) != wantHeld {
				t.Errorf("the check names %v as held", held)
			}
			why := c.why
			if why == "" {
				why = "The endpoint changed"
			}
			start := StartDeploy
			if c.held {
				start = StartHeldDeploy
			}
			id, err := start(f.ctx, f.Pool, f.tenant, "fixture", raw, rollbackOnError)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.RunOnceTenant(f.ctx, f.tenant); err != nil {
				t.Fatal(err)
			}
			r, err := DeployStatus(f.ctx, f.Pool, f.tenant, id, true)
			text := outboundTexts(r)
			if err != nil || !r.Success || strings.Contains(text, why) == c.on || strings.Contains(text, "(outbound-held)") == c.on || strings.Contains(text, "marker") {
				t.Fatal(err, r.ErrorMessage, text)
			}
			m := f.message()
			m.expect(t, c.on, true)
			if n := f.count("select count(*) from sc_flow.outbound_deliveries where tenant_id=$1"); m.ID != first.ID || n != 1 {
				t.Errorf("got the id %s after %s, and %d deliveries", m.ID, first.ID, n)
			}
		})
	}
}
