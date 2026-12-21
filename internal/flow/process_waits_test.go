package flow

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

func waitCatalog(t *testing.T) *metadata.Snapshot {
	snap := processCatalog(t)
	registerForTest(t, "waits")
	snap.Objects[0].Fields = append(snap.Objects[0].Fields, metadata.Field{Name: "Due", Type: "date"}, metadata.Field{Name: "When", Type: "datetime"})
	return snap
}

func waitLink(tag, target string) string {
	if target == "" {
		return ""
	}
	return "<" + tag + "><targetReference>" + target + "</targetReference></" + tag + ">"
}

func waitParam(name, kind, val string) string {
	return "<inputParameters><name>" + name + "</name><value><" + kind + ">" + val + "</" + kind + "></value></inputParameters>"
}

func waitCond(ref, op, right string) string {
	return "<conditions><leftValueReference>" + ref + "</leftValueReference><operator>" + op + "</operator><rightValue><booleanValue>" + right + "</booleanValue></rightValue></conditions>"
}

func waitEvent(name, target, field, offset, unit string) string {
	kind := "DateRefAlarmEvent"
	params := waitParam("TimeTableColumnEnumOrId", "stringValue", "Account") + waitParam("TimeFieldColumnEnumOrId", "stringValue", field) + waitParam("EntityObjectId", "elementReference", "now.Id")
	if field == "" {
		kind, params = "AlarmEvent", waitParam("AlarmTime", "elementReference", "myVariable_waitStartTimeVariable")
	}
	return "<waitEvents><name>" + name + "</name><label>" + name + " reminder</label><conditionLogic>and</conditionLogic>" +
		waitCond(name+"_postActionExecutionVariable", "EqualTo", "false") + waitLink("connector", target) + "<eventType>" + kind + "</eventType>" +
		params + waitParam("TimeOffset", "numberValue", offset) + waitParam("TimeOffsetUnit", "stringValue", unit) + "</waitEvents>"
}

func waitFlag(event string) string {
	return pbVar(event+"_postActionExecutionVariable", "Boolean", "<value><booleanValue>false</booleanValue></value>")
}

const waitClock = "<variables><name>myVariable_waitStartTimeVariable</name><dataType>DateTime</dataType><value><elementReference>$Flow.CurrentDateTime</elementReference></value></variables>"
const waitCancel = "<variables><name>cancelWaits</name><dataType>String</dataType><isOutput>true</isOutput><isCollection>true</isCollection></variables>"

func waitFile(trigger, start, events, body string) string {
	return pbFile(trigger, "now", "old", "<startElementReference>"+start+"</startElementReference>",
		"<waits><name>Later</name><defaultConnectorLabel>Default</defaultConnectorLabel>"+events+"</waits>"+body, false)
}

func waitAssign(name, target, value, next string) string {
	return "<assignments><name>" + name + "</name><assignmentItems><assignToReference>" + target + "</assignToReference><operator>Assign</operator><value>" + value + "</value></assignmentItems>" + waitLink("connector", next) + "</assignments>"
}

func waitDecision(name, ref, next, fallback string) string {
	return "<decisions><name>" + name + "</name><rules><name>" + name + "Match</name>" + waitCond(ref, "IsNull", "false") + waitLink("connector", next) + "</rules>" + waitLink("defaultConnector", fallback) + "</decisions>"
}

func waitFormula(name, typ, expr string) string {
	return "<formulas><name>" + name + "</name><dataType>" + typ + "</dataType><expression>" + expr + "</expression></formulas>"
}

