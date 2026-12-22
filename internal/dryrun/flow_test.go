package dryrun

import (
	"strings"
	"testing"

	"salescompel/internal/flow"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadeploy"
)

// flowFile is a record-triggered flow with six parts the runtime can't run
// yet: its type, its start (an element without a name) and four record updates.
const flowFile = `<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><label>F</label><status>Active</status>` +
	`<processType>AutoLaunchedFlow</processType><start><triggerType>RecordAfterSave</triggerType></start>` +
	`<recordUpdates><name>U1</name></recordUpdates><recordUpdates><name>U2</name></recordUpdates>` +
	`<recordUpdates><name>U3</name></recordUpdates><recordUpdates><name>U4</name></recordUpdates></Flow>`

func flowCheck(t *testing.T, name, xml string, files map[string][]byte) MetadataView {
	t.Helper()
	c := metadeploy.Checked{Component: mdapi.Component{Type: "Flow", FullName: name, FileName: "flows/" + name + ".flow", Node: node(t, xml)}, Outcome: metadeploy.OutcomeStored}
	return ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c}, Files: files}, nil, "", nil)
}

func TestFlowItemNamesReasons(t *testing.T) {
	v := flowCheck(t, "F", flowFile, map[string][]byte{"flows/F.flow": []byte(flowFile)})
	if len(v.Items) != 1 {
		t.Fatalf("items = %+v", v.Items)
	}
	it := v.Items[0]
	want := Codes["flow-inactive"] + " It can't run: processType AutoLaunchedFlow/RecordAfterSave, start, start and 4 more."
	if it.Code != "flow-inactive" || it.Severity != Blocker || it.Message != want {
		t.Fatalf("item = %+v\nwant message %q", it, want)
	}

	// Without the file's bytes the message is the code's alone.
	if v := flowCheck(t, "F", flowFile, nil); v.Items[0].Message != Codes["flow-inactive"] {
		t.Fatalf("no file: %q", v.Items[0].Message)
	}

	// Three reasons or fewer are all named, with no count; a draft keeps flow-stored.
	draft := `<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><processType>AutoLaunchedFlow</processType>` +
		`<recordUpdates><name>U</name></recordUpdates></Flow>`
	v = flowCheck(t, "D", draft, map[string][]byte{"flows/D.flow": []byte(draft)})
	if it := v.Items[0]; it.Code != "flow-stored" || it.Severity != Warning ||
		it.Message != Codes["flow-stored"]+" It can't run: processType AutoLaunchedFlow, start, recordUpdates U." {
		t.Fatalf("draft: %+v", it)
	}

	// A file that can't be read names the parse failure.
	v = flowCheck(t, "B", "<Flow/>", map[string][]byte{"flows/B.flow": []byte("not xml")})
	if it := v.Items[0]; !strings.HasPrefix(it.Message, Codes["flow-stored"]+" It can't run: The flow file can't be read: ") || strings.HasSuffix(it.Message, "..") {
		t.Fatalf("unreadable: %q", it.Message)
	}

	// An applied component gets no reasons.
	c := metadeploy.Checked{Component: mdapi.Component{Type: "Flow", FullName: "A", FileName: "flows/A.flow", Node: node(t, flowFile)}, Outcome: metadeploy.OutcomeApplied}
	v = ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c}, Files: map[string][]byte{"flows/A.flow": []byte(flowFile)}}, nil, "", nil)
	if it := v.Items[0]; it.Message != appliedMessage {
		t.Fatalf("applied: %+v", it)
	}
}

