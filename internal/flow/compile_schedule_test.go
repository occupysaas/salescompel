package flow

import (
	"salescompel/internal/metadata"
	"strings"
	"testing"
)

const pathConnector = "<connector><targetReference>Edit</targetReference></connector>"
const timedPath = "<scheduledPaths><name>Later</name><label>Run later</label>" + pathConnector + "<offsetNumber>-1</offsetNumber><offsetUnit>Weeks</offsetUnit><timeSource>RecordTriggerEvent</timeSource></scheduledPaths>"
const asyncPath = "<scheduledPaths>" + pathConnector + "<pathType>AsyncAfterCommit</pathType></scheduledPaths>"
const fieldPath = "<scheduledPaths><name>Field</name>" + pathConnector + "<offsetNumber>3</offsetNumber><offsetUnit>Hours</offsetUnit><timeSource>RecordField</timeSource><recordField>Due</recordField><maxBatchSize>50</maxBatchSize></scheduledPaths>"

func scheduleCatalog(t *testing.T) *metadata.Snapshot {
	snap := beforeCatalog(t)
	registerTypeForTest(t, "AutoLaunchedFlow", "RecordAfterSave")
	registerTypeForTest(t, "AutoLaunchedFlow", "Scheduled")
	snap.Objects[0].Fields = append(snap.Objects[0].Fields, metadata.Field{Name: "Due", Type: "date"})
	return snap
}

func TestScheduledPathsParsed(t *testing.T) {
	g, r := Compile(scheduleCatalog(t), afterXML("Create", timedPath+fieldPath+asyncPath, afterAssignment("$Record.Name")))
	if !r.Supported {
		t.Fatal(r)
	}
	p := g.Trigger.Paths
	if len(p) != 3 || p[0].Name != "Later" || p[0].Label != "Run later" || p[0].Offset != -1 || p[0].Unit != "Weeks" || p[0].Source != "" || p[0].BatchSize != 200 || p[1].Source != "Due" || p[1].BatchSize != 50 || p[1].Offset != 3 || !p[2].Async {
		t.Fatal(p)
	}
}

func TestScheduledPathGraphStartsAtPath(t *testing.T) {
	g, r := Compile(scheduleCatalog(t), afterXML("Update", fieldPath, afterAssignment("$Record.Name")))
	if !r.Supported {
		t.Fatal(r)
	}
	path := g.Trigger.Paths[0].Graph
	if g.Start != "" || path.Start != "Edit" || path.Nodes["Edit"] != g.Nodes["Edit"] || path.Resources["$Record"] != g.Resources["$Record"] {
		t.Fatal(path)
	}
}

func TestScheduledPathRefusals(t *testing.T) {
	snap := scheduleCatalog(t)
	for _, tc := range []struct{ event, path, code, msg string }{
		{"Create", strings.Replace(fieldPath, ">Due<", ">Name<", 1), CodeInvalidReference, "invalid time source"},
		{"Create", strings.Replace(timedPath, "Weeks", "Years", 1), CodeUnsupportedOption, "FlowScheduledPathOffsetUnit"},
		{"Create", strings.Replace(fieldPath, ">50<", ">201<", 1), CodeUnsupportedOption, "between 1 and 200"},
		{"Update", timedPath, CodeUnsupportedOption, "condition requirements"},
		{"Create", asyncPath + asyncPath, CodeUnsupportedOption, "only one FlowScheduledPath"},
	} {
		_, r := Compile(snap, afterXML(tc.event, tc.path, afterAssignment("$Record.Name")))
		wantRecordReason(t, r, tc.code, tc.msg)
	}
	body := strings.Replace(afterAssignment("$Record.Name"), "<stringValue>x</stringValue>", "<elementReference>$Record__Prior.Name</elementReference>", 1)
	_, r := Compile(snap, afterXML("Create", timedPath, body))
	wantRecordReason(t, r, CodeInvalidReference, "Only flow paths that run immediately")

	// The same prior-value read is legal when only the immediate path reaches it.
	immediate := strings.Replace(body, "<name>Edit", "<name>Immediate", 1)
	entry := strings.Replace(pathConnector, "Edit", "Immediate", 1)
	_, r = Compile(snap, afterXML("Update", entry+timedPath+"<doesRequireRecordChangedToMeetCriteria>true</doesRequireRecordChangedToMeetCriteria>", immediate+afterAssignment("$Record.Name")))
	if !r.Supported {
		t.Fatal(r)
	}
	// Connecting a second element brings its formula dependencies into the path.
	chained := strings.Replace(afterAssignment("$Record.Name"), "</assignments>", entry+"</assignments>", 1)
	formula := "<formulas><name>Old</name><dataType>String</dataType><expression>{!$Record__Prior.Name}</expression></formulas>"
	_, r = Compile(snap, afterXML("Create", timedPath, chained+strings.Replace(immediate, "$Record__Prior.Name", "Old", 1)+formula))
	wantRecordReason(t, r, CodeInvalidReference, "Only flow paths that run immediately")
}

func scheduleXML(freq, start, body string) []byte {
	return []byte("<Flow><processType>AutoLaunchedFlow</processType><start><triggerType>Scheduled</triggerType><schedule><frequency>" + freq + "</frequency><startDate>2026-12-17</startDate><startTime>22:08:00.000Z</startTime></schedule>" + start + "</start>" + body + "</Flow>")
}
func TestScheduleStartParsed(t *testing.T) {
	snap := scheduleCatalog(t)
	for _, freq := range []string{"Once", "Daily", "Weekly"} {
		g, r := Compile(snap, scheduleXML(freq, "<object>Account</object><filters><field>Name</field><operator>EqualTo</operator><value><stringValue>x</stringValue></value></filters>", afterAssignment("$Record.Description")))
		if !r.Supported {
			t.Fatal(r)
		}
		s := g.Schedule
		if g.Trigger != nil || s.Object != "Account" || s.Frequency != freq || s.StartDate != "2026-12-17" || s.StartTime != "22:08:00" || len(s.Filters) != 1 || s.FilterLogic != "and" {
			t.Fatal(s)
		}
	}
	g, r := Compile(snap, scheduleXML("Once", "", ""))
	if !r.Supported || g.Resources["$Record"] != nil {
		t.Fatal(r)
	}
}
func TestScheduleRefusals(t *testing.T) {
	snap := scheduleCatalog(t)
	_, r := Compile(snap, scheduleXML("Monthly", "", ""))
	wantRecordReason(t, r, CodeUnsupportedOption, "Only Once, Daily and Weekly schedules are supported")
	_, r = Compile(snap, scheduleXML("Weekly", "<filterFormula>true</filterFormula>", ""))
	wantRecordReason(t, r, CodeUnsupportedOption, "formula expression is invalid")
	_, r = Compile(snap, scheduleXML("Daily", "", afterAssignment("$Record.Id")))
	wantRecordReason(t, r, CodeInvalidReference, "$Record.Id")
}
