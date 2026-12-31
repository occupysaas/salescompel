package metadeploy

import (
	"archive/zip"
	"bytes"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/flow"
	"salescompel/internal/mdapi"
)

// Only the unit tests here run in parallel: the flow support registry is
// global.

const sendsPath = "flows/Sends.flow"

// sendsFile is a flow that sends an outbound message when a record of object is
// created.
func sendsFile(object, action, status string) string {
	return `<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><label>Sends</label><processType>AutoLaunchedFlow</processType>` +
		`<start><connector><targetReference>Send</targetReference></connector><object>` + object + `</object><recordTriggerType>Create</recordTriggerType><triggerType>RecordAfterSave</triggerType></start>` +
		`<actionCalls><name>Send</name><actionName>` + action + `</actionName><actionType>outboundMessage</actionType></actionCalls><status>` + status + `</status></Flow>`
}

func registerMessageFlow(t *testing.T) {
	t.Helper()
	for _, kind := range []string{"start", "actionCalls"} {
		flow.Register(kind)
		t.Cleanup(func() { flow.Unregister(kind) })
	}
	flow.RegisterType("AutoLaunchedFlow", "RecordAfterSave")
	t.Cleanup(func() { flow.UnregisterType("AutoLaunchedFlow", "RecordAfterSave") })
}

// messageBundle is a package with the message Sent and a flow that sends it.
func messageBundle(status string) map[string]string {
	return map[string]string{"package.xml": manifestOf("Workflow", "Flow"),
		wfPath: "<Workflow>" + outboundXML("Sent", "") + "</Workflow>", sendsPath: sendsFile("Opportunity", "Opportunity.Sent", status)}
}

// waitingPath queues work of the only version of the only flow.
func (f fixture) waitingPath() {
	f.t.Helper()
	f.exec(`insert into sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at)
	 select tenant_id,'waiting','path',definition_id,id,'Later','006000000000001AAA','005000000000001AAA',now()+interval '1 day' from sc_catalog.flow_versions where tenant_id=$1`)
	if f.count("select count(*) from sc_flow.scheduled_items where tenant_id=$1") != 1 {
		f.t.Fatal("no work is queued")
	}
}

func (f fixture) deactivateFlows() {
	f.t.Helper()
	f.exec("update sc_catalog.flow_definitions set active_version=null where tenant_id=$1")
}

const sentInUse = "WorkflowOutboundMessage Opportunity.Sent is used by flow Sends."

func TestWorkflowComesBeforeFlows(t *testing.T) {
	t.Parallel()
	a, err := mdapi.ReadZip(archive(t, map[string]string{
		"package.xml":                          manifestOf("Layout", "Profile", "Workflow", "Flow", "FlowDefinition", "RemoteSiteSetting"),
		"layouts/Account-Example.layout":       "<Layout/>",
		"profiles/Example.profile":             "<Profile/>",
		wfPath:                                 "<Workflow/>",
		sendsPath:                              sendsFile("Opportunity", "Sent", "Draft"),
		"flowDefinitions/Sends.flowDefinition": definitionFile(1),
		"remoteSiteSettings/S.remoteSite":      "<RemoteSiteSetting/>",
	}), mdapi.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	cs, _, invalid := Components(a)
	var got []string
	for _, c := range cs {
		got = append(got, c.Type)
	}
	if want := []string{"Layout", "Profile", "Workflow", "Flow", "FlowDefinition", "RemoteSiteSetting"}; invalid != "" || !slices.Equal(got, want) {
		t.Fatal(invalid, got)
	}
}

func TestFlowsAreDeletedBeforeMessages(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"Workflow", "WorkflowOutboundMessage"} {
		var got []string
		for _, p := range destructiveOrder([]mdapi.PackageType{member("WorkflowRule", "R"), member(kind, "M"), member("CustomField", "F"), member("Flow", "X")}) {
			got = append(got, p.Name)
		}
		if want := []string{"WorkflowRule", "Flow", kind, "CustomField"}; !slices.Equal(got, want) {
			t.Error(got)
		}
	}
}

