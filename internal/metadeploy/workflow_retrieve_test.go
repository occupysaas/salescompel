package metadeploy

import (
	"fmt"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
	"salescompel/internal/workflow"
)

const wfPath = "workflows/Opportunity.workflow"

func (f fixture) wfContent(kind, name string) string {
	f.t.Helper()
	a, r := f.retrieve(member(kind, name))
	if len(r.Messages) > 0 {
		f.t.Fatal(r.Messages)
	}
	return string(a.Files[wfPath])
}
func TestWorkflowRetrieveBytes(t *testing.T) {
	f := setup(t)
	f.expectWorkflow(wfUpdate, 0, "")
	if f.wfContent("Workflow", "Opportunity") != "<Workflow>"+wfUpdate+"</Workflow>" {
		t.Fatal("bytes changed")
	}
}

const wfAlert = "<alerts><fullName>A</fullName><description>mail &amp; more</description><protected>true</protected></alerts>"

func TestWorkflowRetrieveMerged(t *testing.T) {
	f := setup(t)
	if r := f.files(map[string]string{"package.xml": manifestOf("Workflow"), wfPath: workflowRoot + wfAlert + "</Workflow>"}); !r.Success {
		t.Fatal(r.Details)
	}
	f.expectWorkflow(wfRule("Idle", ""), 0, "no-runnable-action")
	got := f.wfContent("Workflow", "Opportunity")
	for _, want := range []string{wfAlert, "<active>false</active>"} {
		if !strings.Contains(got, want) {
			t.Fatal(got)
		}
	}
}
func TestWorkflowRetrieveOneRule(t *testing.T) {
	f := setup(t)
	f.expectWorkflow(wfUpdate+wfRule("R", wfRef), 1, "")
	got := f.wfContent("WorkflowRule", "Opportunity.R")
	if strings.Contains(got, "fieldUpdates") || !strings.Contains(got, "<fullName>R</fullName>") {
		t.Fatal(got)
	}
}
func (f fixture) wfDelete(kind, name string) mdapi.DeployResult {
	return f.files(map[string]string{"destructiveChangesPost.xml": manifest(kind, name)})
}
func TestWorkflowDestructiveChild(t *testing.T) {
	f := setup(t)
	f.expectWorkflow(wfAlert+wfUpdate, 0, "")
	r := f.wfDelete("WorkflowAlert", "Opportunity.A")
	if !r.Success || strings.Contains(f.wfContent("Workflow", "Opportunity"), "<alerts>") {
		t.Fatal(r.Details)
	}
}
func TestWorkflowDestructiveInUse(t *testing.T) {
	f := setup(t)
	f.expectWorkflow(wfUpdate+wfRule("Timed", wfTimer(1)), 1, "")
	r := f.wfDelete("WorkflowFieldUpdate", "Opportunity.Next")
	if r.Success || !strings.Contains(r.Details.ComponentFailures[0].Problem, "Timed") {
		t.Fatal(r.Details)
	}
}
func TestWorkflowDestructiveDropsItems(t *testing.T) {
	f := setup(t)
	f.expectWorkflow(wfUpdate+strings.Replace(wfRule("R", wfTimer(1)), "<active>true", "<active>false", 1), 0, "")
	_, err := f.Pool.Exec(f.ctx, `insert into sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at) select tenant_id,'item','workflow',rule_id,'',id,'record','actor',now() from sc_setup.workflow_time_triggers where tenant_id=$1`, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	r := f.wfDelete("WorkflowRule", "Opportunity.R")
	if !r.Success || f.count("select count(*) from sc_flow.scheduled_items where tenant_id=$1") != 0 {
		t.Fatal(r.Details)
	}
}
func TestWorkflowRoundTrip(t *testing.T) {
	f, g := setup(t), setup(t)
	f.expectWorkflow(wfAlert, 0, "")
	f.expectWorkflow(wfUpdate, 0, "")
	raw := f.wfContent("Workflow", "Opportunity")
	r := g.files(map[string]string{"package.xml": manifestOf("Workflow"), wfPath: raw})
	if !r.Success || !strings.Contains(raw, wfAlert) || g.wfContent("Workflow", "Opportunity") != raw {
		t.Fatal(raw, r.Details)
	}
}
func TestWorkflowActivationJob(t *testing.T) {
	f := setup(t)
	f.expectWorkflow(wfUpdate+wfRule("R", wfTimer(1))+wfRule("Idle", ""), 1, "no-runnable-action")
	// Simulate parsed rows written with the spelling from an earlier file.
	for _, table := range []string{"workflow_rules", "workflow_actions"} {
		if _, err := f.Pool.Exec(f.ctx, "update sc_setup."+table+" set sobject_type='opportunity' where tenant_id=$1", f.tenant); err != nil {
			t.Fatal(err)
		}
	}
	f.expectWorkflow(wfUpdate+wfRule("R", wfTimer(1)), 1, "")
	for _, table := range []string{"workflow_rules", "workflow_actions"} {
		if f.count("select count(*) from sc_setup."+table+" where tenant_id=$1 and name in ('R','Next') and sobject_type<>'Opportunity'") != 0 {
			t.Fatal(table)
		}
	}
	_, err := f.Pool.Exec(f.ctx, `insert into sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at) select tenant_id,'pending','workflow',rule_id,'',id,'record','actor',now() from sc_setup.workflow_time_triggers where tenant_id=$1`, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		active bool
		want   string
	}{{"R", false, "deactivated"}, {"R", true, "activated"}, {"Idle", true, "refused"}, {"absent", true, "notFound"}} {
		var id string
		err := f.Pool.QueryRow(f.ctx, "select coalesce((select id from sc_setup.workflow_rules where tenant_id=$1 and name=$2),'absent')", f.tenant, tc.name).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		j, err := SubmitWorkflowActivation(f.ctx, f.Pool, f.tenant, "fixture", id, tc.active)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.RunOnceTenant(f.ctx, f.tenant); err != nil {
			t.Fatal(err)
		}
		r, err := WorkflowActivationResult(f.ctx, f.Pool, f.tenant, j)
		if err != nil || !r.Done || r.Outcome != tc.want || r.Report.Runs != (tc.want == "activated") {
			t.Fatal(r, err)
		}
		if tc.name == "R" {
			parent := f.wfContent("Workflow", "Opportunity")
			parsed, err := workflow.Parse("Opportunity", []byte(parent))
			if err != nil || len(parsed.Rules) == 0 || parsed.Rules[0].Name != "R" || parsed.Rules[0].DeclaredActive != tc.active {
				t.Fatal(parent, err)
			}
			got := f.wfContent("WorkflowRule", "Opportunity.R")
			if !strings.Contains(got, fmt.Sprintf("<active>%t</active>", tc.active)) || f.count("select count(*) from sc_flow.scheduled_items where tenant_id=$1") != 1 {
				t.Fatal(got)
			}
		}
	}
}

func TestWorkflowChildManifestSelection(t *testing.T) {
	f := setup(t)
	r := f.files(map[string]string{"package.xml": manifest("WorkflowAlert", "Opportunity.A"), wfPath: "<Workflow>" + wfAlert + wfUpdate + "</Workflow>"})
	if !r.Success {
		t.Fatal(r.Details)
	}
	got := f.wfContent("Workflow", "Opportunity")
	if !strings.Contains(got, "mail &amp; more") || strings.Contains(got, "fieldUpdates") {
		t.Fatal(got)
	}
	_, res := f.retrieve(member("WorkflowFlowAutomation", "Opportunity.A"))
	if len(res.Messages) != 1 || res.Messages[0].Problem != "Entity type 'WorkflowFlowAutomation' is not available in this organization" {
		t.Fatal(res.Messages)
	}
}
func TestWorkflowDestructiveTogether(t *testing.T) {
	f := setup(t)
	f.expectWorkflow(wfUpdate+wfRule("R", wfTimer(1)), 1, "")
	for _, m := range []mdapi.PackageType{member("Workflow", "Opportunity"), member("WorkflowRule", "Opportunity.R")} {
		r := f.wfDelete(m.Name, m.Members[0])
		if r.Success || len(r.Details.ComponentFailures) != 1 || !strings.Contains(r.Details.ComponentFailures[0].Problem, "active workflow rule R") {
			t.Fatal(r.Details)
		}
	}
	f.expectWorkflow(strings.Replace(wfRule("R", wfTimer(1)), "<active>true", "<active>false", 1), 0, "")
	p := mdapi.Package{Version: "65.0", Types: []mdapi.PackageType{member("WorkflowFieldUpdate", "Opportunity.Next"), member("WorkflowRule", "Opportunity.R")}}
	r := f.files(map[string]string{"destructiveChangesPost.xml": string(p.Marshal())})
	if !r.Success || strings.Contains(f.wfContent("Workflow", "Opportunity"), "fullName") {
		t.Fatal(r.Details)
	}
	f.expectWorkflow(wfAlert, 0, "")
	if r = f.wfDelete("Workflow", "Opportunity"); !r.Success || f.count("select count(*) from sc_setup.workflow_actions where tenant_id=$1") != 0 {
		t.Fatal(r.Details)
	}
}

func TestWorkflowOpaqueChildTypes(t *testing.T) {
	f := setup(t)
	opaque := map[string]string{"FlowAction": "flowActions", "KnowledgePublish": "knowledgePublishes", "FlowAutomation": "flowAutomation", "Send": "send"}
	var body strings.Builder
	for _, tag := range opaque {
		fmt.Fprintf(&body, "<%s><fullName>A</fullName><description>kept</description></%s>", tag, tag)
	}
	f.expectWorkflow(body.String(), 0, "")
	f.expectWorkflow(wfUpdate, 0, "")
	got := f.wfContent("Workflow", "Opportunity")
	for kind, tag := range opaque {
		if !strings.Contains(got, "<"+tag+"><fullName>A</fullName><description>kept</description>") {
			t.Fatal(got)
		}
		r := f.files(map[string]string{"package.xml": manifest("Workflow"+kind, "Opportunity.A"), wfPath: "<Workflow>" + body.String() + "</Workflow>"})
		if r.Success || len(r.Details.ComponentFailures) != 1 || r.Details.ComponentFailures[0].Problem != unavailableType("Workflow"+kind) {
			t.Fatal(r.Details)
		}
	}
}

func TestWorkflowStoredElementRendering(t *testing.T) {
	off := false
	rule := `<m:rules xmlns:m="urn:test"><m:fullName>R</m:fullName><m:description><![CDATA[<active>true</active>]]></m:description><m:active flag="a">tr<!--keep-->ue</m:active></m:rules>`
	want := strings.Replace(rule, "tr<!--keep-->ue", "false<!--keep-->", 1)
	got, err := workflow.RenderElement(rule, "rules", &off)
	if err != nil || got != want {
		t.Fatal(got, err)
	}
	for _, invalid := range []string{rule + "<tasks/>", "<tasks><fullName>R</fullName></tasks>", rule[:len(rule)-1]} {
		if _, err := workflow.RenderElement(invalid, "rules", &off); err == nil {
			t.Fatal("accepted invalid stored rule")
		}
	}
}
