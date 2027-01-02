package metadeploy

import (
	"fmt"
	"strings"
	"testing"

	"salescompel/internal/fieldtype"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

const wfUpdate = "<fieldUpdates><fullName>Next</fullName><field>NextStep</field><operation>Literal</operation><literalValue>Done</literalValue></fieldUpdates>"
const wfRef = "<actions><type>FieldUpdate</type><name>Next</name></actions>"

func wfRule(name, refs string) string {
	return "<rules><fullName>" + name + "</fullName><triggerType>onCreateOnly</triggerType><active>true</active><formula>TRUE</formula>" + refs + "</rules>"
}
func (f fixture) workflowDeploy(body string) mdapi.DeployResult {
	return f.deploy(archive(f.t, map[string]string{"package.xml": manifestOf("Workflow"), "workflows/Opportunity.workflow": "<Workflow>" + body + "</Workflow>"}), rollbackOnError)
}
func (f fixture) expectWorkflow(body string, active int, warn string) {
	f.t.Helper()
	r := f.workflowDeploy(body)
	if !r.Success {
		f.t.Fatal(r.ErrorMessage, r.Details)
	}
	if n := f.count("select count(*) from sc_setup.workflow_rules where tenant_id=$1 and active"); n != active {
		f.t.Fatalf("active %d want %d", n, active)
	}
	w := strings.Join(problems(messages(r, "Workflow", "Opportunity"), "Warning"), " ")
	if (warn == "" && w != "") || !strings.Contains(w, warn) {
		f.t.Fatal(w)
	}
}
func TestWorkflowDeployActivates(t *testing.T) {
	setup(t).expectWorkflow(wfUpdate+wfRule("R", wfRef), 1, "")
}
func TestWorkflowDeployMerges(t *testing.T) {
	f := setup(t)
	inactive := strings.Replace(wfRule("Idle", wfRef), "<active>true", "<active>false", 1)
	f.expectWorkflow(wfUpdate+wfRule("First", wfTimer(1))+inactive+wfRule("Other", wfRef), 2, "")
	tag, err := f.Pool.Exec(f.ctx, `insert into sc_flow.scheduled_items
		(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at)
		select tenant_id,'queued','workflow',rule_id,'',id,'record','actor',now()
		from sc_setup.workflow_time_triggers where tenant_id=$1`, f.tenant)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal(tag, err)
	}
	snapshot := func() string {
		var state string
		err := f.Pool.QueryRow(f.ctx, `select jsonb_build_array(
			(select jsonb_agg(jsonb_build_array(name,id,position,active) order by name) from sc_setup.workflow_rules where tenant_id=$1 and name <> 'Other'),
			(select id from sc_setup.workflow_time_triggers where tenant_id=$1),
			(select to_jsonb(q) from sc_flow.scheduled_items q where tenant_id=$1 and id='queued')
		)::text`, f.tenant).Scan(&state)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	before := snapshot()
	f.expectWorkflow(strings.Replace(wfRule("Other", wfRef), "<active>true", "<active>false", 1), 1, "")
	if after := snapshot(); after != before {
		t.Fatalf("before %s, after %s", before, after)
	}
}
func TestWorkflowDeployUsesStoredAction(t *testing.T) {
	f := setup(t)
	f.expectWorkflow(wfUpdate, 0, "")
	f.expectWorkflow(wfRule("R", strings.Replace(wfRef, "Next", "next", 1)), 1, "")
}
func TestWorkflowDeployPartialRuleWarns(t *testing.T) {
	setup(t).expectWorkflow(wfUpdate+"<alerts><fullName>Mail</fullName></alerts>"+wfRule("R", wfRef+"<actions><type>Alert</type><name>Mail</name></actions>"), 1, "email-not-sent")
}
func TestWorkflowDeployUnrunnableStaysInactive(t *testing.T) {
	setup(t).expectWorkflow(wfRule("R", ""), 0, "no-runnable-action")
}
func TestWorkflowDeployBreakingFieldRefused(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"action", strings.Replace(wfUpdate, "NextStep", "StageNote__c", 1) + wfRule("R", wfRef)},
		{"criterion", wfUpdate + strings.Replace(wfRule("R", wfRef), "<formula>TRUE</formula>", criterionXML("StageNote__c", "equals", "yes"), 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			if r := f.files(map[string]string{"objects/Opportunity.object": "<CustomObject>" + fieldXML("StageNote__c", "Text", "<length>80</length>") + "</CustomObject>"}); !r.Success {
				t.Fatal(r.Details)
			}
			f.expectWorkflow(tc.body, 1, "")
			r := f.files(map[string]string{"destructiveChangesPost.xml": manifest("CustomField", "Opportunity.StageNote__c")})
			if r.Success || !strings.Contains(r.ErrorMessage, "active workflow rule Opportunity.R") {
				t.Fatal(r.ErrorMessage, r.Details)
			}
			if _, err := f.catalog().Field("Opportunity", "StageNote__c"); err != nil {
				t.Fatal("field deletion did not roll back", err)
			}
		})
	}

}
func TestCheckWorkflowRule(t *testing.T) {
	f := setup(t)
	snap := f.catalog()
	for _, tc := range []struct{ body, code string }{
		{wfRule("R", ""), "no-runnable-action"},
		{wfRule("R", wfRef), "action-missing"},
		{strings.Replace(wfRule("R", ""), "<formula>TRUE</formula>", "", 1), "criteria-unsupported"},
		{strings.ReplaceAll(wfRule("R", ""), "TRUE", "Unknown__c"), "formula-invalid"},
		{wfRule("R", "<booleanFilter>5</booleanFilter>"), "boolean-filter-invalid"},
		{wfRule("R", "<workflowTimeTriggers><timeLength>1000</timeLength></workflowTimeTriggers>"), "time-trigger-invalid"},
		{strings.ReplaceAll(wfUpdate, "NextStep", "Id") + wfRule("R", wfRef), "field-not-updateable"},
		{strings.ReplaceAll(wfUpdate, "NextStep", "Probability") + wfRule("R", wfRef), "value-invalid"},
	} {
		set, err := workflow.Parse("Opportunity", []byte("<Workflow>"+tc.body+"</Workflow>"))
		if err != nil {
			t.Fatal(err)
		}
		rep := CheckWorkflowRule(&snap, set, set.Rules[0])
		if rep.Runs || len(rep.Reasons) == 0 || rep.Reasons[0].Code != tc.code {
			t.Errorf("%s: %+v", tc.code, rep)
		}
	}
}

