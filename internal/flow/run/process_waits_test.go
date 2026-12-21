package run

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// waitNow is 19:04 on January 1 in the org's zone, Los Angeles.
var waitNow = time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)

type waitFixture struct {
	*recordFixture
	ctx context.Context
}

func waitProbe(t *testing.T) *waitFixture {
	t.Helper()
	f := afterProbe(t)
	for _, in := range []metadata.FieldInput{
		{Object: "Account", Name: "Due__c", Label: "Due", Type: "Date"},
		{Object: "Account", Name: "At__c", Label: "At", Type: "DateTime"},
	} {
		_, err := metadata.CreateFieldTx(t.Context(), f.db, f.p.Tenant, in)
		check(t, err)
	}
	_, err := f.db.Exec(t.Context(), "UPDATE sc_catalog.settings SET time_zone_sid_key='America/Los_Angeles' WHERE tenant_id=$1", f.p.Tenant)
	check(t, err)
	reloadBefore(t, f)
	return &waitFixture{f, context.WithValue(t.Context(), scheduledTimeKey{}, waitNow)}
}

// waitEvent is due offset units from field, or from the rule's time when field is empty.
func waitEvent(name, field string, offset int, unit string) string {
	param := func(name, kind, val string) string {
		return "<inputParameters><name>" + name + "</name><value><" + kind + ">" + val + "</" + kind + "></value></inputParameters>"
	}
	kind := "DateRefAlarmEvent"
	params := param("TimeTableColumnEnumOrId", "stringValue", "Account") + param("TimeFieldColumnEnumOrId", "stringValue", field) + param("EntityObjectId", "elementReference", "current.Id")
	if field == "" {
		kind, params = "AlarmEvent", param("AlarmTime", "elementReference", "WaitStart")
	}
	return "<waitEvents><name>" + name + "</name><conditionLogic>and</conditionLogic>" + processCondition(name+"_postActionExecutionVariable", "EqualTo", "<booleanValue>false</booleanValue>") +
		processConnector("Later") + "<eventType>" + kind + "</eventType>" + params +
		param("TimeOffset", "numberValue", fmt.Sprint(offset)) + param("TimeOffsetUnit", "stringValue", unit) + "</waitEvents>"
}

// waitProcess is written as Process Builder writes one rule with scheduled
// actions, for Accounts whose name starts with "go". Outside the criteria it
// asks to cancel the wait. A record that newly meets them goes through action,
// elements that begin at Act and end at the wait W.
func waitProcess(trigger string, repeat bool, action string, events ...string) string {
	starts := func(ref string) string {
		return processCondition(ref+".Name", "StartsWith", "<stringValue>go</stringValue>")
	}
	otherwise := func(next string) string {
		return "<defaultConnector><targetReference>" + next + "</targetReference></defaultConnector>"
	}
	start := "Act"
	if action == "" {
		start = "W"
	}
	body := "<decisions><name>Step</name><rules><name>Holds</name>" + starts("current") + processConnector("Rule") + "</rules>" + otherwise("Cancel") + "</decisions>" +
		"<assignments><name>Cancel</name><assignmentItems><assignToReference>cancelWaits</assignToReference><operator>Add</operator><value><stringValue>W</stringValue></value></assignmentItems>" + processConnector("Rule") + "</assignments>" +
		"<decisions><name>Rule</name><rules><name>Met</name>" + starts("current") + processConnector("Newly") + "</rules></decisions>" +
		"<decisions><name>Newly</name><rules><name>New</name>" + processCondition("prior", "IsNull", "<booleanValue>true</booleanValue>") + processConnector(start) + "</rules>" +
		"<rules><name>Already</name>" + starts("prior") + "</rules>" + otherwise(start) + "</decisions>" +
		action + "<waits><name>W</name>" + strings.Join(events, "") + "</waits>" + createTask("Later", "later", "") +
		"<variables><name>cancelWaits</name><dataType>String</dataType><isCollection>true</isCollection><isOutput>true</isOutput></variables>" +
		"<variables><name>WaitStart</name><dataType>DateTime</dataType><value><elementReference>$Flow.CurrentDateTime</elementReference></value></variables>"
	for _, e := range events {
		name, _, _ := strings.Cut(strings.TrimPrefix(e, "<waitEvents><name>"), "<")
		body += "<variables><name>" + name + "_postActionExecutionVariable</name><dataType>Boolean</dataType><value><booleanValue>false</booleanValue></value></variables>"
	}
	return processXML("Account", trigger, body, repeat)
}

