package platform

// The schedule worker runs the queued and scheduled items of a callout
// graph each alone in a segment driver, outside any retry (Plan 105 Task 28).
// The flows call Echo.getEcho with the record's Name on the listener of
// newFlowCalloutFixture.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/flow/schedule"
	"salescompel/internal/records"
)

// echoCall is the action Call1, which sends $Record.Name to Echo.getEcho and
// goes on to next.
func echoCall(next string) string {
	connector := ""
	if next != "" {
		connector = "<connector><targetReference>" + next + "</targetReference></connector>"
	}
	return "<actionCalls><name>Call1</name><actionName>Echo.getEcho</actionName><actionType>externalService</actionType>" + connector +
		"<inputParameters><name>id</name><value><elementReference>$Record.Name</elementReference></value></inputParameters>" +
		"<outputParameters><name>200</name><assignToReference>out</assignToReference></outputParameters></actionCalls>"
}

const echoOut = "<variables><name>out</name><dataType>String</dataType></variables>"

// queuedFlow runs elements on an asynchronous path of Account create,
// starting at first.
func queuedFlow(first, elements string) string {
	return "<Flow><label>Queued echo</label><processType>AutoLaunchedFlow</processType><start><object>Account</object><triggerType>RecordAfterSave</triggerType>" +
		"<recordTriggerType>Create</recordTriggerType><scheduledPaths><pathType>AsyncAfterCommit</pathType><connector><targetReference>" + first +
		"</targetReference></connector></scheduledPaths></start>" + echoOut + elements + "</Flow>"
}

// Elements around Call1: noteAfter updates the record, badAfter creates a
// Contact without its required LastName, makeBefore creates one before it.
const (
	noteAfter = "<recordUpdates><name>Note</name><object>Account</object><filters><field>Id</field><operator>EqualTo</operator><value><elementReference>$Record.Id</elementReference></value></filters>" +
		"<inputAssignments><field>Description</field><value><stringValue>after call</stringValue></value></inputAssignments></recordUpdates>"
	badAfter   = "<recordCreates><name>Bad</name><object>Contact</object><inputAssignments><field>FirstName</field><value><stringValue>bad</stringValue></value></inputAssignments></recordCreates>"
	makeBefore = "<recordCreates><name>Make</name><connector><targetReference>Call1</targetReference></connector><object>Contact</object>" +
		"<inputAssignments><field>LastName</field><value><stringValue>made-before-call</stringValue></value></inputAssignments></recordCreates>"
)

// newQueueFixture is newFlowCalloutFixture with xml active as QueuedEcho.
func newQueueFixture(t *testing.T, xml string) *flowCalloutFixture {
	t.Helper()
	c := newFlowCalloutFixture(t)
	activateWriteFlow(t, c.readFixture, "QueuedEcho", xml)
	return c
}

