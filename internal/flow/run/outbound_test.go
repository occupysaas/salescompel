package run

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/records"
	"salescompel/internal/workflow"
)

// storeMessages stores the messages Sent and Off of Account, which passed
// their check. Only Sent is on.
func storeMessages(t *testing.T, db pgx.Tx, user string) {
	t.Helper()
	file := ""
	for _, name := range []string{"Sent", "Off"} {
		file += "<outboundMessages><fullName>" + name + "</fullName><apiVersion>65.0</apiVersion><endpointUrl>https://example.com/hook</endpointUrl><fields>Name</fields>" +
			"<includeSessionId>false</includeSessionId><integrationUser>sender@example.com</integrationUser><name>" + name + "</name><protected>false</protected></outboundMessages>"
	}
	set, err := workflow.Parse("Account", []byte("<Workflow>"+file+"</Workflow>"))
	check(t, err)
	check(t, workflow.Merge(t.Context(), db, set, user))
	_, err = db.Exec(t.Context(), "UPDATE sc_flow.outbound_messages SET runs=true,sending=(name='Sent') WHERE tenant_id=current_setting('salescompel.tenant_id')")
	check(t, err)
}

// sendStep is the action Step, which sends the message named name.
func sendStep(name, next, fault string) string {
	return "<actionCalls><name>Step</name><actionName>" + name + "</actionName><actionType>outboundMessage</actionType>" +
		apexNext("connector", next) + apexNext("faultConnector", fault) + svcIn("SObjectRowId", apexRef("$Record.Id")) + "</actionCalls>"
}

// copyStep is the element Step, which creates a copy of the record, then Send.
const copyStep = "<recordCreates><name>Step</name><connector><targetReference>Send</targetReference></connector><inputReference>$Record</inputReference></recordCreates>"

// messageProbe is afterProbe with the messages of storeMessages.
func messageProbe(t *testing.T) *recordFixture {
	t.Helper()
	f := afterProbe(t)
	storeMessages(t, f.db, f.p.User)
	reloadBefore(t, f)
	return f
}

// queuedFor lists the records that have a queued delivery, sorted.
func queuedFor(t *testing.T, f *recordFixture) []string {
	t.Helper()
	rows, err := f.db.Query(t.Context(), "SELECT record_id FROM sc_flow.outbound_deliveries WHERE tenant_id=$1", f.p.Tenant)
	check(t, err)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	check(t, err)
	slices.Sort(ids)
	return ids
}

func TestAfterSaveQueuesMessages(t *testing.T) {
	f := messageProbe(t)
	installAfter(t, f, "Sends", "Account", "Create", "", "", sendStep("Account.Sent", "Next", "")+createTask("Next", "after", ""))
	ctx, a := f.tx.Automation(t.Context())
	rows := make([]records.BatchRow, 3)
	for i, name := range []string{"a", "b", "c"} {
		rows[i].Data = map[string]any{"Name": name}
	}
	results, err := a.SaveBatch(ctx, records.ModeSystem, "Account", rows)
	check(t, err)
	var want []string
	for _, r := range results {
		check(t, r.Err)
		want = append(want, r.ID)
	}
	slices.Sort(want)
	if got := queuedFor(t, f); len(got) != 3 || !slices.Equal(got, want) {
		t.Fatalf("queued for %v, want %v", got, want)
	}
	wantTasks(t, f, "after", "after", "after")
}

// A Create Records element that copies $Record leaves the copy's id there. The
// message still goes out for the record that started the flow.
func TestAfterSaveMessageAfterCopy(t *testing.T) {
	f := messageProbe(t)
	installAfter(t, f, "Sends", "Account", "Update", "", "", copyStep+strings.Replace(sendStep("Sent", "", ""), "<name>Step<", "<name>Send<", 1))
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "a"})
	check(t, err)
	check(t, f.tx.Update(t.Context(), "Account", id, map[string]any{"Name": "b"}))
	var copies int
	check(t, f.db.QueryRow(t.Context(), "SELECT count(*) FROM accounts WHERE tenant_id=$1 AND name='b'", f.p.Tenant).Scan(&copies))
	if got := queuedFor(t, f); copies != 2 || !slices.Equal(got, []string{id}) {
		t.Fatalf("%d records, queued for %v, want %v", copies, got, id)
	}
}

// A message that is off queues nothing, and the flow goes on.
func TestAfterSaveMessageOff(t *testing.T) {
	f := messageProbe(t)
	installAfter(t, f, "Sends", "Account", "Create", "", "", sendStep("Off", "Next", "")+createTask("Next", "after", ""))
	_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "a"})
	check(t, err)
	if got := queuedFor(t, f); len(got) != 0 {
		t.Fatalf("queued for %v", got)
	}
	wantTasks(t, f, "after")
}