func (f *waitFixture) create(values map[string]any) string {
	f.t.Helper()
	id, err := f.tx.Create(f.ctx, "Account", values)
	check(f.t, err)
	return id
}

func (f *waitFixture) update(id string, values map[string]any) {
	f.t.Helper()
	check(f.t, f.tx.Update(f.ctx, "Account", id, values))
}

func (f *waitFixture) sql(query string) {
	f.t.Helper()
	tag, err := f.db.Exec(f.t.Context(), query, f.p.Tenant)
	check(f.t, err)
	if tag.RowsAffected() == 0 {
		f.t.Fatal("no rows:", query)
	}
}

// want compares a record's items, as "path": "due time in UTC" or "parked".
func (f *waitFixture) want(id string, want map[string]string) {
	f.t.Helper()
	rows, err := f.db.Query(f.t.Context(), `SELECT path_name,coalesce(to_char(due_at AT TIME ZONE 'UTC','YYYY-MM-DD HH24:MI:SS'),'parked')
 FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND record_id=$2 AND kind='process' AND state='pending'`, f.p.Tenant, id)
	check(f.t, err)
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var path, due string
		check(f.t, rows.Scan(&path, &due))
		if _, twice := got[path]; twice {
			f.t.Fatal("queued twice:", path)
		}
		got[path] = due
	}
	check(f.t, rows.Err())
	if !maps.Equal(got, want) {
		f.t.Fatalf("items = %v, want %v", got, want)
	}
}

var bothTriggers = []string{"onAllChanges", "onCreateOnly"}

func TestProcessQueues(t *testing.T) {
	f := waitProbe(t)
	activateBefore(t, f.recordFixture, "Queue", waitProcess("onAllChanges", false, "",
		waitEvent("Before", "Due__c", -3, "Days"), waitEvent("After", "Due__c", 2, "Days"), waitEvent("Clock", "Due__c", 48, "Hours"),
		waitEvent("Wall", "At__c", 1, "Days"), waitEvent("Elapsed", "At__c", 24, "Hours"),
		waitEvent("FromRule", "", 1, "Hours"), waitEvent("Past", "", -2, "Days")))
	// The clocks go forward on March 10, 2030.
	id := f.create(map[string]any{"Name": "go", "Due__c": "2030-03-09", "At__c": "2030-03-09T18:30:00.000Z"})
	f.want(id, map[string]string{
		"W.Before": "2030-03-06 08:00:00", "W.After": "2030-03-11 07:00:00", "W.Clock": "2030-03-11 08:00:00",
		"W.Wall": "2030-03-10 17:30:00", "W.Elapsed": "2030-03-10 18:30:00",
		"W.FromRule": "2030-01-02 04:04:05", "W.Past": "2030-01-02 03:04:05",
	})
	wantTasks(t, f.recordFixture) // nothing runs during the save
	var n int
	check(t, f.db.QueryRow(t.Context(), `SELECT count(*) FROM sc_flow.scheduled_items i JOIN sc_catalog.flow_versions v ON (v.tenant_id,v.id,v.definition_id)=(i.tenant_id,i.version_id,i.definition_id)
 WHERE i.tenant_id=$1 AND i.run_as=$2`, f.p.Tenant, f.p.User).Scan(&n))
	if n != 7 {
		t.Fatalf("%d items name their version and the user who saved", n)
	}
	// Already in the past when queued.
	past := f.create(map[string]any{"Name": "go", "Due__c": "2029-12-01", "At__c": "2029-12-01T00:00:00.000Z"})
	f.want(past, map[string]string{
		"W.Before": "2030-01-02 03:04:05", "W.After": "2030-01-02 03:04:05", "W.Clock": "2030-01-02 03:04:05",
		"W.Wall": "2030-01-02 03:04:05", "W.Elapsed": "2030-01-02 03:04:05",
		"W.FromRule": "2030-01-02 04:04:05", "W.Past": "2030-01-02 03:04:05",
	})
}

