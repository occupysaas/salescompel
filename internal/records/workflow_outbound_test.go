package records

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/workflow"
)

func messageXML(name, field string) string {
	return "<outboundMessages><fullName>" + name + "</fullName><apiVersion>65.0</apiVersion><endpointUrl>https://example.com/hook</endpointUrl><fields>" + field +
		"</fields><includeSessionId>false</includeSessionId><integrationUser>sender@example.com</integrationUser><name>" + name + "</name><protected>false</protected></outboundMessages>"
}

func messageRef(name string) workflow.ActionRef {
	return workflow.ActionRef{Type: "OutboundMessage", Name: name}
}

// installMessages stores messages, each a name and one field, with tasks and
// rules, and turns every message on but "Off".
func installMessages(b *binDB, object string, messages map[string]string, tasks []workflow.Task, rules ...workflow.Rule) {
	b.t.Helper()
	file := ""
	for name, field := range messages {
		file += messageXML(name, field)
	}
	set, err := workflow.Parse(object, []byte("<Workflow>"+file+"</Workflow>"))
	if err != nil {
		b.t.Fatal(err)
	}
	set.Rules, set.Tasks = rules, map[string]workflow.Task{}
	for _, t := range tasks {
		set.Tasks[t.Name] = t
	}
	installWorkflowSet(b, set)
	b.sql("UPDATE sc_flow.outbound_messages SET sending=true WHERE tenant_id=$1 AND name<>'Off'")
}

type delivery struct {
	ID, Message, Record, State string
	Attempts                   int
	Due, Expires, Created      time.Time
}

func (b *binDB) deliveries(record string) []delivery {
	b.t.Helper()
	rows, err := b.pool.Query(b.ctx, `SELECT d.id,m.name,d.record_id,d.state,d.attempts,d.due_at,d.expires_at,d.created_at FROM sc_flow.outbound_deliveries d
 JOIN sc_flow.outbound_messages m ON (m.tenant_id,m.id)=(d.tenant_id,d.message_id) WHERE d.tenant_id=$1 AND ($2='' OR d.record_id=$2) ORDER BY m.name,d.id`, b.p.Tenant, record)
	if err != nil {
		b.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[delivery])
	if err != nil {
		b.t.Fatal(err)
	}
	return out
}

func (b *binDB) wantDeliveries(record string, want int, what string) {
	b.t.Helper()
	if got := b.deliveries(record); len(got) != want {
		b.t.Fatalf("%s: %d deliveries, want %d: %+v", what, len(got), want, got)
	}
}

func sending(name, condition string, refs ...workflow.ActionRef) workflow.Rule {
	return workflow.Rule{Name: name, Trigger: "onAllChanges", Formula: condition, Actions: refs}
}

func TestWorkflowMessagesAreQueued(t *testing.T) {
	b := queueFixture(t)
	// A message named twice in one rule goes out once. One that is off and one
	// with a field that doesn't exist do nothing.
	first := sending("First", `Name = "yes"`, messageRef("Sent"), messageRef("Off"), messageRef("Broken"), messageRef("Sent"), messageRef("Other"))
	installMessages(b, "Account", map[string]string{"Sent": "Name", "Other": "Id", "Off": "Name", "Broken": "Gone__c"}, nil, first, sending("Second", `Name = "yes"`, messageRef("Sent")))
	id := b.create("Account", map[string]any{"Name": "yes"})
	got := b.deliveries(id)
	if len(got) != 3 || got[0].Message != "Other" || got[1].Message != "Sent" || got[2].Message != "Sent" || got[1].ID == got[2].ID {
		t.Fatalf("got %+v", got)
	}
	for _, d := range got {
		if d.Record != id || d.State != "pending" || d.Attempts != 0 || !d.Due.Equal(queueNow) || !d.Created.Equal(queueNow) || !d.Expires.Equal(queueNow.Add(24*time.Hour)) {
			t.Errorf("got %+v", d)
		}
	}
	b.update("Account", id, map[string]any{"Phone": "1"})
	b.wantDeliveries(id, 6, "after an update")
	b.wantDeliveries(b.create("Account", map[string]any{"Name": "no"}), 0, "no rule fired")
	loaded := b.mustCreateAs(b.loader(), "Account", map[string]any{"Name": "yes"})
	b.wantDeliveries(loaded, 0, "a data load")
}

func TestHeldMessageQueuesNothing(t *testing.T) {
	b := queueFixture(t)
	rule := sending("R", `Name = "yes"`, messageRef("Off"), workflow.ActionRef{Type: "Task", Name: "Call"})
	installMessages(b, "Account", map[string]string{"Off": "Name"}, []workflow.Task{ownerTask("Call")}, rule)
	id := b.create("Account", map[string]any{"Name": "yes"})
	b.wantDeliveries(id, 0, "the switch is off")
	if tasks, _ := b.doneAndQueued(id); tasks != 1 {
		t.Error("the rule did not run")
	}
	// The switch is read in the save: no new catalog is needed.
	b.sql("UPDATE sc_flow.outbound_messages SET sending=true WHERE tenant_id=$1")
	b.update("Account", id, map[string]any{"Phone": "1"})
	b.wantDeliveries(id, 1, "the switch is on")
}