func TestFlowUsesMessage(t *testing.T) {
	t.Parallel()
	sends := sendsFile("Opportunity", "Opportunity.Sent", "Draft")
	for what, tc := range map[string]struct {
		content string
		want    bool
	}{
		"both names":          {sends, true},
		"another case":        {sendsFile("OPPORTUNITY", "opportunity.SENT", "Draft"), true},
		"only the message":    {sendsFile("Opportunity", "Sent", "Draft"), true},
		"another message":     {sendsFile("Opportunity", "Sent2", "Draft"), false},
		"another object":      {sendsFile("Account", "Sent", "Draft"), false},
		"another action type": {strings.Replace(sends, "outboundMessage", "emailAlert", 1), false},
		"no object":           {strings.Replace(sends, "<object>Opportunity</object>", "", 1), true},
		"unreadable":          {"<Flow><actionName>SENT<", true},
		"unreadable, other":   {"<Flow><actionName>Other<", false},
	} {
		if got := flowUsesMessage([]byte(tc.content), "Opportunity", "Sent"); got != tc.want {
			t.Errorf("%s: %v", what, got)
		}
	}
}

// An older server stored a message without a row. The file doesn't name it, but
// the flow beside it does: the check and the deploy have to agree.
func TestFlowWithMessageOfOlderServer(t *testing.T) {
	registerMessageFlow(t)
	f := setup(t)
	f.storeMessage(outboundXML("Sent", ""))
	files := messageBundle("Active")
	files[wfPath] = "<Workflow>" + outboundXML("Fresh", "") + "</Workflow>"
	for _, checkOnly := range []bool{true, false} {
		mustSucceed(t, f.deploy(archive(t, files), mdapi.DeployOptions{RollbackOnError: true, CheckOnly: checkOnly}))
	}
	if got := f.activeVersion("Sends"); got != 1 {
		t.Errorf("active version %d", got)
	}
	if n := f.count("select count(*) from sc_flow.outbound_messages where tenant_id=$1 and name='Sent' and runs and not sending"); n != 1 {
		t.Errorf("%d rows of the stored message are off and can be sent, want one", n)
	}
}