// queueWorker opens a scheduler store that calls out through the fixture's
// client, and returns its worker for the fixture's tenant on the clock *now.
func (c *flowCalloutFixture) queueWorker(t *testing.T, now *time.Time) *schedule.Worker {
	t.Helper()
	urls := limitedURLs(t)
	s, err := OpenSchedulerWorker(context.Background(), urls[0], urls[1], 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	s.SetCredentialKeys(testCredentialKeys(t))
	s.SetCalloutClient(c.rt.callouts.Client)
	w := s.schedulerWorker(0)
	w.Now = func() time.Time { return *now }
	w.TenantScope = c.tenant
	return w
}

// queuedRow is a scheduled item as the tests read it.
type queuedRow struct {
	found              bool
	state, owner, last string
	attempts, offset   int
	lease, due         time.Time
}

// readItem reads the item that where selects, with $1 the tenant and $2 arg.
func (c *flowCalloutFixture) readItem(where string, arg any) (queuedRow, error) {
	q := queuedRow{found: true}
	err := scopedTx(c.s.pool, c.tenant, func(tx pgx.Tx) error {
		var lease, due *time.Time
		err := tx.QueryRow(context.Background(), `SELECT state,coalesce(lease_owner,''),coalesce(last_error,''),attempts,coalesce(schedule_offset,0),lease_until,due_at
 FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND `+where, c.tenant, arg).Scan(&q.state, &q.owner, &q.last, &q.attempts, &q.offset, &lease, &due)
		if errors.Is(err, pgx.ErrNoRows) {
			q.found = false
			return nil
		}
		if lease != nil {
			q.lease = *lease
		}
		if due != nil {
			q.due = *due
		}
		return err
	})
	return q, err
}

func (c *flowCalloutFixture) queuedItem(t *testing.T, where string, arg any) queuedRow {
	t.Helper()
	q, err := c.readItem(where, arg)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

// queueAccount creates the Account name, whose create queues an item, and
// returns its id and a clock just past the item's due time.
func (c *flowCalloutFixture) queueAccount(t *testing.T, name string) (string, time.Time) {
	t.Helper()
	id := c.created("Account", `{"Name":"`+name+`"}`)
	q := c.queuedItem(t, "record_id=$2", id)
	if !q.found || q.state != "pending" {
		t.Fatalf("queued for %s: %+v", name, q)
	}
	return id, q.due.Add(time.Second)
}

// hitPath returns the path of the listener's request i, or "".
func (c *flowCalloutFixture) hitPath(i int) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if i < len(c.hits) {
		return c.hits[i]
	}
	return ""
}

func runTurn(t *testing.T, w *schedule.Worker) {
	t.Helper()
	if _, err := w.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// wantRetried checks that the item of record failed once, with an error
// that holds code.
func (c *flowCalloutFixture) wantRetried(t *testing.T, record, code string) {
	t.Helper()
	if q := c.queuedItem(t, "record_id=$2", record); !q.found || q.state != "pending" || q.attempts != 1 || q.last == "" || !strings.Contains(q.last, code) {
		t.Fatalf("want a retry with %q: %+v", code, q)
	}
}

// wantFailedForGood checks that the item of record failed with no later
// attempt, with an error that holds code: its interview called out, and a
// retry would repeat the callout.
func (c *flowCalloutFixture) wantFailedForGood(t *testing.T, record, code string) {
	t.Helper()
	if q := c.queuedItem(t, "record_id=$2", record); !q.found || q.state != "failed" || q.attempts != 0 || q.owner != "" || !strings.Contains(q.last, code) {
		t.Fatalf("want a final failure with %q: %+v", code, q)
	}
}

func TestQueuedCalloutRunsOnce(t *testing.T) {
	c := newQueueFixture(t, queuedFlow("Call1", echoCall("")))
	id, now := c.queueAccount(t, "q-once")
	w := c.queueWorker(t, &now)
	runTurn(t, w)
	if n := c.requests(); n != 1 || c.hitPath(0) != "/echo/q-once" {
		t.Fatalf("%d requests, the first to %q", n, c.hitPath(0))
	}
	if q := c.queuedItem(t, "record_id=$2", id); q.found {
		t.Fatalf("the item is still queued: %+v", q)
	}
	runTurn(t, w)
	if n := c.requests(); n != 1 {
		t.Fatalf("%d requests after a second turn, want 1", n)
	}
}

// TestLeaseLapsedDuringCallout: before the callout the item's lease is made
// to outlast it, so a second worker does not claim the item meanwhile; a
// lease taken by another owner during the callout commits nothing after it.
func TestLeaseLapsedDuringCallout(t *testing.T) {
	c := newQueueFixture(t, queuedFlow("Call1", echoCall("Note")+noteAfter))
	id, now := c.queueAccount(t, "q-lease")
	w := c.queueWorker(t, &now)
	claimed := now.Add(2 * time.Minute) // the claim's lease
	later := claimed.Add(time.Second)
	second := c.queueWorker(t, &later)
	c.setHook(func(n int) error {
		if n != 1 {
			return nil
		}
		q, err := c.readItem("record_id=$2", id)
		if err != nil {
			return err
		}
		if !q.lease.After(claimed) {
			return fmt.Errorf("the lease ends %v during the callout, not after the claim's %v", q.lease, claimed)
		}
		if did, err := second.RunOnce(context.Background()); err != nil || did {
			return fmt.Errorf("a second worker past the claim's lease: did=%v err=%v", did, err)
		}
		return nil
	})
	defer c.setHook(nil)
	runTurn(t, w)
	if err := c.hookErr(); err != nil {
		t.Fatal(err)
	}
	if q := c.queuedItem(t, "record_id=$2", id); c.requests() != 1 || q.found {
		t.Fatalf("%d requests, item %+v", c.requests(), q)
	}
	if got := c.one("SELECT Description FROM Account WHERE Id = '"+id+"'", "Description"); got != "after call" {
		t.Fatalf("Description %q", got)
	}

	lost, at := c.queueAccount(t, "q-lost")
	now = at
	c.setHook(func(int) error {
		return scopedExec(c.s.pool, c.tenant, "UPDATE sc_flow.scheduled_items SET lease_owner='other' WHERE tenant_id=$1 AND record_id=$2", c.tenant, lost)
	})
	runTurn(t, w)
	if err := c.hookErr(); err != nil {
		t.Fatal(err)
	}
	if q := c.queuedItem(t, "record_id=$2", lost); c.requests() != 2 || !q.found || q.owner != "other" {
		t.Fatalf("%d requests, item %+v", c.requests(), q)
	}
	if got := c.one("SELECT Description FROM Account WHERE Id = '"+lost+"'", "Description"); got != "" {
		t.Fatalf("the write after a lost lease was committed: %q", got)
	}
}

func TestQueuedCalloutChunkErrorNoRepeat(t *testing.T) {
	c := newQueueFixture(t, queuedFlow("Call1", echoCall("Bad")+badAfter))
	id, now := c.queueAccount(t, "q-bad")
	w := c.queueWorker(t, &now)
	for range 2 { // the second turn finds nothing to run
		runTurn(t, w)
		c.wantFailedForGood(t, id, "REQUIRED_FIELD_MISSING")
		logged := scopedCount(t, c.s.pool, c.tenant, "SELECT count(*) FROM sc_flow.interview_failures WHERE tenant_id=$1 AND flow_name=$2", c.tenant, "QueuedEcho")
		if n := c.requests(); n != 1 || logged != 1 {
			t.Fatalf("%d requests, %d failures logged; want 1 and 1", n, logged)
		}
	}
}

// TestQueuedCalloutDriverErrorNoRepeat: a run cancelled during the callout
// can't begin its next segment; the item that called out is failed for
// good, not released to run again.
func TestQueuedCalloutDriverErrorNoRepeat(t *testing.T) {
	c := newQueueFixture(t, queuedFlow("Call1", echoCall("")))
	id, now := c.queueAccount(t, "q-cancel")
	w := c.queueWorker(t, &now)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.setHook(func(int) error { cancel(); return nil })
	defer c.setHook(nil)
	if _, err := w.RunOnce(ctx); err == nil {
		t.Fatal("a cancelled run reported no error")
	}
	c.wantFailedForGood(t, id, "The interview failed.")
	now = now.Add(time.Hour)
	runTurn(t, w)
	if n := c.requests(); n != 1 {
		t.Fatalf("%d requests, want 1", n)
	}
}

func TestQueuedCalloutAfterWrite(t *testing.T) {
	c := newQueueFixture(t, queuedFlow("Make", makeBefore+echoCall("")))
	id, now := c.queueAccount(t, "q-write")
	runTurn(t, c.queueWorker(t, &now))
	c.wantRetried(t, id, "CALLOUT_UNCOMMITTED_WORK")
	if n, logged := c.requests(), c.failures(t, "QueuedEcho", "CALLOUT_UNCOMMITTED_WORK"); n != 0 || logged != 1 {
		t.Fatalf("%d requests, %d failures logged; want 0 and 1", n, logged)
	}
	code, body := c.query("SELECT Id FROM Contact WHERE LastName = 'made-before-call'")
	if res, _ := body.(map[string]any); code != 200 || res["totalSize"] != float64(0) {
		t.Fatalf("the write was kept: %d %v", code, body)
	}
}

func TestQueuedCalloutPrincipalAccess(t *testing.T) {
	c := newQueueFixture(t, queuedFlow("Call1", echoCall("")))
	var set string
	err := scopedTx(c.s.pool, c.tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "DELETE FROM sc_setup.external_credential_principal_access WHERE tenant_id=$1 AND principal_id=$2 RETURNING permission_set_id",
			c.tenant, driverPrincipalID).Scan(&set)
	})
	if err != nil {
		t.Fatal(err)
	}
	id, now := c.queueAccount(t, "q-access")
	w := c.queueWorker(t, &now)
	runTurn(t, w)
	c.wantRetried(t, id, "CALLOUT_FAILED")
	if n := c.requests(); n != 0 {
		t.Fatalf("without access: %d requests", n)
	}
	ownerIn(t, c.s, c.tenant, "INSERT INTO sc_setup.external_credential_principal_access(tenant_id,principal_id,permission_set_id) VALUES($1,$2,$3)", c.tenant, driverPrincipalID, set)
	now = c.queuedItem(t, "record_id=$2", id).due.Add(time.Second)
	runTurn(t, w)
	if q := c.queuedItem(t, "record_id=$2", id); c.requests() != 1 || q.found {
		t.Fatalf("with access: %d requests, item %+v", c.requests(), q)
	}
}