// A save that fails after it queued takes its delivery back, and the others in
// its batch keep theirs. More records than statements are allowed pass.
func TestRefusedSaveQueuesNoMessage(t *testing.T) {
	b := queueFixture(t)
	missing := ownerTask("Missing")
	missing.AssignedToType, missing.AssignedTo = "user", "nobody@example.invalid"
	installMessages(b, "Account", map[string]string{"Sent": "Name"}, []workflow.Task{missing},
		sending("First", "TRUE", messageRef("Sent")), sending("Refuses", `Name = "bad"`, workflow.ActionRef{Type: "Task", Name: "Missing"}))
	rows := make([]BatchRow, 200)
	for i := range rows {
		rows[i].Data = map[string]any{"Name": fmt.Sprint("good ", i)}
	}
	rows[7].Data["Name"] = "bad"
	undone := errors.New("all or none")
	for _, partial := range []bool{false, true} {
		err := b.attempt(func(db database) error {
			ctx, a := (&Tx{db: db.(pgx.Tx), principal: b.p, catalog: *b.p.Catalog}).Automation(BeginUnit(b.ctx))
			results, err := a.SaveBatch(ctx, ModeSystem, "Account", rows)
			if err != nil {
				return err
			}
			for i, r := range results {
				if (r.Err != nil) != (i == 7) {
					t.Fatalf("row %d: %v", i, r.Err)
				}
			}
			if !partial {
				return undone
			}
			return nil
		})
		want := 0
		if partial {
			want = 199
		}
		if partial && err != nil || !partial && !errors.Is(err, undone) {
			t.Fatal(err)
		}
		b.wantDeliveries("", want, fmt.Sprint("partial ", partial))
	}
}

// A record that the save's own automation deletes, here that of the rule's
// task, still sends its message: the receiver gets the id of the record.
func TestMessageOfADeletedRecordIsQueued(t *testing.T) {
	b := queueFixture(t)
	t.Cleanup(resetSlotsForTest)
	RegisterSlot(StageAfterTriggers, "Task", func(ctx context.Context, a *Automation, row SlotRow) error {
		if row.Op() != "create" {
			return nil
		}
		return a.Delete(ctx, ModeSystem, "Account", row.New("WhatId").(string))
	})
	installMessages(b, "Account", map[string]string{"Sent": "Name"}, []workflow.Task{ownerTask("Call")},
		sending("R", "TRUE", workflow.ActionRef{Type: "Task", Name: "Call"}, messageRef("Sent")))
	id := b.create("Account", map[string]any{"Name": "yes"})
	if n := b.count("SELECT count(*) FROM "+b.object("Account").TableSQL()+" WHERE tenant_id=$1 AND id=$2", id); n != 0 {
		t.Fatal("the account is still there")
	}
	if tasks, _ := b.doneAndQueued(id); tasks != 0 {
		t.Errorf("%d tasks are left", tasks)
	}
	b.wantDeliveries(id, 1, "the record is gone")
}

func TestTimedMessageIsQueuedWhenDue(t *testing.T) {
	b := queueFixture(t)
	later := after("", 0, "Hours")
	later.Actions = []workflow.ActionRef{messageRef("Sent")}
	rule := timed("Later", "onCreateOnly", later)
	installMessages(b, "Account", map[string]string{"Sent": "Name"}, nil, rule)
	id := b.create("Account", map[string]any{"Name": "yes"})
	b.wantDeliveries(id, 0, "before the time")
	ctx := BeginUnit(b.ctx)
	if err := b.attempt(func(db database) error {
		return runQueuedTrigger(ctx, &Tx{db: db.(pgx.Tx), principal: b.p, catalog: *b.p.Catalog}, id, "Later")
	}); err != nil {
		t.Fatal(err)
	}
	if got := b.deliveries(id); len(got) != 1 || !got[0].Due.Equal(queueNow) {
		t.Fatalf("got %+v", got)
	}
	// The item saved nothing else, so the delivery itself marks the unit.
	if !unit(ctx).written {
		t.Error("the unit doesn't know that it wrote")
	}
}

// An approval process's own message is not sent (G98-01). A rule that its field
// update fires does send.
func TestApprovalActionQueuesNoMessage(t *testing.T) {
	b := queueFixture(t)
	mark := literal("mark", "Phone", "9")
	mark.Reevaluate = true
	installMessages(b, "Account", map[string]string{"Sent": "Name", "Fired": "Name"}, nil, sending("R", `Phone = "9"`, messageRef("Fired")))
	installUpdates(b, "Account", []workflow.FieldUpdate{mark})
	id := b.create("Account", map[string]any{"Name": "yes"})
	object, err := b.p.Catalog.Object("Account")
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		refs []workflow.ActionRef
		want int
	}{{[]workflow.ActionRef{messageRef("Sent")}, 0}, {[]workflow.ActionRef{messageRef("Sent"), {Type: "FieldUpdate", Name: "mark"}}, 1}} {
		if err := b.attempt(func(db database) error {
			tx := &Tx{db: db.(pgx.Tx), principal: b.p, catalog: *b.p.Catalog}
			run := approvalRun{t: tx, caller: b.p, object: object, target: id, now: queueNow}
			return run.actions(UnitContext(b.ctx, tx.db), step.refs)
		}); err != nil {
			t.Fatal(err)
		}
		got := b.deliveries(id)
		if len(got) != step.want || step.want == 1 && got[0].Message != "Fired" {
			t.Fatalf("after %v: %+v", step.refs, got)
		}
	}
}
