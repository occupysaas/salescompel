package flow

import (
	"os"
	"salescompel/internal/metadata"
	"slices"
	"strings"
	"testing"
)

func compileSample(t *testing.T, body string) (*Graph, Report) {
	t.Helper()
	registerTypeForTest(t, "AutoLaunchedFlow", "")
	registerForTest(t, "assignments", "decisions", "start", "variables", "constants", "formulas", "textTemplates", "loops", "recordCreates")
	return Compile(nil, []byte(body))
}
func TestCompileProbeFlow(t *testing.T) {
	b, err := os.ReadFile("testdata/run/probe-logic.flow")
	if err != nil {
		t.Fatal(err)
	}
	g, r := compileSample(t, string(b))
	if !r.Supported {
		t.Fatal(r)
	}
	if g.Start != "Dispatch" || !slices.Equal(g.Inputs, strings.Fields("acctId failMe inMaybe inN inName loops mode name")) || len(g.Nodes["Calc"].Assign) != 6 || len(g.Nodes["Dispatch"].Rules) != 1 {
		t.Fatal(g)
	}
}
func refusal(t *testing.T, body, code, detail string) {
	t.Helper()
	g, r := compileSample(t, "<Flow><processType>AutoLaunchedFlow</processType>"+body+"</Flow>")
	if g != nil || r.Supported {
		t.Fatal(g, r)
	}
	for _, reason := range r.Reasons {
		if reason.Code == code && strings.Contains(reason.Message, detail) {
			return
		}
	}
	t.Fatal(r)
}
func TestRefusesUnknownOption(t *testing.T) {
	_, r := compileSample(t, "<Flow><processType>AutoLaunchedFlow</processType><start/><assignments><name>A</name><foo/></assignments></Flow>")
	if !slices.Equal(r.Reasons, []Reason{{"assignments", "A", "unsupported-option", "foo isn't supported in flows yet"}}) {
		t.Fatal(r)
	}
}
func TestRefusesDanglingConnectorUnreachable(t *testing.T) {
	refusal(t, "<decisions><name>D</name><defaultConnector><targetReference>missing</targetReference></defaultConnector></decisions>", "invalid-reference", "missing")
}
func TestRefusesIsChangedOutsideTrigger(t *testing.T) {
	refusal(t, `<variables><name>rec</name><dataType>SObject</dataType><objectType>Account</objectType></variables>
<decisions><name>D</name><rules><conditions><leftValueReference>rec.Name</leftValueReference><operator>IsChanged</operator><rightValue><booleanValue>true</booleanValue></rightValue></conditions></rules></decisions>`, "unsupported-option", "IsChanged")
}
func TestRefusesRelationshipMerge(t *testing.T) {
	refusal(t, "<variables><name>acct</name><dataType>SObject</dataType><objectType>Account</objectType></variables><textTemplates><name>T</name><text>{!acct.Owner.Name}</text></textTemplates>", "unsupported-option", "acct.Owner.Name")
}
func TestCheckKeepsPlan66Shape(t *testing.T) {
	r := Check(fixture(t))
	if r.Supported || r.Reasons[0].Code != CodeRuntimeMissing || r.Reasons[0].Element != "processType" {
		t.Fatal(r)
	}
}

