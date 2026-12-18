package run

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

const childHeader = "<Flow><processType>AutoLaunchedFlow</processType>"
const childVar = "<variables><name>x</name><dataType>String</dataType><isInput>true</isInput><isOutput>true</isOutput><value><stringValue>default</stringValue></value></variables>"
const parentVar = "<variables><name>out</name><dataType>String</dataType><isOutput>true</isOutput></variables>"
const callStart = "<start><connector><targetReference>Call_Child</targetReference></connector></start>"
const childCall = "<subflows><name>Call_Child</name><flowName>Child</flowName>"
const mapOut = "<outputAssignments><name>x</name><assignToReference>out</assignToReference></outputAssignments>"

func childVersion(f *recordFixture, body string, active bool) {
	f.t.Helper()
	v, _, e := flow.AddVersion(f.t.Context(), f.db, "Child", []byte(childHeader+body+"</Flow>"), f.p.User)
	check(f.t, e)
	if active {
		rep, e := flow.Activate(f.t.Context(), f.db, "Child", v)
		check(f.t, e)
		if !rep.Supported {
			f.t.Fatal(rep)
		}
	}
}
func parentCall(f *recordFixture, params, more string) {
	f.t.Helper()
	g, rep := flow.Compile(&f.catalog, []byte(childHeader+callStart+parentVar+childCall+params+"</subflows>"+more+"</Flow>"))
	if !rep.Supported {
		f.t.Fatal(rep)
	}
	f.g = g
}
func expectOutput(t *testing.T, params, more, want string) {
	f := recordProbe(t)
	childVersion(f, "<start/>"+childVar, true)
	parentCall(f, params, more)
	r := f.run(nil)[0]
	if !r.OK || r.Outputs["out"] != want {
		t.Fatal(r)
	}
}

const passX = "<inputAssignments><name>x</name><value><stringValue>hello</stringValue></value></inputAssignments>"
const autoNext = "<storeOutputAutomatically>true</storeOutputAutomatically><connector><targetReference>A</targetReference></connector>"
const copyAuto = "<assignments><name>A</name><assignmentItems><assignToReference>out</assignToReference><operator>Assign</operator><value><elementReference>Call_Child.x</elementReference></value></assignmentItems></assignments>"

func TestSubflowInputsOutputs(t *testing.T) { expectOutput(t, passX+mapOut, "", "hello") }
func TestSubflowDefaults(t *testing.T)      { expectOutput(t, mapOut, "", "default") }
func TestSubflowNullText(t *testing.T) {
	expectOutput(t, strings.Replace(passX, "<stringValue>hello</stringValue>", "<elementReference>out</elementReference>", 1)+mapOut, "", "")
}
func TestSubflowAutoOutputs(t *testing.T) { expectOutput(t, passX+autoNext, copyAuto, "hello") }
func TestSubflowAutoOutputWrongType(t *testing.T) {
	f := recordProbe(t)
	childVersion(f, "<start/>"+childVar, true)
	for _, body := range []string{"<loops><name>A</name><collectionReference>Call_Child.x</collectionReference></loops>", strings.Replace(copyAuto, "<operator>Assign", "<operator>AssignCount", 1),
		"<decisions><name>A</name><rules><name>R</name><conditions><leftValueReference>Call_Child.x</leftValueReference><operator>GreaterThan</operator><rightValue><numberValue>1</numberValue></rightValue></conditions></rules></decisions>"} {
		parentCall(f, autoNext, body)
		r := f.run(nil)[0]
		if len(r.Errors) != 1 || r.Errors[0].StatusCode != "UNKNOWN_EXCEPTION" || r.Errors[0].Message == "" {
			t.Fatal(r)
		}
	}
}
func TestSubflowMissingChild(t *testing.T) {
	f := recordProbe(t)
	parentCall(f, "", "")
	r := f.run(nil)[0]
	if len(r.Errors) != 1 || r.Errors[0].Message != "Call_Child (Subflow) - The flow Child doesn't exist." {
		t.Fatal(r)
	}
}
func TestSubflowInactiveChild(t *testing.T) {
	f := recordProbe(t)
	childVersion(f, "<start/>"+childVar, false)
	parentCall(f, mapOut, "")
	if r := f.run(nil)[0]; r.Outputs["out"] != "default" {
		t.Fatal(r)
	}
	f.addUser("005000000000052AAA", policy.Permissions{})
	f.g.RunInMode = "SystemModeWithoutSharing"
	r := f.run(nil)[0]
	if len(r.Errors) != 1 || r.Errors[0].Message != "The flow Child has no active version." {
		t.Fatal(r)
	}
}
func TestSubflowChangedChild(t *testing.T) {
	f := recordProbe(t)
	childVersion(f, "<start/>"+childVar, true)
	parentCall(f, passX+mapOut, "")
	childVersion(f, "<start/>", true)
	if r := f.run(nil)[0]; !r.OK || r.Outputs["out"] != nil {
		t.Fatal(r)
	}
	childVersion(f, "<start/><variables><name>x</name><dataType>Number</dataType><isInput>true</isInput></variables>", true)
	r := f.run(nil)[0]
	if len(r.Errors) != 1 || r.Errors[0].StatusCode != "INVALID_INPUT" || r.Outputs["Flow__InterviewStatus"] != "Error" || r.Errors[0].Message != `Call_Child (Subflow) - The type for the input parameter "x" doesn't match the type for the assigned value.` {
		t.Fatal(r)
	}
}

