package flow

import (
	"slices"
	"strings"
	"testing"

	"salescompel/internal/flow/value"
	"salescompel/internal/metadata"
)

func processCatalog(t *testing.T) *metadata.Snapshot {
	t.Helper()
	registerTypeForTest(t, "Workflow", "")
	registerTypeForTest(t, "InvocableProcess", "")
	registerForTest(t, "actionCalls", "subflows")
	return beforeCatalog(t)
}

func pbMeta(name, kind, val string) string {
	return "<processMetadataValues><name>" + name + "</name><value><" + kind + ">" + val + "</" + kind + "></value></processMetadataValues>"
}

func pbVar(name, kind, opts string) string {
	return "<variables><name>" + name + "</name><dataType>" + kind + "</dataType>" + opts + "</variables>"
}

const pbRecord = "<objectType>Account</objectType><isCollection>false</isCollection><isInput>true</isInput>"
const pbStart = "<startElementReference>First</startElementReference>"
const pbFirst = "<decisions><name>First</name></decisions>"

func pbFile(trigger, current, prior, start, body string, repeat bool) string {
	meta := pbMeta("ObjectType", "stringValue", "Account") + pbMeta("TriggerType", "stringValue", trigger) +
		pbMeta("ObjectVariable", "elementReference", current) + pbMeta("OldObjectVariable", "elementReference", prior)
	if repeat {
		meta += pbMeta("RecursiveCountVariable", "elementReference", "RepeatCount")
		body += pbVar("RepeatCount", "Number", "<isInput>true</isInput>")
	}
	return "<Flow>" + meta + "<processType>Workflow</processType>" + start + body +
		pbVar(current, "SObject", pbRecord+"<isOutput>true</isOutput>") + pbVar(prior, "SObject", pbRecord) + "</Flow>"
}

func TestCompileProcess(t *testing.T) {
	snap := processCatalog(t)
	for _, tc := range []struct {
		trigger, current, prior string
		repeat                  bool
	}{
		{"onAllChanges", "myVariable_current", "myVariable_old", false},
		{"onCreateOnly", "row", "rowBefore", false},
		{"onAllChanges", "TicketNow", "TicketThen", true},
	} {
		t.Run(tc.current, func(t *testing.T) {
			body := strings.NewReplacer("CURRENT", tc.current, "OLD_ROW", tc.prior).Replace(`
<decisions><name>First</name><rules><name>different</name><conditions><leftValueReference>CURRENT.Name</leftValueReference><operator>NotEqualTo</operator><rightValue><elementReference>OLD_ROW.Name</elementReference></rightValue></conditions></rules></decisions>
<formulas><name>changed</name><dataType>Boolean</dataType><expression>OR(ISNEW(),ISCHANGED({!CURRENT.Name}),PRIORVALUE({!CURRENT.Name}) = '{!CURRENT.Missing}')</expression></formulas>
<variables><name>CURRENTExtra</name><dataType>String</dataType></variables>
<recordUpdates><name>change</name><inputReference>CURRENT</inputReference><inputAssignments><field>Description</field><value><stringValue>CURRENT {! CURRENT.Name } {!OLD_ROW.Name} {!CURRENTExtra}</stringValue></value></inputAssignments></recordUpdates>`)
			file := []byte(pbFile(tc.trigger, tc.current, tc.prior, pbStart, body, tc.repeat))
			if _, report := Compile(nil, file); !report.Supported {
				t.Fatal(report)
			}
			g, r := Compile(snap, file)
			if !r.Supported {
				t.Fatal(r)
			}
			tr := g.Trigger
			if tr == nil || !tr.Process || tr.Repeat != tc.repeat || !tr.AfterSave || tr.Object != "Account" || !tr.OnCreate || tr.OnUpdate != (tc.trigger == "onAllChanges") || g.Start != "First" {
				t.Fatalf("trigger %+v, start %q", tr, g.Start)
			}
			if g.Resources[tc.current] != nil || g.Resources[tc.prior] != nil || g.Resources["$Record"] == nil || g.Resources["$Record__Prior"] == nil {
				t.Fatal(g.Resources)
			}
			f := g.Resources["changed"].Formula
			if !strings.Contains(f.Source, "ISCHANGED({!$Record.Name})") || !strings.Contains(f.Source, "'{!"+tc.current+".Missing}'") {
				t.Fatal(f.Source)
			}
			if f.Checked == nil || !slices.Contains(f.Refs, "$Record.Name") || !slices.Contains(f.Refs, "$Record__Prior.Name") {
				t.Fatal(f)
			}
			cond := g.Nodes["First"].Rules[0].Conditions[0]
			op := g.Nodes["change"].Record
			if cond.Left != "$Record.Name" || cond.Right.Ref != "$Record__Prior.Name" || op.Input != "$Record" {
				t.Fatal(cond, op)
			}
			got := op.Assignments[0].Value.Literal.Param().(string)
			if got != tc.current+" {!$Record.Name} {!$Record__Prior.Name} {!"+tc.current+"Extra}" {
				t.Fatal(got)
			}
		})
	}
}

func TestCompileProcessStart(t *testing.T) {
	snap := processCatalog(t)
	const connector = "<connector><targetReference>First</targetReference></connector>"
	for _, start := range []string{"<start>" + connector + "</start>", pbStart + "<start>" + connector + "</start>"} {
		g, r := Compile(snap, []byte(pbFile("onAllChanges", "now", "old", start, pbFirst, false)))
		if !r.Supported || g.Start != "First" {
			t.Fatal(r)
		}
	}
	for _, start := range []string{"<start>" + connector + "<filters/></start>", pbStart + "<start><connector><targetReference>Other</targetReference></connector></start>"} {
		g, r := Compile(snap, []byte(pbFile("onAllChanges", "now", "old", start, pbFirst+"<decisions><name>Other</name></decisions>", false)))
		if g != nil || len(r.Reasons) == 0 {
			t.Fatal(start, r)
		}
	}
}

