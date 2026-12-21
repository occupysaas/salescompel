package flow

import (
	"strconv"
	"strings"
	"testing"

	"salescompel/internal/flow/value"
	"salescompel/internal/metadata"
)

func beforeXML(event, start, elements string) []byte {
	return []byte("<Flow><processType>AutoLaunchedFlow</processType><start><triggerType>RecordBeforeSave</triggerType><object>Account</object><recordTriggerType>" + event + "</recordTriggerType>" + start + "</start>" + elements + "</Flow>")
}

func beforeCatalog(t *testing.T) *metadata.Snapshot {
	registerRecords(t)
	registerTypeForTest(t, "AutoLaunchedFlow", "RecordBeforeSave")
	return &metadata.Snapshot{Objects: []metadata.Object{{Name: "Account", Fields: []metadata.Field{
		{Name: "Description", Type: "string", Updateable: true},
		{Name: "Name", Type: "string", Updateable: true},
		{Name: "Id", Type: "string", Updateable: true},
		{Name: "Calc", Calculated: true, Updateable: true},
		{Name: "Serial", AutoNumber: true, Updateable: true},
		{Name: "Fixed"},
	}}}}
}

func TestBeforeSaveStartParsed(t *testing.T) {
	snap := beforeCatalog(t)
	filter := "<filters><field>Name</field><operator>IsChanged</operator><value><booleanValue>true</booleanValue></value></filters>"
	for _, event := range []string{"Create", "Update", "CreateAndUpdate"} {
		g, r := Compile(snap, beforeXML(event, strings.Repeat(filter, 3)+"<filterLogic>1 AND (2 OR 3)</filterLogic><doesRequireRecordChangedToMeetCriteria>true</doesRequireRecordChangedToMeetCriteria>", "<triggerOrder>5</triggerOrder>"))
		if !r.Supported {
			t.Fatal(r)
		}
		tr := g.Trigger
		if tr.Object != "Account" || tr.OnCreate != (event != "Update") || tr.OnUpdate != (event != "Create") || len(tr.Filters) != 3 || tr.Filters[0].Left != "$Record.Name" || tr.Filters[0].Operator != "IsChanged" || tr.FilterLogic != "1 AND (2 OR 3)" || !tr.RequireChange || tr.Order == nil || *tr.Order != 5 {
			t.Fatal(tr)
		}
	}
	g, r := Compile(snap, beforeXML("Update", "<filterFormula>{!$Record.Name} = 'x'</filterFormula>", ""))
	if !r.Supported || g.Trigger.Formula == nil || g.Trigger.Formula.Checked == nil || g.Trigger.Order != nil {
		t.Fatal(r)
	}
}

func TestBeforeSaveTriggerOrder(t *testing.T) {
	snap := beforeCatalog(t)
	for _, order := range []int{1, 2000} {
		g, r := Compile(snap, beforeXML("Update", "", "<triggerOrder>"+strconv.Itoa(order)+"</triggerOrder>"))
		if !r.Supported || g.Trigger.Order == nil || *g.Trigger.Order != order {
			t.Fatalf("triggerOrder %d: graph=%+v report=%+v", order, g, r)
		}
	}
	for _, order := range []string{"-1", "0", "2001"} {
		_, r := Compile(snap, beforeXML("Update", "", "<triggerOrder>"+order+"</triggerOrder>"))
		wantRecordReason(t, r, CodeUnsupportedOption, "triggerOrder")
	}
}

func TestBeforeSaveRecordResources(t *testing.T) {
	snap := beforeCatalog(t)
	g, r := Compile(snap, beforeXML("Update", "", `<formulas><name>F</name><dataType>String</dataType><expression>{!$Record.Name}</expression></formulas>
<decisions><name>D</name>
  <rules><conditions><leftValueReference>$Record.Name</leftValueReference><operator>EqualTo</operator><rightValue><elementReference>$Record__Prior.Name</elementReference></rightValue></conditions></rules></decisions>
<recordUpdates><name>Set</name><inputReference>$Record</inputReference>
  <inputAssignments><field>Name</field><value><elementReference>F</elementReference></value></inputAssignments></recordUpdates>`))
	if !r.Supported {
		t.Fatal(r)
	}
	for _, name := range []string{"$Record", "$Record__Prior"} {
		if g.Resources[name].Type != (value.Type{Kind: value.KRecord, Object: "Account"}) {
			t.Fatal(name)
		}
	}
	n := g.Nodes["Set"]
	if n.Kind != "assignments" || len(n.Assign) != 1 || n.Assign[0] != (AssignItem{"$Record.Name", "Assign", Operand{Ref: "F"}}) {
		t.Fatal(n)
	}
}