const childLookup = "<start><connector><targetReference>Find</targetReference></connector></start><recordLookups><name>Find</name><object>Account</object><getFirstRecordOnly>true</getFirstRecordOnly><storeOutputAutomatically>true</storeOutputAutomatically></recordLookups>"

func TestSubflowBulkified(t *testing.T) {
	f := recordProbe(t)
	childVersion(f, childLookup, true)
	parentCall(f, "", "")
	ctx, a := f.tx.Automation(records.BeginCompositeUnit(t.Context()))
	rs, e := Run(ctx, f.tx, f.g, Origin{}, make([]input, 150), time.Now())
	check(t, e)
	for _, r := range rs {
		if !r.OK {
			t.Fatal(r)
		}
	}
	check(t, a.Reserve(99, 0, 0))
	if a.Reserve(100, 0, 0) == nil {
		t.Fatal("query not charged")
	}
}
func TestSubflowAfterSaveChargedOnce(t *testing.T) {
	f := recordProbe(t)
	childVersion(f, childLookup, true)
	installAfter(t, f, "Parent", "Account", "Create", "", "", strings.Replace(childCall, "Call_Child", "Step", 1)+"<connector><targetReference>Again</targetReference></connector></subflows>"+strings.Replace(childCall, "Call_Child", "Again", 1)+"</subflows>")
	ctx, a := f.tx.Automation(t.Context())
	rows := make([]records.BatchRow, 150)
	for j := range rows {
		rows[j].Data = map[string]any{"Name": "Parent"}
	}
	results, err := a.SaveBatch(ctx, records.ModeUser, "Account", rows)
	check(t, err)
	if len(results) != len(rows) {
		t.Fatal(len(results))
	}
	for _, row := range results {
		check(t, row.Err)
	}
	check(t, a.Reserve(98, 0, 0))
	if a.Reserve(99, 0, 0) == nil {
		t.Fatal("child lookup did not run")
	}
}
func TestSubflowTriggeredChild(t *testing.T) {
	f := recordProbe(t)
	childVersion(f, "<start><object>Account</object><triggerType>RecordAfterSave</triggerType><recordTriggerType>Create</recordTriggerType></start>", false)
	parentCall(f, "", "")
	r := f.run(nil)[0]
	if len(r.Errors) != 1 || r.Errors[0].Message != "The flow Child can't be called as a subflow." {
		t.Fatal(r)
	}
}
func TestSubflowCycleStops(t *testing.T) {
	f := recordProbe(t)
	childVersion(f, callStart+strings.Replace(childCall, "<flowName>Child", "<flowName>Parent", 1)+"</subflows>", false)
	_, _, e := flow.AddVersion(t.Context(), f.db, "Parent", []byte(childHeader+callStart+childCall+"</subflows></Flow>"), f.p.User)
	check(t, e)
	parentCall(f, "", "")
	r := f.run(nil)[0]
	if len(r.Errors) != 1 || r.Errors[0].StatusCode != "LIMIT_EXCEEDED" || strings.Count(r.Errors[0].Element, " > ") != 25 {
		t.Fatal(r)
	}
}
func TestSubflowSharesStepBudget(t *testing.T) {
	f := recordProbe(t)
	const loop = "<variables><name>items</name><dataType>String</dataType><isCollection>true</isCollection></variables><assignments><name>Fill</name><assignmentItems><assignToReference>items</assignToReference><operator>Add</operator><value><stringValue>one</stringValue></value></assignmentItems><connector><targetReference>Each</targetReference></connector></assignments><loops><name>Each</name><collectionReference>items</collectionReference><nextValueConnector><targetReference>Each</targetReference></nextValueConnector></loops>"
	childVersion(f, strings.Replace(callStart, "Call_Child", "Fill", 1)+loop, true)
	parentCall(f, "", "")
	old := maxSteps
	t.Cleanup(func() { maxSteps = old })
	maxSteps = 4
	if r := f.run(nil)[0]; !r.OK {
		t.Fatal(r)
	}
	maxSteps = 3
	r := f.run(nil)[0]
	if len(r.Errors) != 1 || r.Errors[0].StatusCode != "LIMIT_EXCEEDED" || r.Errors[0].Element != "Call_Child > Each" {
		t.Fatal(r)
	}
}
func TestSubflowFailure(t *testing.T) {
	f := recordProbe(t)
	const create = "<recordCreates><name>Create</name><object>Account</object><inputAssignments><field>Name</field><value><stringValue>Child write</stringValue></value></inputAssignments><connector><targetReference>Decide</targetReference></connector></recordCreates>"
	const decision = "<decisions><name>Decide</name><rules><name>Fail</name><conditions><leftValueReference>x</leftValueReference><operator>EqualTo</operator><rightValue><stringValue>second</stringValue></rightValue></conditions><connector><targetReference>Bad</targetReference></connector></rules></decisions>"
	childVersion(f, strings.Replace(callStart, "Call_Child", "Create", 1)+childVar+strings.Replace(create, "<stringValue>Child write</stringValue>", "<elementReference>x</elementReference>", 1)+decision+"<recordCreates><name>Bad</name><object>Account</object></recordCreates>", true)
	parentCall(f, strings.Replace(passX, "<stringValue>hello</stringValue>", "<elementReference>x</elementReference>", 1), childVar+strings.NewReplacer("<stringValue>Child write</stringValue>", "<elementReference>x</elementReference>", "Decide", "Call_Child").Replace(create))
	f.g.Start = "Create"
	rs := f.run(input{"x": []byte(`"first"`)}, input{"x": []byte(`"second"`)}, input{"x": []byte(`"third"`)})
	if !rs[0].OK || !rs[2].OK || len(rs[1].Errors) != 1 || rs[1].Errors[0].StatusCode != "REQUIRED_FIELD_MISSING" || rs[1].Errors[0].Element != "Call_Child > Bad" || rs[1].Errors[0].ElementKind != "recordCreates" {
		t.Fatal(rs)
	}
	f.names(map[string]int{"first": 2, "third": 2})
}

