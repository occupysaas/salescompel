package run

// Tests of an External Service action's budget and of where it may call
// out (Plan 105, Task 24; D105-17). Database and a TLS listener on 127.0.0.1
// (extsvc_fixture_test.go).

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/callout"
	"salescompel/internal/records"
)

const childParent = "<Flow><processType>AutoLaunchedFlow</processType><start><connector><targetReference>Call_Child</targetReference></connector></start>" +
	"<subflows><name>Call_Child</name><flowName>Svc_Child</flowName></subflows></Flow>"

// TestCalloutBudgetSharedWithSubflow: a subflow's callout counts against the
// interview's budget, here already at its 100 callouts.
func TestCalloutBudgetSharedWithSubflow(t *testing.T) {
	f := newCalloutFixture(t)
	f.store(t, "Svc_Child", faultFlow("Pets.getPet", "ok", ""))
	parent := f.compile(t, childParent)
	b := callout.NewBudget()
	spend(t, b, 100, time.Second, 0)
	if b.Count() != 100 {
		t.Fatalf("budget count %d, want 100", b.Count())
	}
	loads, _ := f.src.state()
	reloads := f.reloadCount()
	r := f.run(t, parent, input{}, b)
	if !hasCode(r, "CALLOUT_FAILED") || !strings.Contains(r.Errors[0].Message, "callout limit reached") {
		t.Fatalf("101st callout: %+v", r)
	}
	// The count is checked before the segment ends: no credential read, no reload.
	if now, _ := f.src.state(); now != loads || f.reloadCount() != reloads {
		t.Fatalf("101st callout: %d credential reads, %d reloads; want none", now-loads, f.reloadCount()-reloads)
	}
	if n := len(f.requests()); n != 0 {
		t.Fatalf("the listener saw %d requests", n)
	}
	// With a budget of its own the same subflow calls out.
	if r = f.run(t, parent, input{}, nil); !r.OK || len(f.requests()) != 1 {
		t.Fatalf("fresh budget: %+v, %d requests", r, len(f.requests()))
	}
}

// TestCalloutTimeoutShrinksToBudget: the callout's timeout is what is left of
// the budget's 120 s when that is less than 120 s.
func TestCalloutTimeoutShrinksToBudget(t *testing.T) {
	f := newCalloutFixture(t)
	b := callout.NewBudget()
	spend(t, b, 1, 100*time.Second, 1000*time.Second)
	limit := b.Left(callout.DefaultLimits())
	if limit != 20*time.Second {
		t.Fatalf("budget left %v, want 20s", limit)
	}
	r := f.run(t, f.compile(t, faultFlow("Pets.getPet", "ok", "")), input{}, b)
	if !r.OK {
		t.Fatalf("%+v", r)
	}
	// The credential is read within the callout's deadline (Runtime.Do).
	loads, left := f.src.state()
	if loads != 1 || left <= 0 || left > limit {
		t.Fatalf("credential read %d times with %v left of its deadline, want once with at most %v", loads, left, limit)
	}
}

// TestSpentBudgetFaultsBeforeCallout: with less than the shortest timeout
// left, the action faults with the limit error before the segment ends:
// no request, no credential read, no reload.
func TestSpentBudgetFaultsBeforeCallout(t *testing.T) {
	f := newCalloutFixture(t)
	for _, tc := range []struct {
		name string
		left time.Duration
	}{{"spent", 0}, {"half a millisecond", 500 * time.Microsecond}} {
		t.Run(tc.name, func(t *testing.T) {
			b := callout.NewBudget()
			spend(t, b, 1, 120*time.Second-tc.left, 1000*time.Second)
			if got := b.Left(callout.DefaultLimits()); got != tc.left {
				t.Fatalf("budget left %v, want %v", got, tc.left)
			}
			loads, _ := f.src.state()
			reloads, sent := f.reloadCount(), len(f.requests())
			r := f.run(t, f.compile(t, faultFlow("Pets.getPet", "ok", "")), input{}, b)
			if !hasCode(r, "CALLOUT_FAILED") || !strings.Contains(r.Errors[0].Message, "callout limit reached") {
				t.Fatalf("%+v", r)
			}
			now, _ := f.src.state()
			if now != loads || f.reloadCount() != reloads || len(f.requests()) != sent {
				t.Fatalf("credential reads %d, segment reloads %d, requests %d; want none", now-loads, f.reloadCount()-reloads, len(f.requests())-sent)
			}
		})
	}
}

