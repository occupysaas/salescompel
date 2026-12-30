package dryrun

import (
	"reflect"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
)

func dryRunWorkflow(t *testing.T, catalog, exported *metadata.Snapshot, xml string) []Item {
	t.Helper()
	cp := mdapi.Component{Type: "Workflow", FullName: "Lead", FileName: "workflows/Lead.workflow", Node: node(t, xml)}
	return classifyAssignment(t, metadeploy.CheckResult{
		Components: []metadeploy.Checked{{Component: cp, Outcome: metadeploy.OutcomeStored, Catalog: exported}},
		Files:      map[string][]byte{cp.FileName: []byte(xml)},
		Catalog:    catalog,
	})
}

func workflowRuleXML(name, active, actions string) string {
	return "<rules><fullName>" + name + "</fullName><active>" + active + "</active><formula>TRUE</formula><triggerType>onCreateOnly</triggerType>" + actions + "</rules>"
}

func TestDryRunWorkflow(t *testing.T) {
	const call = "<actions><type>Task</type><name>Call</name></actions>"
	const told = "<actions><type>Task</type><name>Told</name></actions>"
	const mail = "<actions><type>Alert</type><name>Mail</name></actions>"
	gone := ""
	for _, n := range []string{"A", "B", "C", "D"} {
		gone += "<actions><type>Task</type><name>Gone" + n + "</name></actions>"
	}
	const defs = "<tasks><fullName>Call</fullName><assignedToType>owner</assignedToType></tasks><tasks><fullName>Told</fullName><assignedToType>owner</assignedToType><notifyAssignee>true</notifyAssignee></tasks><alerts><fullName>Mail</fullName></alerts>"
	leads := &metadata.Snapshot{Objects: []metadata.Object{
		{Name: "Lead", Fields: []metadata.Field{{Name: "OwnerId"}}},
		{Name: "Task", Fields: []metadata.Field{{Name: "WhoId", ReferenceTo: metadata.WhoTargets}}},
	}}
	xml := "<Workflow>" + defs +
		workflowRuleXML("Whole", "true", call) + workflowRuleXML("Partial", "true", call+mail) + workflowRuleXML("Quiet", "true", told) +
		workflowRuleXML("Blocked", "true", mail) + workflowRuleXML("Broken", "true", call+gone) + workflowRuleXML("Inactive", "false", call) + "</Workflow>"
	partial, blocked := Codes["workflow-action-not-run"]+" Not run: ", Codes["automation-inactive"]+" It can't run: "
	missing := func(n string) string {
		return "Gone" + n + ": In field: name - no WorkflowTask named Lead.Gone" + n + " found"
	}
	want := []Item{
		{Name: "Lead.Whole", Classification: Supported, Severity: Info, Message: appliedMessage},
		{Name: "Lead.Partial", Classification: Supported, Severity: Warning, Code: "workflow-action-not-run", Message: partial + "Mail."},
		{Name: "Lead.Quiet", Classification: Supported, Severity: Warning, Code: "workflow-action-not-run", Message: partial + "Told (assignee notification)."},
		{Name: "Lead.Blocked", Classification: StoredNotEnforced, Severity: Blocker, Code: "automation-inactive", Message: blocked + "No runnable workflow action."},
		{Name: "Lead.Broken", Classification: StoredNotEnforced, Severity: Blocker, Code: "automation-inactive", Message: blocked + missing("A") + ", " + missing("B") + ", " + missing("C") + " and 1 more."},
	}
	items := dryRunWorkflow(t, leads, nil, xml)
	if len(items) != len(want) {
		t.Fatalf("items = %+v", items)
	}
	for i, w := range want {
		w.Area, w.Type, w.Path = "metadata", "Workflow", "workflows/Lead.workflow"
		if !reflect.DeepEqual(items[i], w) {
			t.Errorf("item %d = %+v\nwant %+v", i, items[i], w)
		}
	}

	// Without an active rule the file keeps classify's item.
	items = dryRunWorkflow(t, leads, nil, "<Workflow>"+defs+workflowRuleXML("Inactive", "false", call)+"</Workflow>")
	if len(items) != 1 || items[0].Type != "Workflow" || items[0].Code != "automation-stored" {
		t.Fatalf("inactive = %+v", items)
	}

	// Without a catalog nothing can be checked, so the rule is a blocker.
	xml = "<Workflow>" + defs + workflowRuleXML("Whole", "true", call) + "</Workflow>"
	items = dryRunWorkflow(t, nil, nil, xml)
	if len(items) != 1 || items[0].Code != "automation-inactive" || !strings.Contains(items[0].Message, "Unsupported object") {
		t.Fatalf("no catalog = %+v", items)
	}
	// The catalog with the export's own objects wins over the target's.
	if items = dryRunWorkflow(t, &metadata.Snapshot{}, leads, xml); len(items) != 1 || items[0].Code != "" {
		t.Fatalf("exported object = %+v", items)
	}
}

// A message that sends nothing has an item of its own, also when no rule is
// active.
func TestDryRunOutboundMessages(t *testing.T) {
	xml := "<Workflow>" + workflowRuleXML("Inactive", "false", "") + "</Workflow>"
	cp := mdapi.Component{Type: "Workflow", FullName: "Lead", FileName: "workflows/Lead.workflow", Node: node(t, xml)}
	items := classifyAssignment(t, metadeploy.CheckResult{
		Components: []metadeploy.Checked{{Component: cp, Outcome: metadeploy.OutcomeApplied, HeldMessages: []string{"A", "B"}, UnsentMessages: []string{"C"}}},
		Files:      map[string][]byte{cp.FileName: []byte(xml)},
	})
	var held, unsent []string
	for _, it := range items {
		if it.Code == "outbound-held" && it.Type == "WorkflowOutboundMessage" && it.Classification == Supported && it.Severity == Warning {
			held = append(held, it.Name)
		}
		if it.Code == "outbound-field-unsupported" && it.Classification == StoredNotEnforced && it.Severity == Warning {
			unsent = append(unsent, it.Name)
		}
	}
	if !reflect.DeepEqual(held, []string{"Lead.A", "Lead.B"}) || !reflect.DeepEqual(unsent, []string{"Lead.C"}) || len(items) != 4 {
		t.Fatalf("got %+v", items)
	}
}
