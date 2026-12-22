package flow

import (
	"os"
	"strings"
	"testing"
)

func TestWaitEventRequiresLaunchOutputOnPath(t *testing.T) {
	s := waitCatalog(t)
	enter := "<actionCalls><name>Fetch</name><actionType>flow</actionType><actionName>Child</actionName><storeOutputAutomatically>true</storeOutputAutomatically>" + waitLink("connector", "Later") + "</actionCalls>"
	action := "<recordUpdates><name>Apply</name><inputReference>now</inputReference><inputAssignments><field>Description</field><value><elementReference>Fetch.answer</elementReference></value></inputAssignments></recordUpdates>"
	file := waitFile("onCreateOnly", "Fetch", waitEvent("One", "Apply", "Due", "1", "Days"), waitFlag("One")+enter+action)
	requireWaitRefused(t, s, file, "Fetch")
	local := waitFile("onCreateOnly", "Later", waitEvent("One", "Fetch", "Due", "1", "Days"), waitFlag("One")+strings.Replace(enter, ">Later<", ">Apply<", 1)+action)
	if _, report := Compile(s, []byte(local)); !report.Supported {
		t.Fatal(report)
	}
}

func TestInvocableFormulaBindsInputInPreflight(t *testing.T) {
	s := relatedCatalog(t)
	file := []byte("<Flow><processType>InvocableProcess</processType>" + pbStart + pbFirst + pbVar("SObject", "SObject", pbRecord) + relatedFormula("{!sobject.Parent.Name}") + "</Flow>")
	_, a := Compile(s, file)
	_, b := Compile(nil, file)
	if !a.Supported || !b.Supported {
		t.Fatal(a, b)
	}
	// Both checks read formulas alike: names without case, quoted text left alone.
	for _, tc := range []struct {
		expr string
		ok   bool
	}{
		{"{!SOBJECT.name} &amp; '{!Nowhere.Name}'", true}, {"{!TAG}", true}, {"IF({!$flow.currentdate} = TODAY(), {!tag}, '')", true},
		{"{!Nowhere}", false}, {"{!sobject.Boss.Name.}", false},
	} {
		for _, kind := range []string{"InvocableProcess", "Workflow"} {
			body := pbFirst + pbVar("Tag", "String", "") + relatedFormula(tc.expr)
			file := pbFile("onAllChanges", "SObject", "old", pbStart, body, false)
			if kind != "Workflow" {
				file = "<Flow><processType>" + kind + "</processType>" + pbStart + body + pbVar("SObject", "SObject", pbRecord) + "</Flow>"
			}
			_, a := Compile(s, []byte(file))
			_, b := Compile(nil, []byte(file))
			if a.Supported != tc.ok || b.Supported != tc.ok {
				t.Errorf("%s %s: %v without a catalog %v", kind, tc.expr, a, b)
			}
		}
	}
}

func TestProcessLaunchRefusesFaultConnector(t *testing.T) {
	s := processCatalog(t)
	file := pbFile("onCreateOnly", "row", "prior", pbStart, strings.Replace(launchElement, "</actionCalls>", waitLink("faultConnector", "OnFailure")+"</actionCalls>", 1)+"<decisions><name>OnFailure</name></decisions>", false)
	requireWaitRefused(t, s, file, "faultConnector")
}

func TestWaitEventRequiresWriteOnReadingBranch(t *testing.T) {
	s := waitCatalog(t)
	// Set Tag immediately, and revisit the same node only on a conditional branch of the event.
	expr := waitAssign("SetTag", "Tag", "<stringValue>remember</stringValue>", "Later")
	consumer := "<recordUpdates><name>Apply</name><inputReference>now</inputReference><inputAssignments><field>Description</field><value><elementReference>Tag</elementReference></value></inputAssignments></recordUpdates>"
	body := waitFlag("One") + pbVar("Tag", "String", "") + expr + waitDecision("Switch", "now.Description", "SetTag", "Apply") + consumer
	file := waitFile("onCreateOnly", "SetTag", waitEvent("One", "Switch", "Due", "1", "Days"), body)
	requireWaitRefused(t, s, file, "Tag")
}