func TestSubflowAfterSaveChildFault(t *testing.T) {
	f := recordProbe(t)
	childVersion(f, strings.Replace(callStart, "Call_Child", "Bad", 1)+"<recordCreates><name>Bad</name><object>Contact</object></recordCreates>", true)
	parentCall(f, "", "")
	f.g.Trigger = afterGraph("Account", nil).Trigger
	err := f.after(f.g, map[string]any{})
	var fault *FlowError
	if !errors.As(err, &fault) || fault.Code != "REQUIRED_FIELD_MISSING" || fault.Message != missingLastName || fault.Element != "Call_Child > Bad" || fault.ElementKind != "recordCreates" {
		t.Fatal(err)
	}
}

func TestSubflowAbsentAutoOutput(t *testing.T) {
	f := recordProbe(t)
	const num = "<variables><name>num</name><dataType>Number</dataType><isOutput>true</isOutput></variables>"
	const ref = "<elementReference>Call_Child.x</elementReference>"
	const skip = "<decisions><name>Skip</name><rules><name>Call</name><conditions><leftValueReference>out</leftValueReference><operator>EqualTo</operator><rightValue><stringValue>yes</stringValue></rightValue></conditions><connector><targetReference>Call_Child</targetReference></connector></rules><defaultConnector><targetReference>A</targetReference></defaultConnector></decisions>"
	assign := strings.Replace(copyAuto, ">out<", ">num<", 1)
	childVersion(f, "<start/>"+strings.Replace(num, "<name>num</name>", "<name>x</name><isInput>true</isInput>", 1), true)
	decision := "<decisions><name>A</name><rules><name>Match</name><conditions><leftValueReference>num</leftValueReference><operator>%s</operator><rightValue>" + ref + "</rightValue></conditions><connector><targetReference>Mark</targetReference></connector></rules></decisions>"
	mark := strings.NewReplacer(">A<", ">Mark<", ref, "<stringValue>yes</stringValue>").Replace(copyAuto)
	for _, tc := range []struct {
		name, body string
		want       any
	}{
		{"assignment", assign, nil},
		{"decision", fmt.Sprintf(decision, "EqualTo") + mark, "yes"},
		{"In", fmt.Sprintf(decision, "In") + mark, nil},
		{"NotIn", fmt.Sprintf(decision, "NotIn") + mark, "yes"},
		{"loop", "<loops><name>A</name><collectionReference>Call_Child.x</collectionReference><noMoreValuesConnector><targetReference>Mark</targetReference></noMoreValuesConnector></loops>" + mark, "yes"},
		{"filter", "<recordLookups><name>A</name><object>Account</object><filters><field>AnnualRevenue</field><operator>EqualTo</operator><value>" + ref + "</value></filters><getFirstRecordOnly>true</getFirstRecordOnly><storeOutputAutomatically>true</storeOutputAutomatically></recordLookups>", nil},
		{"field", "<recordCreates><name>A</name><object>Account</object><inputAssignments><field>Name</field><value><stringValue>Test</stringValue></value></inputAssignments><inputAssignments><field>AnnualRevenue</field><value>" + ref + "</value></inputAssignments></recordCreates>", nil},
		{"input", strings.Replace(childCall, "Call_Child", "A", 1) + strings.Replace(passX, "<stringValue>hello</stringValue>", ref, 1) + "</subflows>", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parentCall(f, autoNext, num+skip+tc.body)
			f.g.Start = "Skip"
			if r := f.run(nil)[0]; !r.OK || r.Outputs["num"] != nil || r.Outputs["out"] != tc.want {
				t.Fatal(r)
			}
		})
	}
	parentCall(f, autoNext, num+assign)
	childVersion(f, "<start/>", true)
	if r := f.run(nil)[0]; !r.OK || r.Outputs["num"] != nil {
		t.Fatal(r)
	}
}