func TestCheckWorkflowMissingActions(t *testing.T) {
	snap := setup(t).catalog()
	for _, tc := range []struct{ kind, xml, code string }{
		{"Alert", "<alerts><fullName>A</fullName></alerts>", "email-not-sent"},
		{"OutboundMessage", "<outboundMessages><fullName>A</fullName></outboundMessages>", "outbound-incomplete"},
		{"FlowAction", "<flowActions><fullName>A</fullName></flowActions>", "action-unsupported"},
		{"Task", "<tasks><fullName>A</fullName><assignedToType>role</assignedToType><offsetFromField>CloseDate</offsetFromField></tasks>", "assignee-unsupported"},
		{"Task", "<tasks><fullName>A</fullName><assignedToType>owner</assignedToType><notifyAssignee>true</notifyAssignee><offsetFromField>CloseDate</offsetFromField></tasks>", "notification-not-sent"},
	} {
		body := wfUpdate + tc.xml + wfRule("R", wfRef+"<actions><name>A</name><type>"+tc.kind+"</type></actions>")
		set, err := workflow.Parse("Opportunity", []byte("<Workflow>"+body+"</Workflow>"))
		if err != nil {
			t.Fatal(err)
		}
		r := CheckWorkflowRule(&snap, set, set.Rules[0])
		if !r.Runs || len(r.Missing) != 1 || r.Missing[0].Code != tc.code || r.Missing[0].Action != "A" {
			t.Errorf("%s: %+v", tc.kind, r)
		}
	}
}