// Elements that both the save and the event run may leave a value behind that
// the event's own interview doesn't have.
func TestWaitEventSharedElements(t *testing.T) {
	s := waitCatalog(t)
	write := func(ref string) string {
		return "<recordUpdates><name>Apply</name><inputReference>now</inputReference><inputAssignments><field>Description</field><value><elementReference>" + ref + "</elementReference></value></inputAssignments></recordUpdates>"
	}
	lookup := func(output, next string) string {
		return "<recordLookups><name>Find</name><object>Account</object><getFirstRecordOnly>true</getFirstRecordOnly><filters><field>Name</field><operator>EqualTo</operator><value><stringValue>x</stringValue></value></filters>" + output + waitLink("connector", next) + "</recordLookups>"
	}
	tag := pbVar("Tag", "String", "")
	into := "<outputAssignments><field>Name</field><assignToReference>Tag</assignToReference></outputAssignments>"
	// The save runs First and then waits. The event starts at First again, or at Skip, which can pass it by.
	skip := waitDecision("Skip", "now.Description", "First", "Apply")
	for _, tc := range []struct {
		name, body, ref, refused string // refused: for an event that can pass First by
		always                   bool   // also refused for an event that always runs First
	}{
		{"assignment", tag + waitAssign("First", "Tag", "<stringValue>x</stringValue>", "Route"), "Tag", "Tag", false},
		{"through a formula", tag + waitFormula("Shown", "String", "{!Tag}") + waitAssign("First", "Tag", "<stringValue>x</stringValue>", "Route"), "Shown", "Tag", false},
		{"append", tag + strings.Replace(waitAssign("First", "Tag", "<stringValue>x</stringValue>", "Route"), ">Assign<", ">Add<", 1), "Tag", "Tag", true},
		{"one field", pbVar("Other", "SObject", pbRecord) + waitAssign("First", "Other.Name", "<stringValue>x</stringValue>", "Route"), "Other.Name", "Other", true},
		{"outcome", waitDecision("First", "now.Name", "Route", "Route") + waitFormula("Shown", "String", "IF({!FirstMatch}, 'a', 'b')"), "Shown", "FirstMatch", false},
		{"automatic lookup", strings.ReplaceAll(lookup("<storeOutputAutomatically>true</storeOutputAutomatically>", "Route"), "Find", "First"), "First.Name", "First", false},
		{"lookup keeps the old value", tag + strings.ReplaceAll(lookup(into, "Route"), "Find", "First"), "Tag", "Tag", true},
		{"lookup clears the old value", tag + strings.ReplaceAll(lookup(into+"<assignNullValuesIfNoRecordsFound>true</assignNullValuesIfNoRecordsFound>", "Route"), "Find", "First"), "Tag", "Tag", false},
	} {
		// Route sends the save to the wait and the event, on a changed record, to Apply.
		route := waitDecision("Route", "now.Description", "Later", "Apply")
		for _, start := range []string{"First", "Skip"} {
			t.Run(tc.name+"/"+start, func(t *testing.T) {
				file := waitFile("onCreateOnly", "First", waitEvent("One", start, "Due", "1", "Days"), waitFlag("One")+tc.body+route+skip+write(tc.ref))
				if start == "Skip" || tc.always {
					requireWaitRefused(t, s, file, "cannot read "+tc.refused)
					return
				}
				if _, r := Compile(s, []byte(file)); !r.Supported {
					t.Fatal(r)
				}
			})
		}
	}
}

// The shape Process Builder writes must stay accepted.
func TestAcceptanceProcessCompiles(t *testing.T) {
	waitCatalog(t)
	for _, name := range []string{"P74_Deal", "P74_Follow_Up"} {
		raw, err := os.ReadFile("../../compat/fixtures/plan-74/acceptance/" + name + ".flow-meta.xml")
		if err != nil {
			t.Fatal(err)
		}
		file := strings.NewReplacer("{{FLOW}}", "Follow_Up", "{{PREFIX}}", "P74").Replace(string(raw))
		if _, r := Compile(nil, []byte(file)); !r.Supported {
			t.Errorf("%s: %+v", name, r)
		}
	}
}