// S2
func TestProcessCancels(t *testing.T) {
	f := waitProbe(t)
	activateBefore(t, f.recordFixture, "Queue", waitProcess("onAllChanges", false, "", waitEvent("One", "Due__c", 0, "Days"), waitEvent("Two", "", 1, "Days")))
	id := f.create(map[string]any{"Name": "go", "Due__c": "2030-02-01"})
	other := f.create(map[string]any{"Name": "go", "Due__c": "2030-02-01"})
	items := map[string]string{"W.One": "2030-02-01 08:00:00", "W.Two": "2030-01-03 03:04:05"}
	f.want(id, items)
	f.update(id, map[string]any{"Name": "go on"})
	f.want(id, items)
	f.sql("UPDATE sc_flow.scheduled_items SET state='running',lease_owner='w',lease_until=now() WHERE tenant_id=$1 AND path_name='W.One'")
	f.update(id, map[string]any{"Name": "left"})
	f.want(id, map[string]string{})
	var leased int
	check(t, f.db.QueryRow(t.Context(), "SELECT count(*) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND record_id=$2", f.p.Tenant, id).Scan(&leased))
	if leased != 0 {
		t.Fatal("an item that a worker has only leased survived")
	}
	f.want(other, map[string]string{"W.Two": "2030-01-03 03:04:05"})
	f.update(id, map[string]any{"Name": "go"})
	f.want(id, items)
}

// S3
func TestProcessCreateOnlyKeeps(t *testing.T) {
	f := waitProbe(t)
	activateBefore(t, f.recordFixture, "Queue", waitProcess("onCreateOnly", false, "", waitEvent("One", "Due__c", 0, "Days")))
	id := f.create(map[string]any{"Name": "go", "Due__c": "2030-02-01"})
	f.update(id, map[string]any{"Name": "left"})
	f.want(id, map[string]string{"W.One": "2030-02-01 08:00:00"})
}

// S4
func TestProcessRetimes(t *testing.T) {
	for _, trigger := range bothTriggers {
		t.Run(trigger, func(t *testing.T) {
			f := waitProbe(t)
			activateBefore(t, f.recordFixture, "Queue", waitProcess(trigger, false, "", waitEvent("One", "Due__c", 1, "Days"), waitEvent("Two", "", 1, "Days")))
			id := f.create(map[string]any{"Name": "go", "Due__c": "2030-02-01"})
			for _, tc := range [][2]string{{"2030-03-01", "2030-03-02 08:00:00"}, {"2030-01-20", "2030-01-21 08:00:00"}, {"2029-01-01", "2030-01-02 03:04:05"}, {"2030-02-02", "2030-02-03 08:00:00"}} {
				f.update(id, map[string]any{"Due__c": tc[0]})
				f.want(id, map[string]string{"W.One": tc[1], "W.Two": "2030-01-03 03:04:05"})
			}
		})
	}
}

// S5 and S6
func TestProcessBlankDate(t *testing.T) {
	for _, trigger := range bothTriggers {
		t.Run(trigger, func(t *testing.T) {
			f := waitProbe(t)
			activateBefore(t, f.recordFixture, "Queue", waitProcess(trigger, false, "", waitEvent("One", "Due__c", 0, "Days")))
			id := f.create(map[string]any{"Name": "go"})
			for _, tc := range []struct {
				date any
				want string
			}{{nil, "parked"}, {"2030-02-01", "2030-02-01 08:00:00"}, {nil, "parked"}, {"2030-02-02", "2030-02-02 08:00:00"}} {
				f.update(id, map[string]any{"Due__c": tc.date})
				f.want(id, map[string]string{"W.One": tc.want})
			}
		})
	}
}