// A task that no save could create counts as an action that can't run.
func TestCheckWorkflowTaskTarget(t *testing.T) {
	f := setup(t)
	if r := f.files(map[string]string{
		"objects/Boss__c.object": rdNewObject("Boss", "ReadWrite"),
		"objects/Part__c.object": rdNewObject("Part", "ControlledByParent", rdMasterDetail("Boss__c", "Boss__c", "Parts")),
	}); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	snap := f.catalog()
	const assignee, action = "assignee-unsupported", "action-unsupported"
	for _, tc := range []struct{ object, kind, code, message string }{
		{"Account", "owner", "", ""}, {"Lead", "owner", "", ""}, {"Contact", "accountOwner", "", ""}, {"Boss__c", "owner", "", ""}, {"Part__c", "owner", "", ""},
		{"Product2", "creator", "", ""}, {"Product2", "user", "", ""},
		{"Product2", "owner", assignee, "Product2 records have no owner to assign a task to"},
		{"Account", "accountOwner", assignee, "Task requires an account"},
		{"CampaignMember", "creator", action, "A task can't be related to CampaignMember records"},
		{"OpportunityLineItem", "creator", action, "A task can't be related to OpportunityLineItem records"},
		{"User", "user", action, "A task can't be related to User records"},
		{"Task", "owner", action, "A task can't be related to Task records"},
	} {
		set, err := workflow.Parse(tc.object, []byte("<Workflow><tasks><fullName>A</fullName><assignedToType>"+tc.kind+"</assignedToType></tasks>"+
			wfRule("R", "<actions><name>A</name><type>Task</type></actions>")+"</Workflow>"))
		if err != nil {
			t.Fatal(err)
		}
		r := CheckWorkflowRule(&snap, set, set.Rules[0])
		if tc.code == "" {
			if !r.Runs || len(r.Missing) != 0 {
				t.Errorf("%s %s: %+v", tc.object, tc.kind, r)
			}
			continue
		}
		if r.Runs || len(r.Reasons) != 1 || r.Reasons[0].Code != "no-runnable-action" || len(r.Missing) != 1 || r.Missing[0].Code != tc.code || r.Missing[0].Message != tc.message {
			t.Errorf("%s %s: %+v", tc.object, tc.kind, r)
		}
	}
}

// An object the same package creates has no key prefix yet, so Task doesn't
// list it as a target; its task rules can run all the same.
func TestCheckWorkflowTaskNewObject(t *testing.T) {
	f := setup(t)
	files := map[string]string{
		"package.xml":            manifestOf("CustomObject", "Workflow"),
		"objects/Boss__c.object": rdNewObject("Boss", "ReadWrite"),
		"objects/Part__c.object": rdNewObject("Part", "ControlledByParent", rdMasterDetail("Boss__c", "Boss__c", "Parts")),
	}
	for _, object := range []string{"Boss__c", "Part__c"} {
		files["workflows/"+object+".workflow"] = "<Workflow><tasks><fullName>A</fullName><assignedToType>owner</assignedToType></tasks>" +
			wfRule("R", "<actions><name>A</name><type>Task</type></actions>") + "</Workflow>"
	}
	r := f.check(archive(t, files))
	for _, object := range []string{"Boss__c", "Part__c"} {
		c := checked(t, r, "Workflow", object)
		if c.Catalog == nil || c.Workflow == nil || len(c.Workflow.Rules) != 1 {
			t.Fatalf("%s: %+v", object, c)
		}
		if report := CheckWorkflowRule(c.Catalog, *c.Workflow, c.Workflow.Rules[0]); !report.Runs || len(report.Missing) != 0 {
			t.Errorf("%s: %+v", object, report)
		}
	}
}