func TestBeforeSaveRefusals(t *testing.T) {
	snap := beforeCatalog(t)
	for _, k := range strings.Fields("recordCreates recordDeletes recordUpdates actionCalls subflows screens customErrors scheduledPaths") {
		start, body := "", "<"+k+"><name>X</name></"+k+">"
		if k == "scheduledPaths" {
			start, body = body, ""
		}
		_, r := Compile(snap, beforeXML("Update", start, body))
		code := CodeUnsupportedOption
		if k == "customErrors" {
			code = CodeRuntimeMissing
		}
		want := Reason{k, "X", code, k + " isn't supported in before-save flows"}
		if k == "scheduledPaths" {
			want.Message = "Flows with the trigger type RecordBeforeSave can't have scheduled paths."
		}
		if len(r.Reasons) != 1 || r.Reasons[0] != want {
			t.Errorf("%s: %+v", k, r)
		}
	}
	for _, target := range strings.Fields("$Record__Prior.Name $Record.Calc $Record.Serial $Record.Id $Record.Fixed $Record.Missing $Record") {
		_, r := Compile(snap, beforeXML("Update", "", "<assignments><name>X</name><assignmentItems><assignToReference>"+target+"</assignToReference><operator>Assign</operator><value><stringValue>x</stringValue></value></assignmentItems></assignments>"))
		code := CodeInvalidReference
		if target == "$Record" {
			code = CodeUnsupportedOption
		}
		wantRecordReason(t, r, code, target)
	}
	for _, opts := range []string{"<inputReference>$Record</inputReference>", "<inputReference>other</inputReference>", "<object>Account</object><inputReference>$Record</inputReference><inputAssignments/>", "<filters/><inputReference>$Record</inputReference><inputAssignments/>"} {
		_, r := Compile(snap, beforeXML("Update", "", "<recordUpdates><name>X</name>"+opts+"</recordUpdates>"))
		wantRecordReason(t, r, CodeUnsupportedOption, "recordUpdates")
	}
}

func deleteXML(start, body string) []byte {
	return []byte("<Flow><processType>AutoLaunchedFlow</processType><start><triggerType>RecordBeforeDelete</triggerType><object>Account</object>" + start + "</start>" + body + "</Flow>")
}

func TestBeforeDeleteStartParsed(t *testing.T) {
	snap := beforeCatalog(t)
	registerTypeForTest(t, "AutoLaunchedFlow", "RecordBeforeDelete")
	filter := "<filters><field>Name</field><operator>EqualTo</operator><value><stringValue>x</stringValue></value></filters>"
	// The start may name the delete event or leave it out.
	for _, event := range []string{"<recordTriggerType>Delete</recordTriggerType>", ""} {
		g, r := Compile(snap, deleteXML(event+filter, "<triggerOrder>5</triggerOrder>"))
		if !r.Supported {
			t.Fatalf("%q: %+v", event, r)
		}
		tr := g.Trigger
		if !tr.BeforeDelete || tr.AfterSave || !tr.Actions() || tr.OnCreate || tr.OnUpdate || tr.Object != "Account" || len(tr.Filters) != 1 || *tr.Order != 5 {
			t.Fatalf("%+v", tr)
		}
		// The record being deleted is read-only and has no earlier version.
		if g.Resources["$Record"].Kind != Constant || g.Resources["$Record__Prior"] != nil {
			t.Fatal(g.Resources)
		}
	}
	// The record elements of an after-save flow are allowed, on other records and on this one.
	other := "<recordUpdates><name>X</name><inputReference>$Record</inputReference><inputAssignments><field>Description</field><value><stringValue>bye</stringValue></value></inputAssignments></recordUpdates>"
	if _, r := Compile(snap, deleteXML("<connector><targetReference>X</targetReference></connector>", other)); !r.Supported {
		t.Fatal(r)
	}
}