func TestCompileResourceAndRecordConnectors(t *testing.T) {
	g, r := compileSample(t, `<Flow><processType>AutoLaunchedFlow</processType><start/>
 <recordCreates><name>save</name><object>Unknown</object><connector><targetReference>L</targetReference></connector><faultConnector><targetReference>L</targetReference></faultConnector></recordCreates>
 <loops><name>L</name><collectionReference>names</collectionReference><iterationOrder>Desc</iterationOrder><assignNextValueToReference>item</assignNextValueToReference><nextValueConnector><targetReference>save</targetReference></nextValueConnector></loops>
 <variables><name>names</name><dataType>String</dataType><isCollection>true</isCollection></variables>
 <variables><name>item</name><dataType>String</dataType></variables>
 <formulas><name>f</name><dataType>String</dataType><expression>{!item}</expression></formulas>
 <textTemplates><name>message</name><text> x {!item} </text></textTemplates>
 </Flow>`)
	if !r.Supported {
		t.Fatal(r)
	}
	n := g.Nodes["save"]
	loop := g.Nodes["L"].Loop
	if g.Resources["L"].Type.Collection || n.Kind != "recordCreates" || n.Next != "L" || n.Fault != "L" || n.Record == nil || n.Record.Op != "create" || loop.NextValue != "save" || loop.IterationOrder != "Desc" {
		t.Fatal(n, loop)
	}
	if !slices.Equal(g.Resources["f"].Formula.Refs, []string{"item"}) || !slices.Equal(g.Resources["message"].Template, []Part{{Text: " x "}, {Ref: "item"}, {Text: " "}}) {
		t.Fatal(g.Resources)
	}
}
func TestCompileOrderedReasons(t *testing.T) {
	_, r := compileSample(t, `<Flow><processType>Other</processType><start/><assignments><name>A</name><first/><connector><targetReference>missing</targetReference></connector><last/></assignments><screens><name>S</name></screens></Flow>`)
	want := []string{"Other", "first", "missing", "last", "S"}
	if len(r.Reasons) != len(want) {
		t.Fatal(r)
	}
	for i, s := range want {
		reason := r.Reasons[i]
		if !strings.Contains(reason.Name+" "+reason.Message, s) {
			t.Fatal(r)
		}
	}
}
func TestRefusesInvalidOperands(t *testing.T) {
	refusal(t, `<variables><name>b</name><dataType>Boolean</dataType><value><numberValue>1</numberValue></value></variables>`, CodeUnsupportedOption, "default value type")
	refusal(t, `<formulas><name>f</name><dataType>Boolean</dataType><expression>{!missing}</expression></formulas>`, CodeInvalidReference, "missing")
	refusal(t, `<textTemplates><name>t</name><text>{!$Flow.CurrentStage}</text></textTemplates>`, CodeUnsupportedOption, "$Flow.CurrentStage")
	refusal(t, `<start><schedule/></start>`, CodeRuntimeMissing, msgRuntimeMissing)
}
func TestCompileCustomConditionLogic(t *testing.T) {
	for _, s := range []string{"1 AND (2 OR 3)", "and", "or"} {
		if !validConditionLogic(s, 3) {
			t.Error(s)
		}
	}
	for _, s := range []string{"1 and", "4", "1 and ()", "(1 or 2", "1 2"} {
		if validConditionLogic(s, 3) {
			t.Error(s)
		}
	}
}

func TestCompileRecordFieldReference(t *testing.T) {
	registerTypeForTest(t, "AutoLaunchedFlow", "")
	registerForTest(t, "start", "variables", "textTemplates")
	src := []byte(`<Flow><processType>AutoLaunchedFlow</processType><start/><textTemplates><name>t</name><text>{!acct.Name}</text></textTemplates><variables><name>acct</name><dataType>SObject</dataType><objectType>Account</objectType></variables></Flow>`)
	snap := metadata.Snapshot{Objects: []metadata.Object{{Name: "Account", Fields: []metadata.Field{{Name: "Name", Type: "string"}}}}}
	if _, r := Compile(&snap, src); !r.Supported {
		t.Fatal(r)
	}
	snap.Objects[0].Fields = nil
	if _, r := Compile(&snap, src); len(r.Reasons) != 1 || r.Reasons[0].Code != CodeInvalidReference || !strings.Contains(r.Reasons[0].Message, "acct.Name") {
		t.Fatal(r)
	}
	if _, r := Compile(nil, src); !r.Supported {
		t.Fatal(r)
	}
}