func TestWorkflowDeployHardErrors(t *testing.T) {
	f := setup(t)
	for _, tc := range []struct{ rule, msg string }{
		{strings.ReplaceAll(wfUpdate, "NextStep", "ExpectedRevenue"), "Invalid target field for field update."},
		{strings.ReplaceAll(wfUpdate, "NextStep", "Amount"), "An invalid option has been chosen."},
		{strings.ReplaceAll(wfRule("R", wfRef), "<formula>TRUE</formula>", ""), "Criteria or formula required on workflow rule"},
		{strings.ReplaceAll(wfRule("R", wfTimer(1)), "onCreateOnly", "onAllChanges"), "You cannot add time-dependent workflow actions with this option."},
		{strings.ReplaceAll(wfRule("R", wfRef), "TRUE", "ISNEW()"), "Function ISNEW may not be used in this type of formula"},
		{wfRule("R", strings.ReplaceAll(wfRef, "Next", "Absent")), "In field: name - no WorkflowFieldUpdate named Opportunity.Absent found"},
		{wfRule("R", criterionXML("Name", "equals", "x")), "Criteria and formula cannot both be specified on workflow rule"},
		{strings.ReplaceAll(wfRule("R", wfRef), "<formula>TRUE</formula>", criterionXML("CloseDate", "equals", "2030-01-01")), "Invalid date (Valid date format 12/18/2026)"},
		{wfRule("R", "<workflowTimeTriggers><offsetFromField>Opportunity.NextStep</offsetFromField></workflowTimeTriggers>"), "Invalid offsetFromField, 'Opportunity.NextStep'"},
	} {
		body := tc.rule
		if strings.HasPrefix(body, "<rules>") {
			body = wfUpdate + body
		}
		r := f.workflowDeploy(strings.ReplaceAll(body, "<active>true", "<active>false"))
		if r.Success || len(r.Details.ComponentFailures) != 1 || r.Details.ComponentFailures[0].ProblemType != "Error" || r.Details.ComponentFailures[0].Problem != tc.msg {
			t.Errorf("%s: %+v", tc.msg, r.Details)
		}
	}
}