func TestBeforeDeleteRefusals(t *testing.T) {
	snap := beforeCatalog(t)
	registerTypeForTest(t, "AutoLaunchedFlow", "RecordBeforeDelete")
	changed := "<filters><field>Name</field><operator>IsChanged</operator><value><booleanValue>true</booleanValue></value></filters>"
	assign := "<assignments><name>X</name><assignmentItems><assignToReference>$Record.Description</assignToReference><operator>Assign</operator><value><stringValue>x</stringValue></value></assignmentItems></assignments>"
	for name, xml := range map[string][]byte{
		"a save event":           deleteXML("<recordTriggerType>Update</recordTriggerType>", ""),
		"a changed record":       deleteXML("<doesRequireRecordChangedToMeetCriteria>true</doesRequireRecordChangedToMeetCriteria>", ""),
		"IsChanged":              deleteXML(changed, ""),
		"a scheduled path":       deleteXML("<scheduledPaths><connector><targetReference>X</targetReference></connector><pathType>AsyncAfterCommit</pathType></scheduledPaths>", "<decisions><name>X</name></decisions>"),
		"an assignment to it":    deleteXML("<connector><targetReference>X</targetReference></connector>", assign),
		"the record before":      deleteXML("<connector><targetReference>X</targetReference></connector>", strings.Replace(assign, "$Record.Description", "$Record__Prior.Description", 1)),
		"a delete on save event": []byte(strings.Replace(string(beforeXML("Delete", "", "")), "RecordBeforeDelete", "RecordBeforeSave", 1)),
	} {
		if _, r := Compile(snap, xml); r.Supported || len(r.Reasons) == 0 {
			t.Errorf("%s was accepted: %+v", name, r)
		}
	}
	// The reasons name what is wrong, not a side effect of it.
	_, r := Compile(snap, deleteXML("<recordTriggerType>Update</recordTriggerType>", ""))
	wantRecordReason(t, r, CodeUnsupportedOption, "recordTriggerType")
	_, r = Compile(snap, deleteXML("<doesRequireRecordChangedToMeetCriteria>true</doesRequireRecordChangedToMeetCriteria>", ""))
	wantRecordReason(t, r, CodeUnsupportedOption, "doesRequireRecordChangedToMeetCriteria")
	_, r = Compile(snap, deleteXML("<scheduledPaths><pathType>AsyncAfterCommit</pathType></scheduledPaths>", ""))
	wantRecordReason(t, r, CodeUnsupportedOption, "RecordBeforeDelete can't have scheduled paths")
	// Reading the earlier version of the record is refused too.
	read := "<assignments><name>X</name><assignmentItems><assignToReference>V</assignToReference><operator>Assign</operator><value><elementReference>$Record__Prior.Name</elementReference></value></assignmentItems></assignments><variables><name>V</name><dataType>String</dataType></variables>"
	if _, r = Compile(snap, deleteXML("<connector><targetReference>X</targetReference></connector>", read)); r.Supported {
		t.Fatal("a read of $Record__Prior was accepted")
	}
	// Without the run package's registration the type stays refused.
	UnregisterType("AutoLaunchedFlow", "RecordBeforeDelete")
	if _, r := Compile(snap, deleteXML("", "")); len(r.Reasons) != 1 || r.Reasons[0].Code != CodeRuntimeMissing {
		t.Fatal(r)
	}
}

func afterXML(event, start, body string) []byte {
	return []byte(strings.Replace(string(beforeXML(event, start, body)), "RecordBeforeSave", "RecordAfterSave", 1))
}

