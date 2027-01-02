package metadeploy

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

// The marker is in the endpoint only, so that no text of a deploy may hold it.
const outboundEndpoint = "https://example.com/hook?token=marker"
const outboundRef = "<actions><type>OutboundMessage</type><name>Sent</name></actions>"

func outboundXML(name, fields string) string {
	return "<outboundMessages><fullName>" + name + "</fullName><apiVersion>65.0</apiVersion><endpointUrl>" + outboundEndpoint + "</endpointUrl>" + fields +
		"<includeSessionId>false</includeSessionId><integrationUser>sender@example.com</integrationUser><name>Sent</name><protected>false</protected></outboundMessages>"
}

type messageState struct {
	ID, Name string
	Sending  bool
	Runs     *bool
}

// message returns the one row of the tenant, or a zero value.
func (f fixture) message() messageState {
	f.t.Helper()
	rows, err := f.Pool.Query(f.ctx, "select id,name,sending,runs from sc_flow.outbound_messages where tenant_id=$1", f.tenant)
	if err != nil {
		f.t.Fatal(err)
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[messageState])
	if err != nil || len(all) > 1 {
		f.t.Fatal(all, err)
	}
	if len(all) == 0 {
		return messageState{}
	}
	return all[0]
}

func (f fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.Pool.Exec(f.ctx, sql, append([]any{f.tenant}, args...)...); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) queueDeliveries(message string, n int) {
	f.t.Helper()
	for i := range n {
		f.exec("insert into sc_flow.outbound_deliveries(tenant_id,id,message_id,record_id,expires_at) values($1,$2,$3,'006000000000001AAA',now()+interval '1 day')",
			fmt.Sprintf("04l%012dAAA", i), message)
	}
}

func outboundTexts(r mdapi.DeployResult) string {
	return r.ErrorMessage + strings.Join(problems(messages(r, "Workflow", "Opportunity"), "Error"), " ") + strings.Join(problems(messages(r, "Workflow", "Opportunity"), "Warning"), " ")
}

func (m messageState) expect(t *testing.T, sending, runs bool) {
	t.Helper()
	if m.ID == "" || m.Sending != sending || m.Runs == nil || *m.Runs != runs {
		t.Fatalf("got the row %+v, want sending %v and runs %v", m, sending, runs)
	}
}

func TestOutboundFileChecks(t *testing.T) {
	f := setup(t)
	good := outboundXML("Sent", "<fields>Id</fields><fields>Name</fields>")
	bad := map[string]string{
		"no user":       strings.Replace(good, "<integrationUser>sender@example.com</integrationUser>", "", 1),
		"no such field": outboundXML("Sent", "<fields>Gone__c</fields>"),
		"user in URL":   strings.Replace(good, "https://", "https://marker:marker@", 1),
		"unreadable":    strings.Replace(good, "<protected>false", "<protected>no", 1),
	}
	refused := func(when string) {
		t.Helper()
		for name, body := range bad {
			r := f.workflowDeploy(wfUpdate + body)
			text := outboundTexts(r)
			if r.Success || !strings.Contains(text, "Outbound message Sent: ") || !strings.Contains(text, "(outbound-incomplete)") || strings.Contains(text, "marker") {
				t.Errorf("%s, %s: %v %s", name, when, r.Success, text)
			}
		}
	}
	refused("not stored")
	if f.message().ID != "" {
		t.Error("a refused file left a row")
	}
	if r := f.workflowDeploy(good); !r.Success || outboundTexts(r) != "" {
		t.Fatal(outboundTexts(r))
	}
	first := f.message()
	first.expect(t, true, true)
	refused("stored")
	// A stored message keeps its row, in another case too.
	r := f.workflowDeploy(strings.Replace(outboundXML("SENT", ""), "https://", "http://", 1) + strings.Replace(wfRule("R", outboundRef), "Sent<", "sent<", 1))
	text := outboundTexts(r)
	if !r.Success || !strings.Contains(text, "(outbound-plain-http)") || strings.Contains(text, "outbound-held") || strings.Contains(text, "marker") {
		t.Fatal(r.Success, text)
	}
	if m := f.message(); m.ID != first.ID || m.Name != "SENT" || !m.Sending {
		t.Fatalf("got %+v after %+v", m, first)
	}
	if n := f.count("select count(*) from sc_setup.workflow_rules where tenant_id=$1 and active"); n != 1 {
		t.Error("a message that can be sent does not make the rule run")
	}
	// The switch is the administrator's.
	f.exec("update sc_flow.outbound_messages set sending=false where tenant_id=$1")
	r = f.workflowDeploy(strings.Replace(good, "<includeSessionId>false", "<includeSessionId>true", 1))
	if text = outboundTexts(r); !r.Success || !strings.Contains(text, "(outbound-session-ignored)") || !strings.Contains(text, "(outbound-held)") || strings.Contains(text, "marker") {
		t.Fatal(r.Success, text)
	}
	f.message().expect(t, false, true)
}

