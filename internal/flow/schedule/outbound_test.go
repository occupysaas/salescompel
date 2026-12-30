package schedule

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

const sendStep = "<actionCalls><name>Step</name><actionName>Account.Sent</actionName><actionType>outboundMessage</actionType></actionCalls>"

// storeMessage stores the message Sent of Account, checked and on.
func (f *fixture) storeMessage() {
	f.t.Helper()
	ctx := f.t.Context()
	set, err := workflow.Parse("Account", []byte("<Workflow><outboundMessages><fullName>Sent</fullName><apiVersion>65.0</apiVersion><endpointUrl>https://example.com/hook</endpointUrl><fields>Name</fields>"+
		"<includeSessionId>false</includeSessionId><integrationUser>sender@example.com</integrationUser><name>Sent</name><protected>false</protected></outboundMessages></Workflow>"))
	must(f.t, err)
	must(f.t, pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", f.tenant); err != nil {
			return err
		}
		if err := workflow.Merge(ctx, tx, set, f.user); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE sc_flow.outbound_messages SET sending=true,runs=true WHERE tenant_id=$1", f.tenant)
		return err
	}))
}

func (f *fixture) deliveries(record string, want int) {
	f.t.Helper()
	var n int
	must(f.t, f.pool.QueryRow(f.t.Context(), "SELECT count(*) FROM sc_flow.outbound_deliveries WHERE tenant_id=$1 AND record_id=$2", f.tenant, record).Scan(&n))
	if n != want {
		f.t.Fatalf("%d deliveries, want %d", n, want)
	}
}

// A path queues its message when it runs, not in the save that schedules it.
func TestPathQueuesMessage(t *testing.T) {
	for name, path := range map[string]string{"scheduled": timed, "asynchronous": "<pathType>AsyncAfterCommit</pathType>"} {
		t.Run(name, func(t *testing.T) {
			f := probe(t, path, taskStep)
			f.storeMessage()
			f.activate(path, sendStep)
			id := f.seed("one")
			f.count("pending", 1)
			f.deliveries(id, 0)
			f.turn(true)
			f.deliveries(id, 1)
			f.count("", 0)
			// The deploy that deletes an object takes its messages. A path that
			// still waits then sends nothing: its flow no longer compiles, so the
			// item fails and waits for its next attempt.
			id = f.seed("two")
			must(t, metadata.OwnerTx(t.Context(), f.pool, f.tenant, func(tx pgx.Tx) error {
				_, err := metadata.ClearWorkflowTx(t.Context(), tx, f.tenant, "Account")
				return err
			}))
			f.turn(true)
			f.deliveries(id, 0)
			f.count("", 1)
			f.checkGroupFault("The outbound message Account.Sent doesn't exist on Account or can't be sent")
		})
	}
}

// A path that copies its record first still sends the message for its record.
func TestPathMessageAfterCopy(t *testing.T) {
	const path = "<pathType>AsyncAfterCommit</pathType>"
	f := probe(t, path, taskStep)
	f.storeMessage()
	f.activate(path, "<recordCreates><name>Step</name><connector><targetReference>Send</targetReference></connector><inputReference>$Record</inputReference></recordCreates>"+
		strings.Replace(sendStep, "<name>Step<", "<name>Send<", 1))
	id := f.seed("one")
	f.turn(true)
	f.deliveries(id, 1)
	var records, queued int
	must(t, f.pool.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM accounts WHERE tenant_id=$1),(SELECT count(*) FROM sc_flow.outbound_deliveries WHERE tenant_id=$1)", f.tenant).Scan(&records, &queued))
	if records != 2 || queued != 1 {
		t.Fatalf("%d records and %d deliveries", records, queued)
	}
}