// A flow compiles against the message that its own bundle brings, wherever the
// files are in the zip.
func TestBundleOfMessageAndFlow(t *testing.T) {
	registerMessageFlow(t)
	for _, paths := range [][]string{{wfPath, sendsPath}, {sendsPath, wfPath}} {
		t.Run(paths[0]+" first", func(t *testing.T) {
			f := setup(t)
			files := messageBundle("Active")
			var b bytes.Buffer
			w := zip.NewWriter(&b)
			for _, path := range append([]string{"package.xml"}, paths...) {
				file, err := w.Create(path)
				if err == nil {
					_, err = file.Write([]byte(files[path]))
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			for _, checkOnly := range []bool{true, false} {
				r := f.deploy(b.Bytes(), mdapi.DeployOptions{RollbackOnError: true, CheckOnly: checkOnly})
				mustSucceed(t, r)
				if w := problems(messages(r, "Flow", "Sends"), "Warning"); len(w) != 0 {
					t.Fatalf("check only %v: %v", checkOnly, w)
				}
				if got := f.activeVersion("Sends"); (got == 1) == checkOnly {
					t.Fatalf("check only %v: active version %d", checkOnly, got)
				}
			}
			f.message().expect(t, true, true)
		})
	}
}

// A message stays while a flow that can still run sends it, and its Workflow
// file with it.
func TestFlowKeepsMessage(t *testing.T) {
	registerMessageFlow(t)
	f := setup(t)
	// A flow that the same deploy activates counts too.
	files := messageBundle("Active")
	files["destructiveChangesPost.xml"] = manifest("WorkflowOutboundMessage", "Opportunity.Sent")
	if r := f.files(files); r.Success || !strings.Contains(problemsOf(r), sentInUse) {
		t.Fatal(r.Success, problemsOf(r))
	}
	mustSucceed(t, f.files(messageBundle("Active")))
	refused := func(when string) {
		t.Helper()
		for _, c := range [][2]string{{"WorkflowOutboundMessage", "Opportunity.Sent"}, {"WorkflowOutboundMessage", "opportunity.sent"}, {"Workflow", "Opportunity"}} {
			if r := f.wfDelete(c[0], c[1]); r.Success || !strings.Contains(problemsOf(r), sentInUse) {
				t.Errorf("%s, %v: %v %s", when, c, r.Success, problemsOf(r))
			}
		}
		f.message().expect(t, true, true)
	}
	refused("an active flow")
	f.deactivateFlows()
	f.waitingPath()
	refused("work that waits")
	f.exec("delete from sc_flow.scheduled_items where tenant_id=$1")
	f.queueDeliveries(f.message().ID, 2)
	r := f.wfDelete("WorkflowOutboundMessage", "Opportunity.Sent")
	if got := problems(messages(r, "WorkflowOutboundMessage", "Opportunity.Sent"), "Info"); !r.Success || len(got) != 1 || got[0] != "2 outbound message deliveries were deleted too." {
		t.Fatal(r.Success, problemsOf(r))
	}
	if f.message().ID != "" || f.versions("Sends") != "1:Sends" {
		t.Fatalf("left %+v and the versions %q", f.message(), f.versions("Sends"))
	}
}

// A deploy that turns the flow off can take its message.
func TestDeactivatedFlowFreesMessage(t *testing.T) {
	registerMessageFlow(t)
	f := setup(t)
	mustSucceed(t, f.files(messageBundle("Active")))
	r := f.files(map[string]string{"package.xml": manifestOf("FlowDefinition"), "flowDefinitions/Sends.flowDefinition": definitionFile(0),
		"destructiveChangesPost.xml": manifest("WorkflowOutboundMessage", "Opportunity.Sent")})
	mustSucceed(t, r)
	if f.activeVersion("Sends") != 0 || f.message().ID != "" {
		t.Fatalf("active %d, message %+v", f.activeVersion("Sends"), f.message())
	}
}

// One manifest takes a flow and its message, listed in the wrong order. Work of
// the flow still waits, so the message alone would stay.
func TestFlowAndMessageDeletedTogether(t *testing.T) {
	registerMessageFlow(t)
	f := setup(t)
	mustSucceed(t, f.files(messageBundle("Draft")))
	f.waitingPath()
	mustSucceed(t, f.files(map[string]string{"destructiveChangesPost.xml": destructiveTypes(member("WorkflowOutboundMessage", "Opportunity.Sent"), member("Flow", "Sends"))}))
	if f.message().ID != "" || f.versions("Sends") != "" {
		t.Fatalf("left %+v and the versions %q", f.message(), f.versions("Sends"))
	}
}

// A flow is activated after the validation. The apply step checks again.
func TestFlowActivatedAfterValidation(t *testing.T) {
	registerMessageFlow(t)
	f := setup(t)
	mustSucceed(t, f.files(messageBundle("Draft")))
	a, err := mdapi.ReadZip(archive(t, map[string]string{"package.xml": manifestOf("Flow"), "destructiveChanges.xml": manifest("WorkflowOutboundMessage", "Opportunity.Sent")}), mdapi.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	cs, _, _ := Components(a)
	r := mdapi.DeployResult{Details: details(), NumberComponentErrors: new(int)}
	j := job{tenant: f.tenant, user: "fixture"}
	ops, err := f.Engine.validate(f.ctx, j, a, cs, r.Details)
	if err != nil || len(ops) != 1 || len(r.Details.ComponentFailures) != 0 {
		t.Fatal(ops, r.Details, err)
	}
	f.exec("update sc_catalog.flow_definitions set active_version=1 where tenant_id=$1")
	if err := f.Engine.apply(f.ctx, j, ops, &r); err == nil || !strings.Contains(err.Error(), sentInUse) {
		t.Fatal(err)
	}
	f.message().expect(t, true, true)
}

// A deploy can't delete a field that an active flow's message sends. A message
// that couldn't be sent before refuses nothing.
func TestDeletedFieldStopsFlowMessage(t *testing.T) {
	registerMessageFlow(t)
	f := setup(t)
	f.wfMustDeploy(map[string]string{"objects/Opportunity.object": "<CustomObject>" + fieldXML("Note__c", "Text", "<length>80</length>") + "</CustomObject>"})
	files := messageBundle("Active")
	files[wfPath] = "<Workflow>" + outboundXML("Sent", "<fields>Note__c</fields>") + "</Workflow>"
	mustSucceed(t, f.files(files))
	if f.activeVersion("Sends") != 1 {
		t.Fatal("the flow is not active")
	}
	drop := map[string]string{"destructiveChangesPost.xml": manifest("CustomField", "Opportunity.Note__c")}
	if r := f.files(drop); r.Success || !strings.Contains(r.ErrorMessage, "the outbound message Opportunity.Sent, which the flow Sends uses, could no longer be sent after this deploy: ") {
		t.Fatal(r.Success, r.ErrorMessage)
	}
	f.message().expect(t, true, true)
	f.makeStale()
	mustSucceed(t, f.files(drop))
	f.message().expect(t, true, false)
}

// Deleting an object takes its messages, also those a flow sends.
func TestDeletedObjectTakesFlowMessage(t *testing.T) {
	registerMessageFlow(t)
	f := setup(t)
	files := wfObjectFiles("Old")
	files["package.xml"] = manifestOf("CustomObject", "Workflow", "Flow")
	files["workflows/Ex__c.workflow"] = "<Workflow>" + outboundXML("Sent", "") + "</Workflow>"
	files[sendsPath] = sendsFile(wfObject, "Sent", "Active")
	mustSucceed(t, f.files(files))
	if f.activeVersion("Sends") != 1 {
		t.Fatal("the flow is not active")
	}
	f.waitingPath()
	mustSucceed(t, f.files(map[string]string{"destructiveChanges.xml": manifest("CustomObject", wfObject)}))
	if m := f.message(); m.ID != "" {
		t.Fatalf("left %+v", m)
	}
	// The flow stays active when the object is created again without the
	// message (G98-08).
	mustSucceed(t, f.files(map[string]string{"package.xml": manifestOf("CustomObject"), "objects/Ex__c.object": files["objects/Ex__c.object"]}))
	if f.activeVersion("Sends") != 1 || f.message().ID != "" {
		t.Fatalf("active %d, message %+v", f.activeVersion("Sends"), f.message())
	}
}

// An object that a deploy deletes and creates again has no messages left, so a
// flow of that deploy can't count on one: it is stored inactive.
func TestRecreatedObjectHasNoMessages(t *testing.T) {
	registerMessageFlow(t)
	f := setup(t)
	files := wfObjectFiles("Old")
	files["workflows/Ex__c.workflow"] = "<Workflow>" + outboundXML("Sent", "") + "</Workflow>"
	mustSucceed(t, f.files(files))
	r := f.files(map[string]string{"package.xml": manifestOf("CustomObject", "Flow"), "objects/Ex__c.object": files["objects/Ex__c.object"],
		sendsPath: sendsFile(wfObject, "Sent", "Active"), "destructiveChangesPre.xml": manifest("CustomObject", wfObject)})
	mustSucceed(t, r)
	if w := problems(messages(r, "Flow", "Sends"), "Warning"); len(w) != 1 || !strings.Contains(w[0], "The outbound message Sent doesn't exist on Ex__c or can't be sent") {
		t.Fatal(w)
	}
	if f.activeVersion("Sends") != 0 || f.message().ID != "" {
		t.Fatalf("active %d, message %+v", f.activeVersion("Sends"), f.message())
	}
}