func TestOutboundUnsupportedField(t *testing.T) {
	f := setup(t)
	if r := f.files(map[string]string{"objects/Opportunity.object": "<CustomObject>" + fieldXML("Place__c", "Location", "<scale>2</scale><displayLocationInDecimal>true</displayLocationInDecimal>") + "</CustomObject>"}); !r.Success {
		t.Fatal(r.Details)
	}
	unsendable := outboundXML("Sent", "<fields>Place__c</fields>")
	c := checked(t, f.check(archive(t, map[string]string{"package.xml": manifestOf("Workflow"), wfPath: "<Workflow>" + unsendable + "</Workflow>"})), "Workflow", "Opportunity")
	if len(c.UnsentMessages) != 1 || c.UnsentMessages[0] != "Sent" || len(c.HeldMessages) != 0 {
		t.Errorf("the check names %v as unsent and %v as held", c.UnsentMessages, c.HeldMessages)
	}
	r := f.workflowDeploy(unsendable)
	if text := outboundTexts(r); !r.Success || !strings.Contains(text, "(outbound-field-unsupported)") {
		t.Fatal(r.Success, text)
	}
	f.message().expect(t, true, false)
	f.expectWorkflow(wfUpdate+wfRule("R", wfRef+outboundRef), 1, "Workflow rule R: Sent: ")
	// It couldn't be sent before, so another deploy is not refused.
	if r = f.workflowDeploy(unsendable); !r.Success {
		t.Fatal(outboundTexts(r))
	}
	// A standard field that isn't modeled here doesn't refuse the file either.
	r = f.workflowDeploy(outboundXML("Sent", "<fields>LastActivityDate</fields>"))
	if text := outboundTexts(r); !r.Success || !strings.Contains(text, "(outbound-field-unsupported)") {
		t.Fatal(r.Success, text)
	}
	// Once it can be sent, the active rule holds it.
	if r = f.workflowDeploy(outboundXML("Sent", "")); !r.Success {
		t.Fatal(outboundTexts(r))
	}
	r = f.workflowDeploy(unsendable)
	if r.Success || !strings.Contains(r.ErrorMessage, "outbound message Opportunity.Sent, which the active workflow rule R uses") {
		t.Fatal(r.Success, r.ErrorMessage)
	}
	f.message().expect(t, true, true)
}