// S7
func TestProcessRanStaysDone(t *testing.T) {
	f := waitProbe(t)
	activateBefore(t, f.recordFixture, "Queue", waitProcess("onAllChanges", false, "", waitEvent("One", "Due__c", 0, "Days"), waitEvent("Two", "Due__c", 1, "Days")))
	id := f.create(map[string]any{"Name": "go", "Due__c": "2030-02-01"})
	f.sql("DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND path_name='W.One'") // as a run does
	f.update(id, map[string]any{"Due__c": "2030-03-01"})
	f.want(id, map[string]string{"W.Two": "2030-03-02 08:00:00"})
}

// S8
func TestProcessDeactivatedRetimes(t *testing.T) {
	f := waitProbe(t)
	activateBefore(t, f.recordFixture, "Queue", waitProcess("onAllChanges", false, "", waitEvent("One", "Due__c", 0, "Days")))
	id := f.create(map[string]any{"Name": "go", "Due__c": "2030-02-01"})
	check(t, flow.Deactivate(t.Context(), f.db, "Queue"))
	reloadBefore(t, f.recordFixture)
	f.update(id, map[string]any{"Name": "left"}) // an inactive process cancels nothing
	f.update(id, map[string]any{"Due__c": "2030-03-01"})
	f.want(id, map[string]string{"W.One": "2030-03-01 08:00:00"})
	f.update(id, map[string]any{"Due__c": nil})
	f.want(id, map[string]string{"W.One": "parked"})
	f.want(f.create(map[string]any{"Name": "go"}), map[string]string{})
}

// S9
func TestProcessRecordDeleted(t *testing.T) {
	f := waitProbe(t)
	activateBefore(t, f.recordFixture, "Queue", waitProcess("onAllChanges", false, "", waitEvent("One", "Due__c", 0, "Days"), waitEvent("Two", "", 1, "Days")))
	id, kept := f.create(map[string]any{"Name": "go"}), f.create(map[string]any{"Name": "go"})
	check(t, f.tx.Delete(f.ctx, "Account", id))
	f.want(id, map[string]string{})
	f.want(kept, map[string]string{"W.One": "parked", "W.Two": "2030-01-03 03:04:05"})
}

func TestProcessCancelsOlderVersion(t *testing.T) {
	f := waitProbe(t)
	activateBefore(t, f.recordFixture, "Queue", waitProcess("onAllChanges", false, "", waitEvent("Old", "Due__c", 0, "Days"), waitEvent("One", "Due__c", 0, "Days")))
	left, again := f.create(map[string]any{"Name": "go", "Due__c": "2030-02-01"}), f.create(map[string]any{"Name": "go", "Due__c": "2030-02-01"})
	n, _, err := flow.AddVersion(t.Context(), f.db, "Queue", []byte(waitProcess("onAllChanges", false, "", waitEvent("One", "Due__c", 5, "Days"))), f.p.User)
	check(t, err)
	report, err := flow.Activate(t.Context(), f.db, "Queue", n)
	check(t, err)
	if !report.Supported || n != 2 {
		t.Fatal(n, report)
	}
	reloadBefore(t, f.recordFixture)
	// Until then, the items keep the offsets of the version that queued them.
	f.update(left, map[string]any{"Due__c": "2030-02-02"})
	f.want(left, map[string]string{"W.Old": "2030-02-02 08:00:00", "W.One": "2030-02-02 08:00:00"})
	f.update(left, map[string]any{"Name": "left"})
	f.want(left, map[string]string{})
	// Reach the wait again without an edit that cancels it first.
	f.sql("UPDATE public.accounts SET name='left' WHERE tenant_id=$1 AND name='go'")
	f.update(again, map[string]any{"Name": "go"})
	f.want(again, map[string]string{"W.One": "2030-02-06 08:00:00"})
}