func TestQueuedCalloutCatalogChanged(t *testing.T) {
	c := newQueueFixture(t, queuedFlow("Call1", echoCall("")))
	id, now := c.queueAccount(t, "q-changed")
	c.setHook(func(int) error {
		return c.ownerChange("UPDATE sc_setup.external_service_registrations SET revision=revision+1 WHERE tenant_id=$1 AND name='Echo'")
	})
	defer c.setHook(nil)
	runTurn(t, c.queueWorker(t, &now))
	if err := c.hookErr(); err != nil {
		t.Fatal(err)
	}
	c.wantFailedForGood(t, id, "CALLOUT_CATALOG_CHANGED")
	if n, logged := c.requests(), c.failures(t, "QueuedEcho", "CALLOUT_CATALOG_CHANGED"); n != 1 || logged != 1 {
		t.Fatalf("%d requests, %d failures logged; want 1 and 1", n, logged)
	}
}

// withinOnly offers the worker Within only, as Records without a segment
// driver does.
type withinOnly struct{ r schedule.Records }

func (w withinOnly) Within(ctx context.Context, tenant, user string, fn func(*records.Tx) error) error {
	return w.r.Within(ctx, tenant, user, fn)
}

func TestCalloutItemsNeedDriver(t *testing.T) {
	c := newQueueFixture(t, queuedFlow("Call1", echoCall("")))
	id, now := c.queueAccount(t, "q-driver")
	w := c.queueWorker(t, &now)
	w.Records = withinOnly{w.Records}
	runTurn(t, w)
	c.wantRetried(t, id, "Callouts aren't available")
	if n := c.requests(); n != 0 {
		t.Fatalf("%d requests", n)
	}
}

