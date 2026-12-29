package platform

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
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

func scheduledFailure(t *testing.T, path bool, unavailable bool) {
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
	if unavailable {
		if _, err := f.s.pool.Exec(t.Context(), "UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1", f.tenant); err != nil {
			t.Fatal(err)
		}
	}
	s, err := OpenSchedulerWorker(t.Context(), os.Getenv("TEST_RECORDS_URL"), os.Getenv("TEST_IDENTITY_URL"), 1)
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
	if unavailable {
		now = now.Add(16 * time.Minute)
		if _, err := w.RunOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		var total, matching int
		err := f.s.pool.QueryRow(t.Context(), `SELECT count(*),count(*) FILTER(WHERE source=$2 AND element='' AND element_kind='' AND message LIKE '%available%' AND email_status='off') FROM sc_flow.interview_failures WHERE tenant_id=$1`, f.tenant, source).Scan(&total, &matching)
		if err != nil || total != 1 || matching != 1 {
			t.Fatal(total, matching, err)
		}
		return
	}
	wantFailures(t, f, source, 1)
}

func TestFlowFailureLoggedScheduledPath(t *testing.T) { scheduledFailure(t, true, false) }

func TestFlowFailureLoggedSchedule(t *testing.T) { scheduledFailure(t, false, false) }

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

func TestFlowFailureUnavailablePath(t *testing.T)     { scheduledFailure(t, true, true) }
func TestFlowFailureUnavailableSchedule(t *testing.T) { scheduledFailure(t, false, true) }

func TestFlowFailureOversizedAction(t *testing.T) {
	f := newReadFixture(t)
	seedAction(t, f, "TooMany", actionXML, true)
	// An active flow that no longer compiles refuses the list the same way.
	seedAction(t, f, "TooManyBroken", strings.Replace(actionXML, "<start/>", "<start/><assignments><name>A</name><first/></assignments>", 1), true)
	for _, name := range []string{"TooMany", "TooManyBroken"} {
		code, body := f.do("POST", flowActionsPath+"/"+name, `{"inputs":[`+strings.Repeat("{},", 2000)+"{}]}", false)
		rows, _ := body.([]any)
		if code != 400 || len(rows) != 2001 {
			t.Fatal(name, code, len(rows))
		}
		for _, row := range rows {
			r := row.(map[string]any)
			if fmt.Sprint(r["errors"]) != "[map[fields:[] message:Cannot specify more than 2000 requests statusCode:UNKNOWN_EXCEPTION]]" || fmt.Sprint(r["outputValues"]) != "map[Flow__InterviewStatus:Error]" {
				t.Fatal(name, r)
			}
		}
		wantFailures(t, f, "api", 0)
	}
	// Within the limit, each failed input of the broken flow is logged.
	f.do("POST", flowActionsPath+"/TooManyBroken", `{"inputs":[{},{}]}`, false)
	var logged int
	if err := f.s.pool.QueryRow(t.Context(), "SELECT count(*) FROM sc_flow.interview_failures WHERE tenant_id=$1", f.tenant).Scan(&logged); err != nil || logged != 2 {
		t.Fatal(logged, err)
	}
}

func TestFlowFailureCompositeCauses(t *testing.T) {
	for _, cause := range []error{context.Canceled, &pgconn.PgError{Code: "40P01"}} {
		_, storage := itemError(t.Context(), cause)
		_, _, err := runComposite(t.Context(), nil, Principal{}, CompositeRequest{}, nil, func(context.Context) (pgx.Tx, error) { return nil, storage })
		var api *APIError
		var pg *pgconn.PgError
		if _, ok := cause.(*pgconn.PgError); ok && (!errors.As(err, &pg) || pg.Code != "40P01") {
			t.Errorf("missing deadlock: %v", err)
		}
		if !errors.Is(err, cause) || !errors.As(err, &api) || api.Code != "SERVER_UNAVAILABLE" || api.Status != 500 || api.Message != "Storage operation failed" {
			t.Errorf("lost %v: %v", cause, err)
		}
	}
}