func TestFlowDefinitionRules(t *testing.T) {
	for _, tc := range []struct {
		xml  string
		sev  Severity
		code string
	}{
		{"<FlowDefinition><activeVersionNumber>1</activeVersionNumber></FlowDefinition>", Blocker, "flow-inactive"},
		{"<FlowDefinition><activeVersionNumber> 12 </activeVersionNumber></FlowDefinition>", Blocker, "flow-inactive"},
		{"<FlowDefinition><activeVersionNumber>0</activeVersionNumber></FlowDefinition>", Warning, "flow-stored"},
		{"<FlowDefinition><activeVersionNumber>-1</activeVersionNumber></FlowDefinition>", Warning, "flow-stored"},
		{"<FlowDefinition><activeVersionNumber>x</activeVersionNumber></FlowDefinition>", Warning, "flow-stored"},
		{"<FlowDefinition><description>d</description></FlowDefinition>", Warning, "flow-stored"},
	} {
		c := stored(t, "FlowDefinition", "X", tc.xml)
		v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c}}, nil, "", nil)
		if len(v.Items) != 1 {
			t.Fatalf("%s: %+v", tc.xml, v.Items)
		}
		if it := v.Items[0]; it.Type != "FlowDefinition" || it.Classification != StoredNotEnforced || it.Severity != tc.sev || it.Code != tc.code || it.Message != Codes[tc.code] {
			t.Fatalf("%s: %+v", tc.xml, it)
		}
	}
}

func registerForTest(t *testing.T) {
	t.Helper()
	for _, tt := range [][2]string{{"AutoLaunchedFlow", ""}, {"AutoLaunchedFlow", "RecordBeforeSave"}, {"AutoLaunchedFlow", "RecordAfterSave"}} {
		flow.RegisterType(tt[0], tt[1])
		t.Cleanup(func() { flow.UnregisterType(tt[0], tt[1]) })
	}
	flow.Register("start")
	t.Cleanup(func() { flow.Unregister("start") })
}

func activeFlow(processType, trigger string) string {
	return `<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><label>F</label><status>Active</status>` +
		`<processType>` + processType + `</processType><start><object>Account</object><recordTriggerType>Create</recordTriggerType><triggerType>` + trigger + `</triggerType></start></Flow>`
}

func TestDryRunAcceptedFlowsNotInactive(t *testing.T) {
	registerForTest(t)
	for _, trig := range []string{"RecordBeforeSave", "RecordAfterSave"} {
		xml := activeFlow("AutoLaunchedFlow", trig)
		v := flowCheck(t, "F", xml, map[string][]byte{"flows/F.flow": []byte(xml)})
		for _, it := range v.Items {
			if it.Code == "flow-inactive" {
				t.Fatalf("%s: %+v", trig, it)
			}
		}
		if len(v.Items) != 1 || v.Items[0].Classification != Supported {
			t.Fatalf("%s: %+v", trig, v.Items)
		}
	}
}

func TestDryRunRefusedFlowStillInactive(t *testing.T) {
	registerForTest(t)
	for name, xml := range map[string]string{
		"screen": activeFlow("Flow", ""),
	} {
		v := flowCheck(t, "F", xml, map[string][]byte{"flows/F.flow": []byte(xml)})
		if len(v.Items) != 1 || v.Items[0].Code != "flow-inactive" || !strings.Contains(v.Items[0].Message, "It can't run: ") {
			t.Fatalf("%s: %+v", name, v.Items)
		}
	}
}

func TestDryRunScheduledFlowsNotInactive(t *testing.T) {
	registerForTest(t)
	flow.RegisterType("AutoLaunchedFlow", "Scheduled")
	t.Cleanup(func() { flow.UnregisterType("AutoLaunchedFlow", "Scheduled") })
	xml := strings.Replace(activeFlow("AutoLaunchedFlow", "Scheduled"), "<recordTriggerType>Create</recordTriggerType>", "<schedule><frequency>Daily</frequency><startDate>2026-12-18</startDate><startTime>12:00:00.000Z</startTime></schedule>", 1)
	flow.Register("decisions")
	t.Cleanup(func() { flow.Unregister("decisions") })
	path := strings.Replace(activeFlow("AutoLaunchedFlow", "RecordAfterSave"), "</start></Flow>", "<scheduledPaths><connector><targetReference>End</targetReference></connector><pathType>AsyncAfterCommit</pathType></scheduledPaths></start><decisions><name>End</name></decisions></Flow>", 1)
	for _, xml := range []string{xml, path} {
		v := flowCheck(t, "F", xml, map[string][]byte{"flows/F.flow": []byte(xml)})
		if len(v.Items) != 1 || v.Items[0].Classification != Supported {
			t.Fatal(v.Items)
		}
	}
}