func TestDeletedFieldStopsMessage(t *testing.T) {
	for _, active := range []bool{true, false} {
		t.Run(fmt.Sprint("active ", active), func(t *testing.T) {
			f := setup(t)
			gone := strings.ReplaceAll(outboundXML("Sent", ""), "Sent<", "Gone<")
			if r := f.files(map[string]string{"objects/Opportunity.object": "<CustomObject>" + fieldXML("Note__c", "Text", "<length>80</length>") + "</CustomObject>"}); !r.Success {
				t.Fatal(r.Details)
			}
			rule := strings.Replace(wfRule("R", wfRef+outboundRef), "<active>true", fmt.Sprintf("<active>%v", active), 1)
			if r := f.workflowDeploy(wfUpdate + outboundXML("Sent", "<fields>Note__c</fields>") + rule); !r.Success {
				t.Fatal(outboundTexts(r))
			}
			if active {
				// A delete in the refused deploy must not say that it took deliveries.
				if r := f.workflowDeploy(gone); !r.Success {
					t.Fatal(outboundTexts(r))
				}
				f.exec("insert into sc_flow.outbound_deliveries(tenant_id,id,message_id,record_id,expires_at) select $1,'04l000000000001AAA',id,'006000000000001AAA',now()+interval '1 day' from sc_flow.outbound_messages where tenant_id=$1 and name='Gone'")
				p := mdapi.Package{Types: []mdapi.PackageType{{Name: "CustomField", Members: []string{"Opportunity.Note__c"}}, {Name: "WorkflowOutboundMessage", Members: []string{"Opportunity.Gone"}}}}
				r := f.files(map[string]string{"destructiveChangesPost.xml": string(p.Marshal())})
				if text := problemsOf(r); r.Success || !strings.Contains(r.ErrorMessage, "outbound message Opportunity.Sent") || strings.Contains(text, "deliver") {
					t.Fatal(r.Success, r.ErrorMessage, text)
				}
				if n := f.count("select count(*) from sc_flow.outbound_deliveries where tenant_id=$1"); n != 1 {
					t.Fatal("the refused deploy deleted the delivery")
				}
				f.exec("delete from sc_setup.workflow_actions where tenant_id=$1 and name='Gone'")
				f.exec("delete from sc_flow.outbound_messages where tenant_id=$1 and name='Gone'")
			}
			r := f.files(map[string]string{"destructiveChangesPost.xml": manifest("CustomField", "Opportunity.Note__c")})
			if r.Success == active || active && !strings.Contains(r.ErrorMessage, "outbound message Opportunity.Sent") {
				t.Fatal(r.Success, r.ErrorMessage)
			}
			f.message().expect(t, true, active)
		})
	}
}

// storeMessage writes a message as a server before Plan 98 stored it, without
// a row in outbound_messages.
func (f fixture) storeMessage(source string) {
	f.t.Helper()
	f.exec(`insert into sc_setup.workflow_actions(tenant_id,sobject_type,kind,name,payload,source) values($1,'Opportunity','OutboundMessage','Sent','{"Name":"Sent","Type":"OutboundMessage"}',$2)`, source)
}

func TestStoredMessageStaysOff(t *testing.T) {
	f := setup(t)
	f.storeMessage(outboundXML("Sent", ""))
	r := f.workflowDeploy(outboundXML("Sent", ""))
	if text := outboundTexts(r); !r.Success || !strings.Contains(text, "(outbound-held)") {
		t.Fatal(r.Success, text)
	}
	f.message().expect(t, false, true)
}

func TestIncompleteStoredMessageStopsNoDeploy(t *testing.T) {
	f := setup(t)
	f.storeMessage("<outboundMessages><fullName>Sent</fullName></outboundMessages>")
	f.exec("insert into sc_flow.outbound_messages(tenant_id,id,sobject_type,name,sending) values($1,'04k000000000001AAA','Opportunity','Sent',false)")
	f.expectWorkflow(wfUpdate+wfRule("R", wfRef+outboundRef), 1, "(outbound-incomplete)")
	if r := f.files(map[string]string{"objects/Opportunity.object": "<CustomObject>" + fieldXML("Other__c", "Text", "<length>80</length>") + "</CustomObject>"}); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	f.message().expect(t, false, false)
}

