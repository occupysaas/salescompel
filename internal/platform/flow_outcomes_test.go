package platform

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"salescompel/internal/records"
)

const missingContact = "<recordCreates><name>Step</name><object>Contact</object><inputAssignments><field>FirstName</field><value><stringValue>only</stringValue></value></inputAssignments></recordCreates>"

func wantFailures(t *testing.T, f readFixture, source string, want int) {
	t.Helper()
	var total, matching int
	err := f.s.pool.QueryRow(t.Context(), `SELECT count(*),count(*) FILTER(WHERE source=$2 AND element='Step' AND element_kind='recordCreates' AND run_as=$3 AND interview_guid<>'' AND ($2<>'after-save' OR record_id IS NULL)) FROM sc_flow.interview_failures WHERE tenant_id=$1`, f.tenant, source, f.user).Scan(&total, &matching)
	if err != nil || total != want || matching != want {
		t.Fatalf("log total %d matching %d want %d: %v", total, matching, want, err)
	}
}

func failingSave(t *testing.T) readFixture {
	f := newReadFixture(t)
	installAfterSaveFlow(t, f, "Opportunity", missingContact)
	return f
}

func TestFlowFailureLoggedREST(t *testing.T) {
	f := failingSave(t)
	code, _ := f.do("POST", "sobjects/Opportunity", f.oppBody("fault"), false)
	if code != 400 {
		t.Fatal(code)
	}
	wantFailures(t, f, "after-save", 1)
}

func TestFlowFailureLoggedComposite(t *testing.T) {
	f := failingSave(t)
	f.do("POST", "composite", `{"allOrNone":true,"compositeRequest":[{"referenceId":"a","method":"POST","url":"/services/data/v65.0/sobjects/Opportunity","body":`+f.oppBody("fault")+`}]}`, false)
	wantFailures(t, f, "after-save", 1)
}

func TestFlowFailureLoggedCollections(t *testing.T) {
	f := failingSave(t)
	collectionRows(t, f, "POST", []map[string]any{f.oppRow("fault")})
	wantFailures(t, f, "after-save", 1)
}

func TestFlowFailureLoggedOncePerRow(t *testing.T) {
	f := newReadFixture(t)
	installAfterSaveFlow(t, f, "Opportunity", strings.Replace(strings.Replace(missingContact, "FirstName", "LastName", 1), "<stringValue>only</stringValue>", "<elementReference>$Record.Description</elementReference>", 1))
	good := f.oppRow("ok")
	good["Description"] = "given"
	collectionRows(t, f, "POST", []map[string]any{good, f.oppRow("bad"), f.oppRow("bad2")})
	wantFailures(t, f, "after-save", 2)
}

func TestFlowFailureLoggedBulk(t *testing.T) {
	f := failingSave(t)
	id := f.closedIngest(`{"object":"Opportunity","operation":"insert"}`, "Name,StageName,CloseDate\nfault,Prospecting,2027-01-01\n")
	f.runBulkJob(id)
	wantFailures(t, f, "after-save", 1)
}

func actionFault(t *testing.T, step string, want int) {
	f := newReadFixture(t)
	seedAction(t, f, "Fault", strings.Replace(actionXML, "<start/>", "<start><connector><targetReference>Step</targetReference></connector></start>"+step, 1), true)
	code, body := f.do("POST", flowActionsPath+"/Fault", `{"inputs":[{}]}`, false)
	if (code == 200) != (want == 0) {
		t.Fatal(code, body)
	}
	wantFailures(t, f, "api", want)
}

func TestFlowFailureLoggedAction(t *testing.T) { actionFault(t, missingContact, 1) }

func TestHandledFaultNotLogged(t *testing.T) {
	actionFault(t, strings.Replace(missingContact, "<object>", "<faultConnector><targetReference>Done</targetReference></faultConnector><object>", 1)+strings.NewReplacer("<name>Step", "<name>Done", "FirstName", "LastName").Replace(missingContact), 0)
}

func TestLockRetryNotLogged(t *testing.T) {
	f := failingSave(t)
	ctx := t.Context()
	err := f.s.within(ctx, Principal{Tenant: f.tenant, User: f.user, Role: "admin"}, func(s *Store, p Principal) error {
		if _, err := s.Create(ctx, p, "Opportunity", map[string]any{"Name": "fault", "StageName": "Prospecting", "CloseDate": "2027-01-01"}); err == nil {
			t.Fatal("expected trigger failure")
		}
		return &records.APIError{Code: "UNABLE_TO_LOCK_ROW"}
	})
	if err == nil {
		t.Fatal("expected rollback")
	}
	wantFailures(t, f, "after-save", 0)
}

