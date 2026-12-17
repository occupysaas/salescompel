package dryrun

import (
	"strings"
	"testing"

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
	want := Codes["flow-inactive"] + " It can't run: processType AutoLaunchedFlow/RecordAfterSave, start, recordUpdates U1 and 3 more."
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