// An older server can make a message unsendable and leave runs true. Later
// deploys are not to blame.
func TestStaleResultStopsNoDeploy(t *testing.T) {
	f := setup(t)
	if r := f.workflowDeploy(wfUpdate + outboundXML("Sent", "") + wfRule("R", wfRef+outboundRef)); !r.Success {
		t.Fatal(outboundTexts(r))
	}
	f.exec("update sc_setup.workflow_actions set source=$2 where tenant_id=$1 and kind='OutboundMessage'", outboundXML("Sent", "<fields>Gone__c</fields>"))
	f.message().expect(t, true, true)
	if r := f.files(map[string]string{"objects/Opportunity.object": "<CustomObject>" + fieldXML("Other__c", "Text", "<length>80</length>") + "</CustomObject>"}); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	f.message().expect(t, true, false)
}

// The row of a message that an older server deleted goes at the next start and
// with the next deploy, before the message can come back.
func TestOrphanedMessageRowGoes(t *testing.T) {
	for _, way := range []string{"start", "deploy"} {
		t.Run(way, func(t *testing.T) {
			f := setup(t)
			if r := f.workflowDeploy(outboundXML("Sent", "")); !r.Success {
				t.Fatal(outboundTexts(r))
			}
			f.queueDeliveries(f.message().ID, 1)
			f.exec("delete from sc_setup.workflow_actions where tenant_id=$1")
			if way == "start" {
				if err := CheckTenantMessages(f.ctx, f.Pool, f.tenant); err != nil {
					t.Fatal(err)
				}
			} else if r := f.files(map[string]string{"objects/Opportunity.object": "<CustomObject>" + fieldXML("Other__c", "Text", "<length>80</length>") + "</CustomObject>"}); !r.Success {
				t.Fatal(r.ErrorMessage)
			}
			if n := f.count("select count(*) from sc_flow.outbound_deliveries where tenant_id=$1"); f.message().ID != "" || n != 0 {
				t.Fatalf("left %+v and %d deliveries", f.message(), n)
			}
		})
	}
}

func TestCheckStoredMessages(t *testing.T) {
	f := setup(t)
	f.storeMessage(outboundXML("Sent", "<fields>Name</fields>"))
	f.exec("insert into sc_flow.outbound_messages(tenant_id,id,sobject_type,name,sending) values($1,'04k000000000001AAA','Opportunity','Sent',false)")
	revision := func() int { return f.count("select revision from sc_catalog.revisions where tenant_id=$1") }
	start := revision()
	for range 2 {
		if err := CheckStoredMessages(f.ctx, f.Pool, t.Logf); err != nil {
			t.Fatal(err)
		}
		f.message().expect(t, false, true)
	}
	if got := revision(); got != start+1 {
		t.Errorf("the revision went from %d to %d, want one step", start, got)
	}
}

func outboundZip(t *testing.T) []byte {
	return archive(t, map[string]string{"package.xml": manifestOf("Workflow"), wfPath: "<Workflow>" + outboundXML("Sent", "") + "</Workflow>"})
}

// An engine that didn't queue the job runs it, and still holds the message.
func TestQueuedJobIsHeld(t *testing.T) {
	for _, way := range []string{"held", "older server"} {
		t.Run(way, func(t *testing.T) {
			f := setup(t)
			var id string
			if way == "held" {
				var err error
				if id, err = StartHeldDeploy(f.ctx, f.Pool, f.tenant, "fixture", outboundZip(t), rollbackOnError); err != nil {
					t.Fatal(err)
				}
			} else {
				id = strings.Replace(f.tenant, "deploy", "0Af", 1)
				f.exec("insert into sc_setup.metadata_jobs(id,tenant_id,kind,created_by,status,options,zip) values($2,$1,'deploy','fixture','Pending','{}',$3)", id, outboundZip(t))
			}
			other := &Engine{Pool: f.Pool}
			if ran, err := other.RunOnceTenant(f.ctx, f.tenant); !ran || err != nil {
				t.Fatal(ran, err)
			}
			r, err := DeployStatus(f.ctx, f.Pool, f.tenant, id, true)
			if err != nil || !r.Success || !strings.Contains(outboundTexts(r), "(outbound-held)") {
				t.Fatal(err, r.ErrorMessage, outboundTexts(r))
			}
			f.message().expect(t, false, true)
		})
	}
}

