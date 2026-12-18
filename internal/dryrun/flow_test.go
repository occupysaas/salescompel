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
		"screen":       activeFlow("Flow", ""),
		"beforeDelete": activeFlow("AutoLaunchedFlow", "RecordBeforeDelete"),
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