// TestScheduledCalloutProgressPerInterview: a schedule-triggered callout
// graph commits each record's interview with the item's offset, so a lease
// lost during the second record's callout keeps the first one's progress.
func TestScheduledCalloutProgressPerInterview(t *testing.T) {
	c := newFlowCalloutFixture(t)
	for _, name := range []string{"match-1", "match-2", "match-3"} {
		c.created("Account", `{"Name":"`+name+`"}`)
	}
	activateWriteFlow(t, c.readFixture, "ScheduledEcho", "<Flow><label>Scheduled echo</label><processType>AutoLaunchedFlow</processType><start><object>Account</object>"+
		"<triggerType>Scheduled</triggerType><schedule><frequency>Once</frequency><startDate>2040-01-01</startDate><startTime>00:00:00.000Z</startTime></schedule>"+
		"<filters><field>Name</field><operator>StartsWith</operator><value><stringValue>match-</stringValue></value></filters>"+
		"<connector><targetReference>Call1</targetReference></connector></start>"+echoOut+echoCall("")+"</Flow>")
	now := time.Date(2039, 12, 30, 0, 0, 0, 0, time.UTC)
	w := c.queueWorker(t, &now)
	runTurn(t, w) // queues the occurrence
	q := c.queuedItem(t, "kind=$2", "schedule")
	if !q.found {
		t.Fatal("no occurrence queued")
	}
	now = q.due.Add(time.Second)
	c.setHook(func(n int) error {
		if n != 2 {
			return nil
		}
		return scopedExec(c.s.pool, c.tenant, "UPDATE sc_flow.scheduled_items SET lease_owner='other' WHERE tenant_id=$1 AND kind='schedule'", c.tenant)
	})
	defer c.setHook(nil)
	runTurn(t, w)
	if err := c.hookErr(); err != nil {
		t.Fatal(err)
	}
	if q := c.queuedItem(t, "kind=$2", "schedule"); c.requests() != 2 || q.offset != 1 || q.owner != "other" {
		t.Fatalf("%d requests, item %+v; want 2 requests, offset 1 and the other owner", c.requests(), q)
	}
}