// A message that wasn't stored before the merge never takes over a row that an
// older server left.
func TestRecreatedMessageStartsAnew(t *testing.T) {
	const left = "04k000000000001AAA"
	for _, way := range []string{"deploy", "held job", "file from before Plan 73", "unreadable earlier file"} {
		t.Run(way, func(t *testing.T) {
			f := setup(t)
			f.exec("insert into sc_flow.outbound_messages(tenant_id,id,sobject_type,name,sending,runs) values($1,$2,'opportunity','SENT',true,true)", left)
			f.queueDeliveries(left, 2)
			start := StartDeploy
			switch way {
			case "held job":
				start = StartHeldDeploy
			case "file from before Plan 73":
				f.seedWorkflowFile("Opportunity", "<Workflow>"+outboundXML("Sent", "")+"</Workflow>")
			case "unreadable earlier file":
				f.seedWorkflowFile("Opportunity", "<Workflow><outboundMessages>")
			}
			id, err := start(f.ctx, f.Pool, f.tenant, "fixture", outboundZip(t), rollbackOnError)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.RunOnceTenant(f.ctx, f.tenant); err != nil {
				t.Fatal(err)
			}
			r, err := DeployStatus(f.ctx, f.Pool, f.tenant, id, true)
			if on := way == "deploy"; err != nil || !r.Success || strings.Contains(outboundTexts(r), "(outbound-held)") == on {
				t.Fatal(err, r.ErrorMessage, outboundTexts(r))
			}
			m := f.message()
			m.expect(t, way == "deploy", true)
			if n := f.count("select count(*) from sc_flow.outbound_deliveries where tenant_id=$1"); m.ID == left || n != 0 {
				t.Errorf("the new message has the id %s and %d deliveries", m.ID, n)
			}
		})
	}
}

func TestDeletedMessageTakesItsRows(t *testing.T) {
	for _, way := range []string{"message", "file", "object"} {
		t.Run(way, func(t *testing.T) {
			f := setup(t)
			if r := f.workflowDeploy(outboundXML("Sent", "")); !r.Success {
				t.Fatal(outboundTexts(r))
			}
			first := f.message()
			f.queueDeliveries(first.ID, 2)
			kind, name := "WorkflowOutboundMessage", "Opportunity.Sent"
			if way == "file" {
				kind, name = "Workflow", "Opportunity"
			}
			if way == "object" {
				if err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
					changed, err := metadata.ClearWorkflowTx(f.ctx, tx, f.tenant, "opportunity")
					if !changed {
						t.Error("nothing changed")
					}
					return err
				}); err != nil {
					t.Fatal(err)
				}
			} else {
				r := f.files(map[string]string{"destructiveChangesPost.xml": manifest(kind, name)})
				if got := problems(messages(r, kind, name), "Info"); !r.Success || len(got) != 1 || got[0] != "2 outbound message deliveries were deleted too." {
					t.Fatal(r.Success, r.ErrorMessage, got)
				}
			}
			if n := f.count("select count(*) from sc_flow.outbound_deliveries where tenant_id=$1"); f.message().ID != "" || n != 0 {
				t.Fatalf("left %+v and %d deliveries", f.message(), n)
			}
			if r := f.workflowDeploy(outboundXML("Sent", "")); !r.Success {
				t.Fatal(outboundTexts(r))
			}
			if f.message().ID == first.ID {
				t.Error("a message with the same name has the old id")
			}
		})
	}
}