func TestCompileProcessOutcomeCondition(t *testing.T) {
	snap := processCatalog(t)
	body := `<decisions><name>First</name><rules><name>matches</name><conditions><leftValueReference>isChangedRule_2</leftValueReference><operator>EqualTo</operator><rightValue><booleanValue>true</booleanValue></rightValue></conditions></rules></decisions>
<decisions><name>Check</name><rules><name>isChangedRule_2</name></rules></decisions>`
	file := pbFile("onAllChanges", "now", "old", pbStart, body, false)
	g, r := Compile(snap, []byte(file))
	if !r.Supported {
		t.Fatal(r)
	}
	if out := g.Resources["isChangedRule_2"]; out == nil || out.Kind != "rules" || out.Type.Kind != value.KBoolean || out.Input || out.Output {
		t.Fatal(out)
	}
	assign := `<assignments><name>Write</name><assignmentItems><assignToReference>isChangedRule_2</assignToReference><operator>Assign</operator><value><booleanValue>false</booleanValue></value></assignmentItems></assignments>`
	_, r = Compile(snap, []byte(strings.Replace(file, "</Flow>", assign+"</Flow>", 1)))
	wantRecordReason(t, r, CodeUnsupportedOption, "isChangedRule_2")
}

func TestCompileProcessRefusals(t *testing.T) {
	snap := processCatalog(t)
	file := pbFile("onAllChanges", "ticket", "beforeTicket", pbStart, pbFirst, false)
	action := func(kind string) string {
		return "<actionCalls><name>call_" + kind + "</name><actionType>" + kind + "</actionType><actionName>x</actionName></actionCalls>"
	}
	for _, tc := range []struct{ old, new, code, detail string }{
		{pbMeta("ObjectType", "stringValue", "Account"), "", CodeInvalidReference, ""},
		{"Account", "Unknown", CodeInvalidReference, "Unknown"},
		{pbStart, "", CodeInvalidReference, "start"},
		{pbStart, "<start/>", CodeInvalidReference, "start"},
		{pbStart, "<startElementReference>Absent</startElementReference>", CodeInvalidReference, "Absent"},
		{pbMeta("ObjectVariable", "elementReference", "ticket"), "", CodeInvalidReference, "ObjectVariable"},
		{pbVar("beforeTicket", "SObject", pbRecord), "", CodeInvalidReference, "beforeTicket"},
		{"onAllChanges", "onUpdateOnly", CodeUnsupportedOption, "onUpdateOnly"},
		{pbFirst, pbFirst + "<apexPluginCalls><name>CallApex</name></apexPluginCalls>", CodeUnsupportedOption, "apexPluginCalls"},
		{pbFirst, pbFirst + action("apex"), CodeUnsupportedOption, "apex"},
		{pbFirst, pbFirst + action("chatterPost"), CodeUnsupportedOption, "chatterPost"},
		{pbFirst, pbFirst + action("flow"), CodeUnsupportedOption, "flow"},
		{pbFirst, pbFirst + action("emailAlert"), CodeUnsupportedOption, "email templates"},
		{pbFirst, pbFirst + "<waits><name>Wait</name></waits>", CodeUnsupportedOption, "wait"},
		{pbFirst, pbFirst + afterAssignment("beforeTicket.Name"), CodeInvalidReference, "beforeTicket.Name"},
		{pbFirst, pbFirst + afterAssignment("ticket.Owner.Name"), CodeUnsupportedOption, "ticket.Owner.Name"},
		{pbFirst, pbFirst + "<formulas><name>F</name><dataType>String</dataType><expression>{!ticket.NoSuch}</expression></formulas>", CodeInvalidReference, "ticket.NoSuch"},
	} {
		t.Run(tc.code+"/"+tc.detail, func(t *testing.T) {
			g, r := Compile(snap, []byte(strings.ReplaceAll(file, tc.old, tc.new)))
			if g != nil {
				t.Fatal(g)
			}
			wantRecordReason(t, r, tc.code, tc.detail)
		})
	}
	g, r := Compile(snap, []byte(strings.Replace(file, pbFirst, pbFirst+action("chatterPost")+action("emailAlert"), 1)))
	if g != nil || len(r.Reasons) != 2 || r.Reasons[0].Name != "call_chatterPost" || !strings.Contains(r.Reasons[1].Message, "email templates") {
		t.Fatal(r)
	}
}

func TestCompileInvocableProcess(t *testing.T) {
	snap := processCatalog(t)
	body := pbVar("SObject", "SObject", pbRecord) + pbVar("SObjectId", "String", "<isInput>true</isInput>") +
		`<recordLookups><name>First</name><object>Account</object><filters><field>Id</field><operator>EqualTo</operator><value><elementReference>SObjectId</elementReference></value></filters><getFirstRecordOnly>true</getFirstRecordOnly><outputReference>SObject</outputReference></recordLookups>`
	g, r := Compile(snap, []byte("<Flow><processType>InvocableProcess</processType>"+pbStart+body+"</Flow>"))
	if !r.Supported || g.Trigger != nil || g.Start != "First" || !slices.Equal(g.Inputs, []string{"SObject", "SObjectId"}) {
		t.Fatal(g, r)
	}
	if op := g.Nodes["First"].Record; op.Output != "SObject" || op.Filters[0].Value.Ref != "SObjectId" {
		t.Fatal(op)
	}
}
