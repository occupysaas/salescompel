package flow

import (
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

const callVar = "<variables><name>x</name><dataType>String</dataType></variables>"
const subCall = "<subflows><name>Call</name><flowName>Child</flowName><storeOutputAutomatically>true</storeOutputAutomatically>"

func callGraph(t *testing.T, body string) *Graph {
	t.Helper()
	registerForTest(t, "subflows", "actionCalls")
	g, r := compileSample(t, "<Flow><processType>AutoLaunchedFlow</processType><start/>"+body+"</Flow>")
	if !r.Supported {
		t.Fatal(r)
	}
	return g
}
func TestSubflowCompiled(t *testing.T) {
	n := callGraph(t, callVar+subCall+"<inputAssignments><name>in</name><value><elementReference>x</elementReference></value></inputAssignments><outputAssignments><name>out</name><assignToReference>x</assignToReference></outputAssignments><connector><targetReference>End</targetReference></connector></subflows><assignments><name>End</name></assignments>").Nodes["Call"]
	op := n.Subflow
	if !n.Boundary() || op.Flow != "Child" || !op.Auto || n.Next != "End" || len(op.Inputs) != 1 || op.Inputs[0].Name != "in" || op.Inputs[0].Value.Ref != "x" || len(op.Outputs) != 1 || op.Outputs[0] != (CallOutput{"out", "x"}) {
		t.Fatal(n, op)
	}
	refusal(t, "<start/>"+subCall+"<faultConnector/></subflows>", CodeUnsupportedOption, "faultConnector")
}
func TestSubflowAutoOutputReference(t *testing.T) {
	assign := "<assignments><name>A</name><assignmentItems><assignToReference>x</assignToReference><operator>Assign</operator><value><elementReference>Call.y</elementReference></value></assignmentItems></assignments>"
	decision := "<decisions><name>D</name><rules><conditions><leftValueReference>Call.y</leftValueReference><operator>EqualTo</operator><rightValue><stringValue>ok</stringValue></rightValue></conditions></rules></decisions>"
	suffix := callVar + subCall + "</subflows>"
	if !callGraph(t, assign+decision+suffix).Deferred["Call.y"] {
		t.Fatal("missing deferred reference")
	}
	refusal(t, "<start/>"+strings.Replace(assign, ">x<", ">Call.y<", 1)+suffix, CodeUnsupportedOption, "Call.y")
	refusal(t, "<start/><formulas><name>f</name><dataType>String</dataType><expression>{!Call.y}</expression></formulas>"+suffix, CodeUnsupportedOption, "Call.y")
	_, report := Compile(&metadata.Snapshot{}, []byte("<Flow><processType>AutoLaunchedFlow</processType><start/><formulas><name>f</name><dataType>String</dataType><expression>{!CALL.y}</expression></formulas>"+suffix+"</Flow>"))
	if len(report.Reasons) != 1 || report.Reasons[0].Code != CodeUnsupportedOption {
		t.Fatal(report)
	}

}
func mailInput(name string) string {
	return "<inputParameters><name>" + name + "</name><value><stringValue>v</stringValue></value></inputParameters>"
}
func mailCall(kind, extra string) string {
	return "<actionCalls><name>Mail</name><actionName>emailSimple</actionName><actionType>" + kind + "</actionType>" + extra + "</actionCalls>"
}
func TestEmailActionCompiled(t *testing.T) {
	n := callGraph(t, mailCall("emailSimple", mailInput("recipientId")+mailInput("unknown")+"<faultConnector><targetReference>End</targetReference></faultConnector><storeOutputAutomatically>true</storeOutputAutomatically>")+"<assignments><name>End</name></assignments>").Nodes["Mail"]
	a := n.Action
	if !n.Boundary() || a.Type != "emailSimple" || a.Name != "emailSimple" || !a.Auto || len(a.Inputs) != 1 || a.Inputs[0].Name != "recipientId" || n.Fault != "End" {
		t.Fatal(n, a)
	}
}
func TestActionRefusals(t *testing.T) {
	registerForTest(t, "actionCalls")
	for _, kind := range strings.Fields("emailAlert chatterPost quickAction submit apex") {
		refusal(t, "<start/>"+mailCall(kind, ""), CodeUnsupportedOption, kind+" actions aren't supported in flows yet")
	}
	for _, name := range strings.Fields("emailTemplateId attachmentId attachmentIdCollection senderAddress addThreadingTokenToBody addThreadingTokenToSubject senderType") {
		refusal(t, "<start/>"+mailCall("emailSimple", mailInput("recipientId")+mailInput(name)), CodeUnsupportedOption, name)
	}
	refusal(t, "<start/>"+mailCall("emailSimple", ""), CodeUnsupportedOption, "Mail (Action) - Provide at least one email recipient.")
}
func TestCallsRefusedBeforeSave(t *testing.T) {
	registerForTest(t, "actionCalls", "subflows")
	for _, kind := range []string{"actionCalls", "subflows"} {
		_, r := Compile(beforeCatalog(t), beforeXML("Create", "", "<"+kind+"><name>X</name></"+kind+">"))
		if len(r.Reasons) != 1 || !strings.Contains(r.Reasons[0].Message, "before-save") {
			t.Fatal(r)
		}
	}
}