func TestCompileUnregisteredTargets(t *testing.T) {
	for _, tc := range []struct{ kind, use string }{
		{"actionCalls", "<assignments><name>A</name><connector><targetReference>X</targetReference></connector></assignments>"},
		{"choices", "<textTemplates><name>T</name><text>{!X}</text></textTemplates>"},
		{"dynamicChoiceSets", "<textTemplates><name>T</name><text>{!X}</text></textTemplates>"},
		{"collectionProcessors", "<textTemplates><name>T</name><text>{!X.Field}</text></textTemplates>"},
	} {
		_, r := compileSample(t, "<Flow><processType>AutoLaunchedFlow</processType><start/>"+tc.use+"<"+tc.kind+"><name>X</name></"+tc.kind+"></Flow>")
		if !slices.Equal(r.Reasons, []Reason{{tc.kind, "X", CodeRuntimeMissing, msgRuntimeMissing}}) {
			t.Fatal(r)
		}
	}
}
func TestCompileDuplicateUnregisteredName(t *testing.T) {
	refusal(t, "<start/><screens><name>X</name></screens><assignments><name>X</name></assignments>", CodeInvalidReference, "X")
}
func TestCompileUnsupportedGlobals(t *testing.T) {
	for _, ref := range strings.Fields("$GlobalConstant.True $GlobalConstant.EmptyString $Record $User $Label $Organization $User.Id") {
		refusal(t, "<start/><textTemplates><name>T</name><text>{!"+ref+"}</text></textTemplates>", CodeUnsupportedOption, ref)
	}
}
func TestCompileMissingStart(t *testing.T) {
	g, r := compileSample(t, "<Flow><processType>AutoLaunchedFlow</processType></Flow>")
	if g != nil || !slices.Equal(r.Reasons, []Reason{{"start", "", CodeInvalidReference, "The flow has no start element"}}) {
		t.Fatal(g, r)
	}
}
func TestCompileProbeBuilderMetadata(t *testing.T) {
	registerRecords(t)
	b, err := os.ReadFile("../../compat/fixtures/plan-67/force-app/main/default/flows/P67_Probe.flow-meta.xml")
	if err != nil {
		t.Fatal(err)
	}
	block := "<processMetadataValues><name>Dispatch</name><value><stringValue>builder</stringValue></value></processMetadataValues>"
	headers := block + block
	for _, k := range strings.Fields("areMetricsLoggedToDataCloud isTemplate timeZoneSidKey isAdditionalPermissionRequiredToRun sourceTemplate migratedFromWorkflowRuleName customProperties") {
		headers += "<" + k + "><name>Dispatch</name></" + k + ">"
	}
	src := strings.ReplaceAll(string(b), "<value>", "<value>"+block)
	src = strings.Replace(src, "</Flow>", headers+"</Flow>", 1)
	if _, r := Compile(nil, []byte(src)); !r.Supported {
		t.Fatal(r)
	}
}
func TestCompileAdditionalPermissionRequired(t *testing.T) {
	const body = "<Flow><processType>AutoLaunchedFlow</processType><start><connector><targetReference>a</targetReference></connector></start><assignments><name>a</name></assignments>%s</Flow>"
	for _, v := range []string{"", "<isAdditionalPermissionRequiredToRun>false</isAdditionalPermissionRequiredToRun>"} {
		if _, r := compileSample(t, strings.Replace(body, "%s", v, 1)); !r.Supported {
			t.Fatal(v, r)
		}
	}
	g, r := compileSample(t, strings.Replace(body, "%s", "<isAdditionalPermissionRequiredToRun>true</isAdditionalPermissionRequiredToRun>", 1))
	want := []Reason{{"isAdditionalPermissionRequiredToRun", "", CodeUnsupportedOption, "isAdditionalPermissionRequiredToRun isn't supported in flows yet"}}
	if g != nil || !slices.Equal(r.Reasons, want) {
		t.Fatal(g, r)
	}
}

func TestCompileRunInMode(t *testing.T) {
	const body = "<Flow><processType>AutoLaunchedFlow</processType><runInMode>%s</runInMode><start><connector><targetReference>a</targetReference></connector></start><assignments><name>a</name></assignments></Flow>"
	for _, v := range []string{"DefaultMode", "SystemModeWithSharing", "SystemModeWithoutSharing"} {
		if _, r := compileSample(t, strings.Replace(body, "%s", v, 1)); !r.Supported {
			t.Fatal(v, r)
		}
	}
	// UserMode (API 68.0) must not run as DefaultMode, which takes the caller's access.
	g, r := compileSample(t, strings.Replace(body, "%s", "UserMode", 1))
	want := []Reason{{"runInMode", "", CodeUnsupportedOption, "UserMode isn't supported in flows yet"}}
	if g != nil || !slices.Equal(r.Reasons, want) {
		t.Fatal(g, r)
	}
}