func TestUsedMessageIsNotDeleted(t *testing.T) {
	f := setup(t)
	inactive := strings.Replace(wfRule("R", outboundRef), "<active>true", "<active>false", 1)
	if r := f.workflowDeploy(outboundXML("Sent", "") + inactive); !r.Success {
		t.Fatal(outboundTexts(r))
	}
	first := f.message()
	r := f.files(map[string]string{"destructiveChangesPost.xml": manifest("WorkflowOutboundMessage", "Opportunity.Sent")})
	if first.ID == "" || r.Success || !strings.Contains(problemsOf(r), "is used by workflow rule") {
		t.Fatal(first, r.Success, problemsOf(r))
	}
	m := f.message()
	if m.expect(t, true, true); m.ID != first.ID {
		t.Fatalf("got %+v after %+v", m, first)
	}
}

// The dry run tells which messages an import holds.
func TestCheckNamesHeldMessages(t *testing.T) {
	f := setup(t)
	c := checked(t, f.check(outboundZip(t)), "Workflow", "Opportunity")
	if len(c.HeldMessages) != 1 || c.HeldMessages[0] != "Sent" {
		t.Errorf("got %v", c.HeldMessages)
	}
	if r := f.workflowDeploy(outboundXML("Sent", "")); !r.Success {
		t.Fatal(outboundTexts(r))
	}
	if c = checked(t, f.check(outboundZip(t)), "Workflow", "Opportunity"); len(c.HeldMessages) != 0 {
		t.Errorf("a message whose switch is on counts as held: %v", c.HeldMessages)
	}
}

func TestApprovalKeepsMessage(t *testing.T) {
	f := setup(t)
	process := strings.Replace(approvalFile(false, "<approver><type>adhoc</type></approver>", ""), "<name>P75_Mail</name><type>Alert</type>", "<name>Sent</name><type>OutboundMessage</type>", 1)
	file := strings.Replace(approvalWorkflowFile, "<alerts>", outboundXML("Sent", "")+"<alerts>", 1)
	if r := f.deployApproval(map[string]string{"workflows/Account.workflow": file, "approvalProcesses/Account.P.approvalProcess": process}); !r.Success {
		t.Fatal(r.ErrorMessage, problemsOf(r))
	}
	r := f.files(map[string]string{"destructiveChangesPost.xml": manifest("WorkflowOutboundMessage", "Account.Sent")})
	if r.Success || !strings.Contains(problemsOf(r), "OutboundMessage Sent is used by approval process") || f.message().ID == "" {
		t.Fatal(r.Success, problemsOf(r))
	}
}

// A message that can be sent is a runnable action, also as the only one.
func TestCompleteMessageIsRunnable(t *testing.T) {
	snap := setup(t).catalog()
	set, err := workflow.Parse("Opportunity", []byte("<Workflow>"+outboundXML("Sent", "<fields>Name</fields>")+wfRule("R", outboundRef)+"</Workflow>"))
	if err != nil {
		t.Fatal(err)
	}
	if r := CheckWorkflowRule(&snap, set, set.Rules[0]); !r.Runs || len(r.Reasons) != 0 || len(r.Missing) != 0 {
		t.Errorf("got %+v", r)
	}
}

// A result that isn't committed must not say what the steps did.
func TestNotesStayOutOfTheCallersResult(t *testing.T) {
	r := mdapi.DeployResult{Details: &mdapi.DeployDetails{ComponentSuccesses: []mdapi.DeployMessage{{FullName: "A"}, {FullName: "B"}}}}
	got := withNotes(r, map[int]string{1: "gone"})
	if m := got.Details.ComponentSuccesses; m[0].Problem != "" || m[1].Problem != "gone" || m[1].ProblemType != "Info" {
		t.Errorf("got %+v", m)
	}
	if m := r.Details.ComponentSuccesses[1]; m.Problem != "" || m.ProblemType != "" {
		t.Errorf("the caller's result changed: %+v", m)
	}
}