func TestProcessActionChangesDate(t *testing.T) {
	const february, march = "2030-02-01 08:00:00", "2030-03-01 08:00:00"
	text := func(s string) string { return "<stringValue>" + s + "</stringValue>" }
	move := processUpdate("Act", "Due__c", "<dateValue>2030-03-01</dateValue>", "W")
	leave := processUpdate("Act", "Name", text("left"), "W")
	for _, tc := range []struct {
		name, action string
		repeat       bool
		want         map[string]string
	}{
		{"date", move, false, map[string]string{"W.One": march}},
		{"date, repeat", move, true, map[string]string{"W.One": march}},
		{"criteria", leave, false, map[string]string{"W.One": february}},
		// The second run saw the record leave the criteria.
		{"criteria, repeat", leave, true, map[string]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := waitProbe(t)
			activateBefore(t, f.recordFixture, "Queue", waitProcess("onAllChanges", tc.repeat, tc.action, waitEvent("One", "Due__c", 0, "Days")))
			f.want(f.create(map[string]any{"Name": "go", "Due__c": "2030-02-01"}), tc.want)
			id := f.create(map[string]any{"Name": "new", "Due__c": "2030-02-01"})
			f.update(id, map[string]any{"Name": "go"})
			f.want(id, tc.want)
		})
	}
}

// An earlier process changes the record, so the repeating one runs on the new
// values first and on the save's own, older values after that.
func TestProcessOlderValuesDontDecide(t *testing.T) {
	for _, tc := range []struct {
		name, save, change string
		want               map[string]string
	}{
		{"queued on the newer", "ready", "go", map[string]string{"W.One": "2030-02-01 08:00:00"}},
		{"cancelled on the newer", "go away", "left", map[string]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := waitProbe(t)
			is := processCondition("current.Name", "EqualTo", "<stringValue>"+tc.save+"</stringValue>")
			activateBefore(t, f.recordFixture, "First", processXML("Account", "onAllChanges", processDecision(is, "Change")+processUpdate("Change", "Name", "<stringValue>"+tc.change+"</stringValue>", ""), false))
			activateBefore(t, f.recordFixture, "Second", waitProcess("onAllChanges", true, "", waitEvent("One", "Due__c", 0, "Days")))
			id := f.create(map[string]any{"Name": "new", "Due__c": "2030-02-01"})
			f.update(id, map[string]any{"Name": tc.save})
			f.want(id, tc.want)
		})
	}
}