// A message that is gone when the flow runs is a fault of its action.
func TestAfterSaveMessageMissing(t *testing.T) {
	f := messageProbe(t)
	caught := `<recordCreates><name>Caught</name><inputAssignments><field>Subject</field><value><elementReference>$Flow.FaultMessage</elementReference></value></inputAssignments><object>Task</object></recordCreates>`
	installAfter(t, f, "Caught", "Account", "Create", "", "", sendStep("Sent", "", "Caught")+caught)
	installAfter(t, f, "Open", "Account", "Update", "", "", sendStep("Sent", "", ""))
	_, err := f.db.Exec(t.Context(), "DELETE FROM sc_setup.workflow_actions WHERE tenant_id=$1 AND name='Sent'", f.p.Tenant)
	check(t, err)
	const refused = "The outbound message Account.Sent doesn't exist or can't be sent."
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "a"})
	check(t, err)
	wantTasks(t, f, refused)
	// Without a fault connector the save fails.
	err = f.tx.Update(t.Context(), "Account", id, map[string]any{"Name": "b"})
	var api *records.APIError
	if !errors.As(err, &api) || api.Code != "CANNOT_EXECUTE_FLOW_TRIGGER" || !strings.Contains(api.Message, refused) {
		t.Fatal(err)
	}
	if got := queuedFor(t, f); len(got) != 0 {
		t.Fatalf("queued for %v", got)
	}
}

// The active flow is compiled against the catalog when a save starts it. A
// message that the catalog no longer lists therefore fails the save, and the
// element's fault connector isn't taken (D98-14).
func TestAfterSaveMessageNotListed(t *testing.T) {
	for what, change := range map[string]string{
		"can't be sent": "UPDATE sc_flow.outbound_messages SET runs=false WHERE tenant_id=$1 AND name='Sent'",
		"not checked":   "UPDATE sc_flow.outbound_messages SET runs=NULL WHERE tenant_id=$1 AND name='Sent'",
		"no row":        "DELETE FROM sc_flow.outbound_messages WHERE tenant_id=$1 AND name='Sent'",
	} {
		t.Run(what, func(t *testing.T) {
			f := messageProbe(t)
			installAfter(t, f, "Sends", "Account", "Create", "", "", sendStep("Sent", "", "Caught")+createTask("Caught", "caught", ""))
			_, err := f.db.Exec(t.Context(), change, f.p.Tenant)
			check(t, err)
			reloadBefore(t, f)
			_, err = f.tx.Create(t.Context(), "Account", map[string]any{"Name": "a"})
			var api *records.APIError
			if !errors.As(err, &api) || api.Code != "CANNOT_EXECUTE_FLOW_TRIGGER" || !strings.Contains(api.Message, "The outbound message Sent doesn't exist on Account or can't be sent") {
				t.Fatal(err)
			}
			wantTasks(t, f)
			if got := queuedFor(t, f); len(got) != 0 {
				t.Fatalf("queued for %v", got)
			}
		})
	}
}

// On a path, a callout may follow a message that is off. After one that is on
// the callout is refused, because the queued delivery is not committed yet.
func TestCalloutAfterMessage(t *testing.T) {
	f := newCalloutFixture(t)
	check(t, pgx.BeginFunc(f.ctx, f.pool, func(db pgx.Tx) error {
		if _, err := db.Exec(f.ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", f.p.Tenant); err != nil {
			return err
		}
		storeMessages(t, db, f.p.User)
		return nil
	}))
	f.snap.OutboundMessages = map[string]map[string]string{"account": {"sent": "Sent", "off": "Off"}}
	var account string
	f.inSegment(t, func(ctx context.Context, tx *records.Tx, _ *records.Automation) (err error) {
		account, err = tx.Create(ctx, "Account", map[string]any{"Name": "ok"})
		return err
	})
	failed := errors.New("the interview failed")
	for _, tc := range []struct {
		message  string
		ok       bool
		requests int
	}{{"Off", true, 1}, {"Sent", false, 1}} {
		graph := f.compile(t, "<Flow><processType>AutoLaunchedFlow</processType><start><object>Account</object><triggerType>RecordAfterSave</triggerType><recordTriggerType>Create</recordTriggerType>"+
			"<scheduledPaths><connector><targetReference>Step</targetReference></connector><pathType>AsyncAfterCommit</pathType></scheduledPaths></start>"+
			sendStep(tc.message, "Call", "")+svcAction("Pets.getPet", svcIn("id", apexRef("$Record.Name")))+"</Flow>")
		err := f.segment(f.ctx, func(ctx context.Context, tx *records.Tx, a *records.Automation) error {
			rec, err := a.StoredRecord(ctx, "Account", account)
			if err != nil {
				return err
			}
			res, err := RunScheduledInterview(ctx, tx, graph.Trigger.Paths[0].Graph, Origin{RecordIDs: []string{account}}, rec, nil, time.Now())
			if err == nil && !res.OK {
				err = failed
				if e := res.Errors[0]; e.Element != "Call" || !strings.Contains(e.Message, records.ErrCalloutUncommittedWork.Error()) {
					t.Errorf("%s: %+v", tc.message, res.Errors)
				}
			}
			return err
		})
		if tc.ok && err != nil || !tc.ok && !errors.Is(err, failed) {
			t.Fatalf("%s: %v", tc.message, err)
		}
		if got := f.requests(); len(got) != tc.requests {
			t.Fatalf("%s: the listener saw %+v", tc.message, got)
		}
		var queued int
		check(t, f.pool.QueryRow(f.ctx, "SELECT count(*) FROM sc_flow.outbound_deliveries WHERE tenant_id=$1", f.p.Tenant).Scan(&queued))
		if queued != 0 {
			t.Fatalf("%s: %d deliveries", tc.message, queued)
		}
	}
}