func TestWorkflowDeployRechecksOmittedRule(t *testing.T) {
	f := setup(t)
	f.expectWorkflow(wfUpdate+wfRule("R", wfRef), 1, "")
	// The replacement action is well formed but the value can't be evaluated
	// as a number. The existing active rule still depends on it.
	r := f.workflowDeploy(strings.ReplaceAll(wfUpdate, "NextStep", "Probability"))
	if r.Success || !strings.Contains(r.ErrorMessage, "active workflow rule Opportunity.R") {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	f.expectWorkflow(wfRule("Another", wfRef), 2, "")
}

func TestWorkflowUnknownObjectStored(t *testing.T) {
	f := setup(t)
	r := f.deploy(archive(t, map[string]string{"package.xml": manifestOf("Workflow"), "workflows/Absent__c.workflow": "<Workflow>" + wfRule("R", wfRef) + "</Workflow>"}), rollbackOnError)
	if !r.Success || len(problems(messages(r, "Workflow", "Absent__c"), "Info")) != 1 {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	if n := f.count("select count(*) from sc_setup.workflow_rules where tenant_id=$1"); n != 0 {
		t.Fatalf("stored %d parsed rules", n)
	}
}

func TestWorkflowUpdateValuesAndTargets(t *testing.T) {
	snap := setup(t).catalog()
	obj, _ := snap.Object("Opportunity")
	obj.Fields = append(obj.Fields, metadata.Field{Name: "Master__c", ReferenceTo: []string{"Account"}, Options: metadata.Options{Kind: fieldtype.MasterDetail}})
	obj.Fields = append(obj.Fields, metadata.Field{Name: "Tags__c", Updateable: true, Options: metadata.Options{Kind: fieldtype.MultiselectPicklist}})
	// Expose the synthetic master-detail relationship to both lookups.
	for i := range snap.Objects {
		if snap.Objects[i].Name == obj.Name {
			snap.Objects[i] = obj
			break
		}
	}
	for _, tc := range []struct {
		update workflow.FieldUpdate
		code   string
	}{
		{workflow.FieldUpdate{Operation: "LookupValue", Field: "OwnerId", LookupType: "User", Lookup: "absent@example.org"}, ""},
		{workflow.FieldUpdate{Operation: "LookupValue", Field: "OwnerId", LookupType: "RecordType"}, "value-invalid"},
		{workflow.FieldUpdate{Operation: "Literal", Field: "Amount", Literal: "10"}, "value-invalid"},
		{workflow.FieldUpdate{Operation: "Literal", Field: "StageName", Literal: "unlisted name"}, ""},
		{workflow.FieldUpdate{Operation: "Literal", Field: "NextStep", Literal: strings.Repeat("a", 300)}, ""},
		{workflow.FieldUpdate{Operation: "Formula", Field: "OwnerId", Formula: `"abc"`}, "value-invalid"},
		{workflow.FieldUpdate{Operation: "Formula", Field: "Tags__c", Formula: `"abc"`}, "value-invalid"},
		{workflow.FieldUpdate{Operation: "Null", Field: "Name"}, ""},
		{workflow.FieldUpdate{Operation: "Null", Field: "Name", TargetObject: "Master__c"}, ""},
		{workflow.FieldUpdate{Operation: "Null", Field: "Name", TargetObject: "AccountId"}, "field-not-updateable"},
	} {
		code, _, _ := workflowUpdate(&snap, obj, tc.update)
		if code != tc.code {
			t.Errorf("%+v: got %q, want %q", tc.update, code, tc.code)
		}
	}
}

func wfTimer(days int) string {
	return fmt.Sprintf("<workflowTimeTriggers><timeLength>%d</timeLength><workflowTimeTriggerUnit>Days</workflowTimeTriggerUnit><offsetFromField>Opportunity.CloseDate</offsetFromField>%s</workflowTimeTriggers>", days, wfRef)
}

func TestWorkflowDeploySignedOffsets(t *testing.T) {
	for _, days := range []int{-5, 999, -999, 1000, -1000} {
		t.Run(fmt.Sprint(days), func(t *testing.T) {
			f := setup(t)
			body := wfUpdate + wfRule("R", wfTimer(days))
			if days < -999 || days > 999 {
				f.expectWorkflow(body, 0, "time-trigger-invalid")
			} else {
				f.expectWorkflow(body, 1, "")
			}
		})
	}
}

func TestWorkflowDeployTaskOffset(t *testing.T) {
	f := setup(t)
	task := "<tasks><fullName>A</fullName><assignedToType>owner</assignedToType>%s</tasks>"
	rule := wfRule("R", "<actions><name>A</name><type>Task</type></actions>")
	for _, field := range []string{"Opportunity.NextStep", "Opportunity.Absent__c"} {
		// An action definition can be deployed separately from its rule.
		for _, refs := range []string{"", rule} {
			r := f.workflowDeploy(fmt.Sprintf(task, "<offsetFromField>"+field+"</offsetFromField>") + refs)
			if r.Success || len(r.Details.ComponentFailures) != 1 || r.Details.ComponentFailures[0].ProblemType != "Error" || r.Details.ComponentFailures[0].Problem != "Invalid offsetFromField, '"+field+"'" {
				t.Errorf("%s: %+v", field, r.Details)
			}
		}
	}
	f.expectWorkflow(fmt.Sprintf(task, "")+rule, 1, "")
}

func TestWorkflowDeployPriorValueUpdate(t *testing.T) {
	update := strings.Replace(wfUpdate, "Literal</operation><literalValue>Done</literalValue>", "Formula</operation><formula>PRIORVALUE(NextStep)</formula>", 1)
	setup(t).expectWorkflow(update+strings.Replace(wfRule("R", wfRef), "onCreateOnly", "onCreateOrTriggeringUpdate", 1), 1, "")
}

func TestWorkflowEngineCheckActivation(t *testing.T) {
	f := setup(t)
	for _, refs := range []string{"", wfRef} {
		r := f.check(archive(t, map[string]string{"package.xml": manifestOf("Workflow"), "workflows/Opportunity.workflow": "<Workflow>" + wfUpdate + wfRule("R", refs) + "</Workflow>"}))
		c := checked(t, r, "Workflow", "Opportunity")
		if (c.Outcome == OutcomeApplied) != (refs != "") {
			t.Errorf("actions %q: %+v", refs, c)
		}
	}
}