func TestFlowFailureCompositeTwo(t *testing.T) {
	f := failingSave(t)
	var subs []string
	for _, id := range []string{"a", "b"} {
		subs = append(subs, fmt.Sprintf(`{"referenceId":%q,"method":"POST","url":"/services/data/v65.0/sobjects/Opportunity","body":%s}`, id, f.oppBody(id)))
	}
	code, body := f.do("POST", "composite", `{"allOrNone":false,"compositeRequest":[`+strings.Join(subs, ",")+"]}", false)
	if code != 200 {
		t.Fatal(code, body)
	}
	responses := body.(map[string]any)["compositeResponse"].([]any)
	if len(responses) != 2 {
		t.Fatal(body)
	}
	for i, id := range []string{"a", "b"} {
		row := responses[i].(map[string]any)
		if row["referenceId"] != id || row["httpStatusCode"] != float64(400) {
			t.Fatal(row)
		}
	}
	wantFailures(t, f, "after-save", 2)
}

func TestFlowFailureCollectionMasterReplay(t *testing.T) {
	f := masterRuleHTTP(t)
	a, b := f.master("A"), f.master("B")
	installAfterSaveFlow(t, f.readFixture, "Rd__c", strings.NewReplacer("FirstName", "LastName", "<stringValue>only</stringValue>", "<elementReference>$Record.Stage__c</elementReference>").Replace(missingContact))
	calls := 0
	t.Cleanup(records.ObserveStagesForTest(nil))
	records.RegisterSlot(records.StageBeforeTriggers, "Rd__c", func(context.Context, *records.Automation, records.SlotRow) error { calls++; return nil })
	var rows []string
	for _, body := range []string{detailJSON(a, "1", ""), detailJSON(b, "150", "Won"), detailJSON(a, "30", "Won")} {
		rows = append(rows, `{"attributes":{"type":"Rd__c"},`+body[1:])
	}
	code, body := f.do("POST", "composite/sobjects", `{"allOrNone":false,"records":[`+strings.Join(rows, ",")+"]}", false)
	if code != 200 || calls <= 3 || !strings.Contains(fmt.Sprint(body), "total exceeded") {
		t.Fatal(calls, code, body)
	}
	f.want("survivor", a, "30", "1")
	wantFailures(t, f.readFixture, "after-save", 1)
}

func TestFlowFailureBulkLockReplay(t *testing.T) {
	f := newReadFixture(t)
	installAfterSaveFlow(t, f, "Opportunity", strings.NewReplacer("FirstName", "LastName", "<stringValue>only</stringValue>", "<elementReference>$Record.Description</elementReference>").Replace(missingContact))
	calls := 0
	t.Cleanup(records.ObserveStagesForTest(nil))
	records.RegisterSlot(records.StageBeforeTriggers, "Opportunity", func(_ context.Context, _ *records.Automation, row records.SlotRow) error {
		if row.New("Name") == "locked" {
			calls++
			if calls == 1 {
				return &pgconn.PgError{Code: "40P01", Message: "deadlock detected"}
			}
		}
		return nil
	})
	id := f.closedIngest(`{"object":"Opportunity","operation":"insert"}`, "Name,StageName,CloseDate,Description\nfault,Prospecting,2027-01-01,\nlocked,Prospecting,2027-01-01,ok\n")
	f.runBulkJob(id)
	if calls != 2 {
		t.Fatal("locked row attempts", calls)
	}
	wantFailures(t, f, "after-save", 1)
}

func TestFlowFailureTenantVisibilityAndCascade(t *testing.T) {
	f := failingSave(t)
	other := newReadFixture(t)
	f.do("POST", "sobjects/Opportunity", f.oppBody("fault"), false)
	wantFailures(t, f, "after-save", 1)
	ctx := t.Context()
	tx, err := f.s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SET LOCAL ROLE salescompel_records"); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []struct {
		tenant string
		want   int
	}{{f.tenant, 1}, {other.tenant, 0}} {
		if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", scope.tenant); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM sc_flow.interview_failures WHERE tenant_id=$1", f.tenant).Scan(&n); err != nil || n != scope.want {
			t.Fatal(scope, n, err)
		}
	}
	if _, err = f.s.pool.Exec(ctx, "DELETE FROM sc_catalog.flow_definitions WHERE tenant_id=$1 AND api_name='AfterWrite'", f.tenant); err != nil {
		t.Fatal(err)
	}
	wantFailures(t, f, "after-save", 0)
}