func TestAfterSaveStartParsed(t *testing.T) {
	snap := beforeCatalog(t)
	registerTypeForTest(t, "AutoLaunchedFlow", "RecordAfterSave")
	filter := "<filters><field>Name</field><operator>IsChanged</operator><value><booleanValue>true</booleanValue></value></filters>"
	for _, event := range []string{"Create", "Update", "CreateAndUpdate"} {
		g, r := Compile(snap, afterXML(event, filter+filter+"<filterLogic>or</filterLogic><doesRequireRecordChangedToMeetCriteria>true</doesRequireRecordChangedToMeetCriteria>", "<triggerOrder>5</triggerOrder>"))
		if !r.Supported {
			t.Fatal(r)
		}
		tr := g.Trigger
		if tr == nil || !tr.AfterSave || tr.Object != "Account" || tr.OnCreate != (event != "Update") || tr.OnUpdate != (event != "Create") || len(tr.Filters) != 2 || tr.Filters[0].Left != "$Record.Name" || tr.Filters[0].Operator != "IsChanged" || tr.FilterLogic != "or" || !tr.RequireChange || tr.Order == nil || *tr.Order != 5 {
			t.Fatal(tr)
		}
	}
	g, r := Compile(snap, afterXML("Update", "<filterFormula>{!$Record.Name} = 'x'</filterFormula>", ""))
	if !r.Supported || g.Trigger.Formula == nil || g.Trigger.Formula.Checked == nil {
		t.Fatal(r)
	}
}

func afterAssignment(target string) string {
	return "<assignments><name>Edit</name><assignmentItems><assignToReference>" + target + "</assignToReference><operator>Assign</operator><value><stringValue>x</stringValue></value></assignmentItems></assignments>"
}

func TestAfterSaveRefusals(t *testing.T) {
	snap := beforeCatalog(t)
	registerTypeForTest(t, "AutoLaunchedFlow", "RecordAfterSave")
	for _, tc := range []struct{ start, body, element, code, message string }{
		{"", afterAssignment("$Record__Prior.Name"), "assignments", CodeInvalidReference, "Invalid flow reference: $Record__Prior.Name"},
		{"", afterAssignment("$Record.Missing"), "assignments", CodeInvalidReference, "Invalid flow reference: $Record.Missing"},
		{"", "<screens><name>X</name></screens>", "screens", CodeRuntimeMissing, ""},
		{"", "<subflows><name>X</name></subflows>", "subflows", CodeRuntimeMissing, ""},
		{"", "<customErrors><name>X</name></customErrors>", "customErrors", CodeRuntimeMissing, ""},
	} {
		_, r := Compile(snap, afterXML("Update", tc.start, tc.body))
		if len(r.Reasons) != 1 || r.Reasons[0].Code != tc.code || r.Reasons[0].Element != tc.element || tc.message != "" && r.Reasons[0].Message != tc.message {
			t.Errorf("%s: %+v", tc.element, r)
		}
	}
}

func TestAfterSaveRecordElements(t *testing.T) {
	snap := beforeCatalog(t)
	registerTypeForTest(t, "AutoLaunchedFlow", "RecordAfterSave")
	const field = "<inputAssignments><field>Description</field><value><stringValue>x</stringValue></value></inputAssignments>"
	const filter = "<filters><field>Name</field><operator>EqualTo</operator><value><stringValue>x</stringValue></value></filters>"
	body := afterAssignment("$Record.Description") +
		"<recordCreates><name>Create</name><object>Account</object>" + field + "</recordCreates>" +
		"<recordUpdates><name>Filtered</name><object>Account</object>" + filter + field + "</recordUpdates>" +
		"<recordUpdates><name>Self</name><inputReference>$Record</inputReference></recordUpdates>" +
		"<recordUpdates><name>Explicit</name><inputReference>$Record</inputReference>" + field + "</recordUpdates>" +
		"<recordDeletes><name>Delete</name><object>Account</object>" + filter + "</recordDeletes>" +
		"<recordLookups><name>Get</name><object>Account</object><storeOutputAutomatically>true</storeOutputAutomatically></recordLookups>"
	g, r := Compile(snap, afterXML("Update", "", body))
	if !r.Supported {
		t.Fatal(r)
	}
	for name, count := range map[string]int{"Self": 0, "Explicit": 1} {
		n := g.Nodes[name]
		if n.Kind != "recordUpdates" || n.Record == nil || n.Record.Op != "update" || n.Record.Object != "Account" || n.Record.Input != "$Record" || len(n.Record.Assignments) != count {
			t.Fatal(n)
		}
	}
}