// TestProcessLaunchCalloutFaults: a flow a process launches runs in the save
// unit, where a callout faults CALLOUT_NOT_AVAILABLE_HERE and sends nothing.
func TestProcessLaunchCalloutFaults(t *testing.T) {
	c := newFlowCalloutFixture(t)
	seedAction(t, c.readFixture, "Echo1", echoFlow(1, ""), true)
	meta := func(name, kind, val string) string {
		return "<processMetadataValues><name>" + name + "</name><value><" + kind + ">" + val + "</" + kind + "></value></processMetadataValues>"
	}
	variable := func(name string) string {
		return "<variables><name>" + name + "</name><dataType>SObject</dataType><objectType>Account</objectType><isInput>true</isInput></variables>"
	}
	activateWriteFlow(t, c.readFixture, "LaunchEcho", "<Flow><label>Launch echo</label><processType>Workflow</processType>"+
		meta("ObjectType", "stringValue", "Account")+meta("TriggerType", "stringValue", "onCreateOnly")+
		meta("ObjectVariable", "elementReference", "current")+meta("OldObjectVariable", "elementReference", "prior")+variable("current")+variable("prior")+
		"<startElementReference>Step</startElementReference><actionCalls><name>Step</name><actionType>flow</actionType><actionName>Echo1</actionName>"+
		"<inputParameters><name>id</name><value><elementReference>current.Name</elementReference></value></inputParameters></actionCalls></Flow>")
	code, body := c.do("POST", "sobjects/Account", `{"Name":"q-process"}`, false)
	text := fmt.Sprint(body)
	reported := strings.Contains(text, "CALLOUT_NOT_AVAILABLE_HERE") || strings.Contains(text, records.ErrCalloutNotAvailableHere.Error())
	logged := scopedCount(t, c.s.pool, c.tenant, "SELECT count(*) FROM sc_flow.interview_failures WHERE tenant_id=$1 AND code=$2", c.tenant, "CALLOUT_NOT_AVAILABLE_HERE")
	if c.requests() != 0 || !reported && logged == 0 {
		t.Fatalf("%d %v, %d failures logged, %d requests", code, body, logged, c.requests())
	}
}