// A Custom Error in a record-triggered flow is accepted; elsewhere the flow stays inactive.
func TestDryRunCustomErrorFlowsNotInactive(t *testing.T) {
	registerForTest(t)
	flow.Register("customErrors")
	t.Cleanup(func() { flow.Unregister("customErrors") })
	const toStop = "<start><connector><targetReference>Stop</targetReference></connector>"
	const element = "<customErrors><name>Stop</name><customErrorMessages><errorMessage>No</errorMessage></customErrorMessages></customErrors></Flow>"
	for _, trig := range []string{"RecordBeforeSave", "RecordAfterSave"} {
		xml := strings.Replace(strings.Replace(activeFlow("AutoLaunchedFlow", trig), "<start>", toStop, 1), "</Flow>", element, 1)
		v := flowCheck(t, "F", xml, map[string][]byte{"flows/F.flow": []byte(xml)})
		for _, it := range v.Items {
			if it.Code == "flow-inactive" {
				t.Fatalf("%s: %+v", trig, it)
			}
		}
		if len(v.Items) != 1 || v.Items[0].Classification != Supported {
			t.Fatalf("%s: %+v", trig, v.Items)
		}
	}
	xml := `<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><label>F</label><status>Active</status>` +
		`<processType>AutoLaunchedFlow</processType>` + toStop + `</start>` + element
	v := flowCheck(t, "F", xml, map[string][]byte{"flows/F.flow": []byte(xml)})
	if len(v.Items) != 1 || v.Items[0].Code != "flow-inactive" || !strings.Contains(v.Items[0].Message, "It can't run: ") {
		t.Fatalf("autolaunched: %+v", v.Items)
	}
}

func registerSubflows(t *testing.T) {
	registerForTest(t)
	flow.Register("subflows")
	t.Cleanup(func() { flow.Unregister("subflows") })
}