// Reaching a wait spends one of the six runs, as an action does.
func TestProcessWaitCounts(t *testing.T) {
	f := waitProbe(t)
	g, report := flow.Compile(&f.catalog, []byte(waitProcess("onAllChanges", true, "", waitEvent("One", "", 1, "Days"))))
	if !report.Supported {
		t.Fatal(report)
	}
	ctx, a := f.tx.Automation(f.ctx)
	for i := range 7 {
		run, ok := a.StartProcessRun("process", "record")
		if ok != (i < 6) {
			t.Fatalf("run %d admitted: %t", i+1, ok)
		}
		if !ok {
			return
		}
		if _, err := runAfterSave(ctx, a, f.db, g, Origin{}, "Queue#1", map[string]any{"Name": "go"}, nil, waitNow, run); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProcessRetimeKeepsRetry(t *testing.T) {
	f := waitProbe(t)
	activateBefore(t, f.recordFixture, "Queue", waitProcess("onAllChanges", false, "", waitEvent("One", "Due__c", 0, "Days")))
	id := f.create(map[string]any{"Name": "go", "Due__c": "2030-01-02"})
	f.sql("UPDATE sc_flow.scheduled_items SET attempts=2,reclaims=1,last_error='x',due_at='2030-01-02 09:00:00+00' WHERE tenant_id=$1")
	state := func() string {
		var got string
		check(t, f.db.QueryRow(t.Context(), "SELECT concat_ws(' ',attempts,reclaims,last_error) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND record_id=$2", f.p.Tenant, id).Scan(&got))
		return got
	}
	for _, edit := range []map[string]any{{"Description": "edited"}, {"Due__c": "2030-01-02"}} {
		f.update(id, edit)
		f.want(id, map[string]string{"W.One": "2030-01-02 09:00:00"})
		if got := state(); got != "2 1 x" {
			t.Fatal(got)
		}
	}
	f.update(id, map[string]any{"Due__c": "2030-01-05"})
	f.want(id, map[string]string{"W.One": "2030-01-05 08:00:00"})
	if got := state(); got != "0 0" {
		t.Fatal(got)
	}
}

func TestProcessPartialSuccessQueue(t *testing.T) {
	f := waitProbe(t)
	activateBefore(t, f.recordFixture, "Queue", waitProcess("onAllChanges", false, "", waitEvent("One", "Due__c", 0, "Days")))
	// Refuses its row after the process has queued the action.
	bad := `<recordCreates><name>Step</name><object>Contact</object><inputAssignments><field>FirstName</field><value><stringValue>no last name</stringValue></value></inputAssignments></recordCreates>`
	installAfter(t, f.recordFixture, "Refuse", "Account", "Create", "", nameFilter("go bad"), bad)
	ids := make([]string, 200)
	failed, err := f.tx.Retry(f.ctx, len(ids), func(ctx context.Context, attempt *records.Tx, failed map[int]error) error {
		ctx, a := attempt.Automation(ctx)
		clear(ids)
		rows := make([]records.BatchRow, 0, len(ids))
		for i := range ids {
			name := "go"
			if i == 70 {
				name = "go bad"
			}
			rows = append(rows, records.BatchRow{Data: map[string]any{"Name": name, "Due__c": "2030-02-01"}})
		}
		results, err := a.SaveBatch(ctx, records.ModeUser, "Account", rows)
		for i, r := range results {
			if r.Err != nil {
				failed[i] = r.Err
				continue
			}
			ids[i] = r.ID
		}
		return err
	})
	check(t, err)
	if len(failed) != 1 || failed[70] == nil {
		t.Fatal(failed)
	}
	var queued []string
	rows, err := f.db.Query(t.Context(), "SELECT record_id FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND kind='process'", f.p.Tenant)
	check(t, err)
	defer rows.Close()
	for rows.Next() {
		var id string
		check(t, rows.Scan(&id))
		queued = append(queued, id)
	}
	check(t, rows.Err())
	want := slices.Delete(slices.Clone(ids), 70, 71)
	slices.Sort(want)
	slices.Sort(queued)
	if !slices.Equal(queued, want) {
		t.Fatalf("queued for %d records, want %d", len(queued), len(want))
	}
}

// The one listing of a transaction also finds inactive versions with waiting
// actions, from the first save to the last.
func TestProcessWaitsListingQueries(t *testing.T) {
	f := waitProbe(t)
	activateBefore(t, f.recordFixture, "Queue", waitProcess("onCreateOnly", false, "", waitEvent("One", "Due__c", 0, "Days")))
	id := f.create(map[string]any{"Name": "go", "Due__c": "2030-02-01"})
	check(t, flow.Deactivate(t.Context(), f.db, "Queue"))
	counter := &listingCounter{Tx: f.db}
	f.db = counter
	reloadBefore(t, f.recordFixture)
	ctx := records.BeginUnit(f.ctx)
	_, err := f.tx.Create(ctx, "Contact", map[string]any{"LastName": "unrelated"})
	check(t, err)
	check(t, f.tx.Update(ctx, "Account", id, map[string]any{"Due__c": "2030-02-03"}))
	check(t, f.tx.EndUnit(ctx))
	if counter.listings != 1 {
		t.Fatalf("got %d listings, want 1", counter.listings)
	}
	f.want(id, map[string]string{"W.One": "2030-02-03 08:00:00"})
}

// A scheduled action may queue itself again only for later.
func TestProcessWaitSelfReschedule(t *testing.T) {
	f := waitProbe(t)
	activateBefore(t, f.recordFixture, "Queue", waitProcess("onAllChanges", false, "", waitEvent("One", "Due__c", 0, "Days")))
	id := f.create(map[string]any{"Name": "left", "Due__c": "2030-01-01"})
	definition, _, _, err := flow.Get(t.Context(), f.db, "Queue")
	check(t, err)
	f.ctx = records.WithRunningProcess(f.ctx, definition.ID, "W.One", map[string]bool{id: true})
	err = f.tx.Update(f.ctx, "Account", id, map[string]any{"Name": "go"})
	if err == nil || !strings.Contains(err.Error(), "We can't save this record because the “P74 Act” process failed.") || !strings.Contains(err.Error(), "SELF_RESCHEDULING_ASYNC_PATH") {
		t.Fatal(err)
	}
}