func TestSubflowQueryLimit(t *testing.T) {
	f := recordProbe(t)
	setup := func(mode string) {
		parentCall(f, strings.NewReplacer(">x<", ">mode<", ">hello<", ">"+mode+"<").Replace(passX)+"<inputAssignments><name>loops</name><value><numberValue>101</numberValue></value></inputAssignments>"+strings.Replace(mapOut, ">x<", ">outFault<", 1), "")
		f.g.Nodes["Call_Child"].Subflow.Flow = "P67_Probe"
	}
	setup("query2")
	t.Run("caught", func(t *testing.T) {
		if r := f.run(nil)[0]; !r.OK || r.Outputs["out"] != "Too many SOQL queries: 101" {
			t.Fatal(r)
		}
	})
	t.Run("scheduled", func(t *testing.T) {
		rs, e := RunScheduled(t.Context(), f.tx, f.g, Origin{}, []map[string]any{nil}, time.Now())
		check(t, e)
		if len(rs[0].Errors) != 1 || rs[0].Errors[0].StatusCode != "LIMIT_EXCEEDED" {
			t.Fatal(rs)
		}
	})
	setup("query")
	rs := f.run(nil, nil, nil)
	for j, r := range rs {
		want := terminatedMessage
		if j == 0 {
			want = limitMessage
		}
		if r.OK || len(r.Errors) != 1 || r.Errors[0].Message != want || r.Outputs["Flow__InterviewStatus"] != "Error" {
			t.Fatal(rs)
		}
	}
}

func TestSubflowSequentialMemory(t *testing.T) {
	f := recordProbe(t)
	payload := strings.Repeat("x", 1024)
	childVersion(f, "<start/>"+strings.Replace(childVar, ">default<", ">"+payload+"<", 1), true)
	const next = "<connector><targetReference>%s</targetReference></connector>"
	var calls strings.Builder
	for j := 1; j <= 12; j++ {
		calls.WriteString(strings.Replace(childCall, "Call_Child", fmt.Sprintf("Child%d", j), 1))
		if j == 12 {
			calls.WriteString(mapOut)
		} else {
			fmt.Fprintf(&calls, next, fmt.Sprintf("Child%d", j+1))
		}
		calls.WriteString("</subflows>")
	}
	parentCall(f, fmt.Sprintf(next, "Child1"), calls.String())
	old := maxInterviewBytes
	defer func() { maxInterviewBytes = old }()
	maxInterviewBytes = 1600
	if r := f.run(nil)[0]; !r.OK || r.Outputs["out"] != payload {
		t.Fatal(r)
	}
}