// A flow in the import that its own versions, definition or file decide about.
func TestDryRunSubflowTargetVersions(t *testing.T) {
	registerSubflows(t)
	file := func(status, process, rest string) string {
		return `<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><status>` + status + `</status><processType>` + process + `</processType>` + rest + `</Flow>`
	}
	good, screen := file("Active", "AutoLaunchedFlow", "<start></start>"), file("Active", "Flow", "<start></start>")
	draft, draftScreen := strings.Replace(good, "Active", "Draft", 1), strings.Replace(screen, "Active", "Draft", 1)
	defines := func(n string) string {
		return "<FlowDefinition><activeVersionNumber>" + n + "</activeVersionNumber></FlowDefinition>"
	}
	caller := file("Active", "AutoLaunchedFlow", `<start><connector><targetReference>Call</targetReference></connector></start><subflows><name>Call</name><flowName>child</flowName></subflows>`)
	for name, tc := range map[string]struct {
		stored     string // the process type of the tenant's Child
		versions   [][2]string
		definition string
		ok         bool
	}{
		"only in the tenant":               {stored: "AutoLaunchedFlow", ok: true},
		"nowhere":                          {},
		"a definition without a version":   {definition: defines("1")},
		"the import replaces the tenant's": {stored: "AutoLaunchedFlow", versions: [][2]string{{"Child", screen}}},
		"the active version, not the last": {versions: [][2]string{{"Child-1", good}, {"Child-2", draftScreen}}, ok: true},
		"the last of inactive versions":    {versions: [][2]string{{"Child-1", draft}, {"Child-2", draftScreen}}},
		"the definition picks the version": {versions: [][2]string{{"Child-1", draft}, {"Child-2", screen}}, definition: defines("1"), ok: true},
		"a file that can't be read":        {versions: [][2]string{{"Child", "not xml"}}, ok: true},
	} {
		r := metadeploy.CheckResult{Files: map[string][]byte{"flows/Parent.flow": []byte(caller)}, StoredFlows: map[string]flow.Target{}}
		if tc.stored != "" {
			r.StoredFlows["child"] = flow.Target{ProcessType: tc.stored}
		}
		add := func(kind, name, path, xml string) {
			r.Components = append(r.Components, metadeploy.Checked{Component: mdapi.Component{Type: kind, FullName: name, FileName: path, Node: node(t, xml)}, Outcome: metadeploy.OutcomeStored})
		}
		for _, v := range tc.versions {
			path := "flows/" + v[0] + ".flow"
			r.Files[path] = []byte(v[1])
			add("Flow", v[0], path, good)
		}
		add("Flow", "Parent", "flows/Parent.flow", caller)
		if tc.definition != "" {
			add("FlowDefinition", "Child", "flowDefinitions/Child.flowDefinition", tc.definition)
		}
		var parent Item
		for _, it := range ClassifyMetadata(r, nil, "", nil).Items {
			if it.Name == "Parent" {
				parent = it
			}
		}
		if (parent.Classification == Supported) != tc.ok || !tc.ok && (parent.Code != "flow-inactive" || !strings.Contains(parent.Message, "child")) {
			t.Errorf("%s: %+v", name, parent)
		}
	}
}

func TestDryRunSubflowReasonsCounted(t *testing.T) {
	registerSubflows(t)
	var calls string
	for _, n := range []string{"A", "B", "C", "D"} {
		calls += "<subflows><name>" + n + "</name><flowName>Gone</flowName></subflows>"
	}
	xml := `<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><status>Active</status><processType>AutoLaunchedFlow</processType><start><connector><targetReference>A</targetReference></connector></start>` + calls + `</Flow>`
	v := flowCheck(t, "F-2", xml, map[string][]byte{"flows/F-2.flow": []byte(xml)})
	want := Codes["flow-inactive"] + " A (Subflow) - The flow Gone doesn't exist. B (Subflow) - The flow Gone doesn't exist. C (Subflow) - The flow Gone doesn't exist. And 1 more."
	if len(v.Items) != 1 || v.Items[0].Message != want {
		t.Fatalf("%+v\nwant %q", v.Items, want)
	}
}

// An active before-delete flow that the checker accepts is not reported as
// inactive; one the checker refuses still is.
func TestDryRunDeleteFlows(t *testing.T) {
	registerForTest(t)
	flow.RegisterType("AutoLaunchedFlow", "RecordBeforeDelete")
	t.Cleanup(func() { flow.UnregisterType("AutoLaunchedFlow", "RecordBeforeDelete") })
	accepted := strings.Replace(activeFlow("AutoLaunchedFlow", "RecordBeforeDelete"), "<recordTriggerType>Create</recordTriggerType>", "<recordTriggerType>Delete</recordTriggerType>", 1)
	v := flowCheck(t, "F", accepted, map[string][]byte{"flows/F.flow": []byte(accepted)})
	if len(v.Items) != 1 || v.Items[0].Classification != Supported {
		t.Fatalf("%+v", v.Items)
	}
	refused := activeFlow("AutoLaunchedFlow", "RecordBeforeDelete") // a save event on a delete flow
	v = flowCheck(t, "F", refused, map[string][]byte{"flows/F.flow": []byte(refused)})
	if len(v.Items) != 1 || v.Items[0].Code != "flow-inactive" || !strings.Contains(v.Items[0].Message, "It can't run: ") {
		t.Fatalf("%+v", v.Items)
	}
}