func TestCompileWaitShapes(t *testing.T) {
	snap := waitCatalog(t)
	events := waitEvent("Before", "Mark", "due", "-3.0", "Days") + waitEvent("After", "End", "When", "2.0", "Hours") + waitEvent("FromMatch", "End", "", "0", "Days")
	body := waitFlag("Before") + waitFlag("After") + waitFlag("FromMatch") + waitClock + waitCancel +
		waitAssign("Mark", "Before_postActionExecutionVariable", "<booleanValue>true</booleanValue>", "Later") + "<decisions><name>End</name></decisions>"
	file := waitFile("onCreateOnly", "Later", events, body)
	for _, catalog := range []*metadata.Snapshot{nil, snap} {
		g, r := Compile(catalog, []byte(file))
		if !r.Supported || g == nil {
			t.Fatal(r)
		}
		tr := g.Trigger
		w := g.Nodes["Later"].Wait
		if w == nil || len(tr.Waits) != 1 || w.Name != "Later" || len(w.Events) != 3 || len(tr.Paths) != 0 || tr.CancelVar != "cancelWaits" {
			t.Fatalf("missing wait or cancel collection: %+v", tr)
		}
		due := "due"
		if catalog != nil {
			due = "Due"
		}
		for i, tc := range []struct {
			name, source, unit, start string
			offset                    int
		}{
			{"Before", due, "Days", "Mark", -3}, {"After", "When", "Hours", "End", 2}, {"FromMatch", "", "Days", "End", 0},
		} {
			key := "Later." + tc.name
			p, ok := g.WaitEvent(key)
			if !ok || w.PathName(tc.name) != key || tr.Waits[0].Events[i].Name != tc.name || p != w.Events[i] || p.Source != tc.source || p.Unit != tc.unit ||
				p.Offset != tc.offset || p.BatchSize != 200 || p.Async || p.Label != tc.name+" reminder" {
				t.Fatalf("%s: %+v", key, p)
			}
			if p.Graph.Start != tc.start || g.Start != "Later" || p.Graph.Nodes[tc.start] != g.Nodes[tc.start] || p.Graph.Resources["$Record"] != g.Resources["$Record"] ||
				p.Graph.Trigger.Object != "Account" || len(p.Graph.Trigger.Waits) != 0 {
				t.Fatalf("%s: wrong path view", key)
			}
		}
		if _, ok := g.WaitEvent("Missing.Before"); ok {
			t.Fatal("unexpected event for missing wait")
		}
		if _, ok := g.WaitEvent("Later.Missing"); ok {
			t.Fatal("unexpected missing event")
		}
	}
	g, r := Compile(snap, []byte(strings.Replace(file, waitCancel, "", 1)))
	if !r.Supported || g.Trigger.CancelVar != "" {
		t.Fatal(r)
	}

	// These are the project's own process files from its timed trial-org probe.
	raw, err := os.ReadFile("../../compat/fixtures/plan-74/results/deploy_timed.json")
	if err != nil {
		t.Fatal(err)
	}
	var probe struct{ Flows map[string]string }
	if err := json.Unmarshal(raw, &probe); err != nil || len(probe.Flows) == 0 {
		t.Fatal("reading timed flows", err)
	}
	for name, xml := range probe.Flows {
		if g, r := Compile(nil, []byte(xml)); !r.Supported || len(g.Trigger.Waits) != 1 {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func requireWaitRefused(t *testing.T, snap *metadata.Snapshot, file, detail string) {
	t.Helper()
	g, r := Compile(snap, []byte(file))
	for _, reason := range r.Reasons {
		if g == nil && !r.Supported && reason.Code == CodeUnsupportedOption && strings.Contains(reason.Message, detail) {
			return
		}
	}
	t.Fatalf("wanted unsupported-option containing %q, got %+v", detail, r)
}

func TestCompileWaitRefusals(t *testing.T) {
	snap := waitCatalog(t)
	event := waitEvent("One", "End", "Due", "1", "Days")
	body := waitFlag("One") + waitClock + "<decisions><name>End</name></decisions>"
	file := waitFile("onCreateOnly", "Later", event, body)
	for _, tc := range []struct{ name, from, to, detail string }{
		{"empty", event, "", "wait"},
		{"fraction", ">1</numberValue>", ">1.5</numberValue>", "TimeOffset"},
		{"unit", ">Days<", ">Minutes<", "Minutes"},
		{"object", ">Account</stringValue></value></inputParameters>", ">Contact</stringValue></value></inputParameters>", "Contact"},
		{"record", ">now.Id<", ">old.Id<", "EntityObjectId"},
		{"non-date", ">Due<", ">Name<", "Name"},
		{"extra-condition", "</conditions>", "</conditions>" + waitCond("now.Name", "IsNull", "false"), "condition"},
		{"wrong-condition", ">One_postActionExecutionVariable</leftValueReference>", ">now.Name</leftValueReference>", "condition"},
		{"default-connector", "</waits>", waitLink("defaultConnector", "End") + "</waits>", "defaultConnector"},
		{"invocable", ">Workflow<", ">InvocableProcess<", "InvocableProcess"},
		{"unknown-option", "</waitEvents>", "<other/></waitEvents>", "other"},
		{"duplicate-parameter", "</waitEvents>", waitParam("TimeOffset", "numberValue", "7") + "</waitEvents>", "TimeOffset"},
		{"other-clock", event, strings.Replace(waitEvent("One", "End", "", "1", "Hours"), ">myVariable_waitStartTimeVariable<", ">now.When<", 1), "AlarmTime"},
		{"other-wait", "<decisions><name>End</name></decisions>", "<waits><name>End</name>" + waitEvent("Two", "End", "Due", "1", "Days") + "</waits>" + waitFlag("Two"), "End"},
	} {
		t.Run(tc.name, func(t *testing.T) { requireWaitRefused(t, snap, strings.Replace(file, tc.from, tc.to, 1), tc.detail) })
	}
	flag := "One_postActionExecutionVariable"
	preset := waitAssign("Preset", flag, "<booleanValue>true</booleanValue>", "Later")
	t.Run("preset marker", func(t *testing.T) {
		requireWaitRefused(t, snap, waitFile("onCreateOnly", "Preset", event, body+preset), "condition")
	})
	sibling := waitEvent("Two", "Preset", "Due", "2", "Days")
	t.Run("sibling marker", func(t *testing.T) {
		requireWaitRefused(t, snap, waitFile("onCreateOnly", "Later", event+sibling, body+waitFlag("Two")+preset), "condition")
	})
	stuck := waitAssign("Forever", "now.Name", "<stringValue>again</stringValue>", "Forever")
	t.Run("no exit", func(t *testing.T) {
		requireWaitRefused(t, snap, waitFile("onCreateOnly", "Later", waitEvent("One", "Forever", "Due", "1", "Days"), body+stuck), "end")
	})

}

func TestCompileWaitNeedsPriorDecision(t *testing.T) {
	snap := waitCatalog(t)
	event := waitEvent("One", "Later", "Due", "1", "Days")
	for _, catalog := range []*metadata.Snapshot{nil, snap} {
		for _, tc := range []struct {
			name, trigger, ref, fallback, formula string
			accept                                bool
		}{
			{"direct", "onAllChanges", "old.Name", "", "", true},
			{"formula", "onAllChanges", "Changed", "", "{!old.Name} != {!now.Name}", true},
			{"implicit prior", "onAllChanges", "Changed", "", "ISCHANGED({!now.Name})", true},
			{"current only", "onAllChanges", "now.Name", "", "", false},
			{"bypass", "onAllChanges", "old.Name", "Later", "", false},
			{"create only", "onCreateOnly", "now.Name", "Later", "", true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				body := waitDecision("First", "now.Name", "Guard", tc.fallback) + waitDecision("Guard", tc.ref, "Later", "") + waitFlag("One")
				if tc.formula != "" {
					body += waitFormula("Changed", "Boolean", tc.formula)
				}
				file := waitFile(tc.trigger, "First", event, body)
				if !tc.accept {
					requireWaitRefused(t, catalog, file, "prior")
					return
				}
				if _, r := Compile(catalog, []byte(file)); !r.Supported {
					t.Fatal(r)
				}
			})
		}
	}
}

func TestCompileWaitPathReads(t *testing.T) {
	snap := waitCatalog(t)
	event := waitEvent("One", "SetLocal", "Due", "1", "Days")
	base := waitFlag("One") + pbVar("local", "String", "") + pbVar("saved", "String", "") +
		"<constants><name>fixedText</name><dataType>String</dataType><value><stringValue>x</stringValue></value></constants>" +
		waitDecision("First", "now.Name", "Save", "") + waitAssign("Save", "saved", "<stringValue>before</stringValue>", "Later") +
		waitAssign("SetLocal", "local", "<stringValue>after</stringValue>", "OnPath") + waitDecision("OnPath", "now.Name", "Read", "")
	for _, tc := range []struct {
		ref, typ string
		accept   bool
	}{
		{"now.Name", "String", true}, {"fixedText", "String", true}, {"local", "String", true}, {"OnPathMatch", "Boolean", true},
		{"old.Name", "String", false}, {"FirstMatch", "Boolean", false}, {"saved", "String", false},
	} {
		for _, indirect := range []bool{false, true} {
			ref, body := tc.ref, base
			if indirect {
				body += waitFormula("Inner", tc.typ, "{!"+ref+"}") + waitFormula("Outer", tc.typ, "{!Inner}")
				ref = "Outer"
			}
			t.Run(tc.ref+"/"+ref, func(t *testing.T) {
				file := waitFile("onCreateOnly", "First", event, body+waitDecision("Read", ref, "Later", ""))
				if !tc.accept {
					base, _, _ := strings.Cut(tc.ref, ".")
					requireWaitRefused(t, snap, file, base)
					return
				}
				if _, r := Compile(snap, []byte(file)); !r.Supported {
					t.Fatal(r)
				}
			})
		}
	}
}

func TestCompileWaitOutsideProcess(t *testing.T) {
	registerForTest(t, "waits", "start")
	for _, start := range []string{"", "<object>Account</object><triggerType>RecordAfterSave</triggerType><recordTriggerType>Create</recordTriggerType>"} {
		_, r := Compile(nil, []byte("<Flow><processType>AutoLaunchedFlow</processType><start>"+start+"<connector><targetReference>Later</targetReference></connector></start><waits><name>Later</name></waits></Flow>"))
		if !slices.ContainsFunc(r.Reasons, func(r Reason) bool { return r.Element == "waits" && r.Code == CodeRuntimeMissing }) {
			t.Fatal(r)
		}
	}
}