// afterSaveFlow is a record-triggered flow run after a create of object,
// starting at its element first.
func afterSaveFlow(object, first, body string) string {
	return "<Flow><label>After " + object + "</label><processType>AutoLaunchedFlow</processType><start><object>" + object +
		"</object><triggerType>RecordAfterSave</triggerType><recordTriggerType>Create</recordTriggerType>" +
		apexNext("connector", first) + "</start>" + body + "</Flow>"
}

// TestCalloutAfterWriteFaults: a save unit, a flow outside the driver and a
// segment that has written can't call out; nothing is sent.
func TestCalloutAfterWriteFaults(t *testing.T) {
	f := newCalloutFixture(t)
	f.store(t, "Svc_After_Contact", afterSaveFlow("Contact", "Call", svcAction("Pets.getPet", svcIn("id", apexText("ok")))))
	f.store(t, "Svc_After_Account", afterSaveFlow("Account", "Step", customElement("Step", windowMessage("No accounts here"))))
	f.store(t, "Svc_Child", faultFlow("Pets.getPet", "ok", ""))
	defer func() {
		if n := len(f.requests()); n != 0 {
			t.Errorf("the listener saw %d requests, want none", n)
		}
	}()

	t.Run("after-save flow on the immediate path", func(t *testing.T) {
		var saveErr error
		f.inSegment(t, func(ctx context.Context, tx *records.Tx, _ *records.Automation) error {
			_, saveErr = tx.Create(ctx, "Contact", map[string]any{"LastName": "Callout"})
			return nil
		})
		if saveErr == nil || !strings.Contains(saveErr.Error(), records.ErrCalloutNotAvailableHere.Error()) {
			t.Fatalf("save: %v", saveErr)
		}
	})

	t.Run("callout subflow of a flow outside the driver", func(t *testing.T) {
		rollback := errors.New("roll back")
		ctx := records.WithCallouts(f.ctx, f.rt)
		err := records.WithTenantTx(ctx, f.pool, f.ex, func(db pgx.Tx) error {
			rs, err := Run(ctx, records.Bind(db, f.ex, f.snap), f.compile(t, childParent), Origin{}, []input{{}}, time.Now())
			if err != nil {
				return err
			}
			if len(rs) != 1 || !hasCode(rs[0], "CALLOUT_NOT_AVAILABLE_HERE") {
				t.Errorf("%+v", rs)
			}
			return rollback
		})
		if err != rollback {
			t.Fatal(err)
		}
	})

	createThenCall := func(object, field, fault string) string {
		next := apexNext("connector", "Call")
		if fault != "" {
			next = apexNext("faultConnector", "Call")
		}
		return "<Flow><processType>AutoLaunchedFlow</processType><start><connector><targetReference>Make</targetReference></connector></start>" +
			"<recordCreates><name>Make</name>" + next + "<inputAssignments><field>" + field + "</field><value>" + apexText("Callout") +
			"</value></inputAssignments><object>" + object + "</object></recordCreates>" +
			svcAction("Pets.getPet", svcIn("id", apexText("ok"))) + "</Flow>"
	}
	t.Run("in the driver after a write", func(t *testing.T) {
		r := f.run(t, f.compile(t, createThenCall("Task", "Subject", "")), input{}, nil)
		if !hasCode(r, "CALLOUT_UNCOMMITTED_WORK") || r.Errors[0].Element != "Call" {
			t.Fatalf("%+v", r)
		}
	})
	// The failed create's rows were rolled back to a savepoint, but the
	// transaction has written: the callout is refused (fail closed).
	t.Run("in the driver after a caught failed write", func(t *testing.T) {
		r := f.run(t, f.compile(t, createThenCall("Account", "Name", "fault")), input{}, nil)
		if !hasCode(r, "CALLOUT_UNCOMMITTED_WORK") || r.Errors[0].Element != "Call" {
			t.Fatalf("%+v", r)
		}
	})
}