func scheduledFailure(t *testing.T, path bool) {
	f := newReadFixture(t)
	now := time.Now().UTC().Truncate(time.Second)
	start := fmt.Sprintf("<triggerType>Scheduled</triggerType><schedule><frequency>Once</frequency><startDate>%s</startDate><startTime>%sZ</startTime></schedule><connector><targetReference>Step</targetReference></connector>", now.Format(time.DateOnly), now.Format(time.TimeOnly))
	source := "schedule"
	if path {
		source = "scheduled-path"
		start = "<object>Opportunity</object><triggerType>RecordAfterSave</triggerType><recordTriggerType>Create</recordTriggerType><scheduledPaths><name>Later</name><timeSource>RecordTriggerEvent</timeSource><offsetNumber>1</offsetNumber><offsetUnit>Hours</offsetUnit><connector><targetReference>Step</targetReference></connector></scheduledPaths>"
	}
	if _, err := f.s.pool.Exec(t.Context(), "UPDATE sc_catalog.settings SET time_zone_sid_key='UTC' WHERE tenant_id=$1", f.tenant); err != nil {
		t.Fatal(err)
	}
	seedAction(t, f, "Clock", strings.Replace(actionXML, "<start/>", "<start>"+start+"</start>"+missingContact, 1), true)
	if path {
		f.created("Opportunity", f.oppBody("later"))
		now = now.Add(2 * time.Hour)
	}
	s, err := OpenSchedulerWorker(t.Context(), os.Getenv("TEST_RECORDS_URL"), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	w := s.schedulerWorker(0)
	w.Now = func() time.Time { return now }
	w.TenantScope = f.tenant
	if did, err := w.RunOnce(t.Context()); err != nil || !did {
		t.Fatal(did, err)
	}
	wantFailures(t, f, source, 1)
}

func TestFlowFailureLoggedScheduledPath(t *testing.T) { scheduledFailure(t, true) }

func TestFlowFailureLoggedSchedule(t *testing.T) { scheduledFailure(t, false) }

func TestFlowFailureBeforeSaveRecordIdentity(t *testing.T) {
	f := newReadFixture(t)
	nodes := `<formulas><name>AsDate</name><dataType>Date</dataType><expression>DATEVALUE({!$Record.Name})</expression></formulas>` + markSave(`<assignmentItems><assignToReference>$Record.CloseDate</assignToReference><operator>Assign</operator><value><elementReference>AsDate</elementReference></value></assignmentItems>`)
	id := f.created("Opportunity", f.oppBody("existing"))
	installSaveFlow(t, f, "Opportunity", "", "Mark", nodes)
	for _, request := range []struct{ method, path, body string }{{"POST", "sobjects/Opportunity", f.oppBody("bad")}, {"PATCH", "sobjects/Opportunity/" + id, `{"Name":"invalid"}`}} {
		if code, body := f.do(request.method, request.path, request.body, false); code != 400 {
			t.Fatal(code, body)
		}
	}
	var creates, updates int
	err := f.s.pool.QueryRow(t.Context(), `SELECT count(*) FILTER(WHERE record_id IS NULL),count(*) FILTER(WHERE record_id=$2)
 FROM sc_flow.interview_failures WHERE tenant_id=$1 AND source='before-save' AND flow_name='BeforeWrite' AND element='Mark' AND element_kind='assignments'`, f.tenant, id).Scan(&creates, &updates)
	if err != nil || creates != 1 || updates != 1 {
		t.Fatal(creates, updates, err)
	}
}

func TestFlowFailureSubflowInvalidInput(t *testing.T) {
	f := newReadFixture(t)
	seedAction(t, f, "Child", strings.Replace(actionXML, "<start/>", "<start/><variables><name>x</name><dataType>Number</dataType><isInput>true</isInput></variables>", 1), true)
	node := "<start><connector><targetReference>Call</targetReference></connector></start><subflows><name>Call</name><flowName>Child</flowName><inputAssignments><name>x</name><value><stringValue>text</stringValue></value></inputAssignments></subflows>"
	seedAction(t, f, "Parent", strings.Replace(actionXML, "<start/>", node, 1), true)
	for _, body := range []string{`{"inputs":[{"missing":1}]}`, `{"inputs":[{}]}`} {
		if code, out := f.do("POST", flowActionsPath+"/Parent", body, false); code != 400 {
			t.Fatal(code, out)
		}
	}
	var total, matching int
	err := f.s.pool.QueryRow(t.Context(), `SELECT count(*),count(*) FILTER(WHERE flow_name='Parent' AND code='INVALID_INPUT' AND element='Call' AND source='api') FROM sc_flow.interview_failures WHERE tenant_id=$1`, f.tenant).Scan(&total, &matching)
	if err != nil || total != 1 || matching != 1 {
		t.Fatal(total, matching, err)
	}
}
