package run

import (
	"context"
	"fmt"
	"testing"
	"time"

	"salescompel/internal/records"
)

// TestRunScheduledInterview: an interview of a scheduled callout graph, run
// on a segment driver's handle as the schedule worker runs one, starts from
// the stored record, whose Name goes into the call; one of a flow without an
// object starts with no record (Plan 105 Task 28).
func TestRunScheduledInterview(t *testing.T) {
	f := newCalloutFixture(t)
	src := func(object, id string) string {
		return "<Flow><processType>AutoLaunchedFlow</processType><start>" + object +
			"<triggerType>Scheduled</triggerType><schedule><frequency>Daily</frequency><startDate>2030-01-01</startDate><startTime>00:00:00.000Z</startTime></schedule>" +
			"<connector><targetReference>Call</targetReference></connector></start>" + svcAction("Pets.getPet", svcIn("id", id)) + "</Flow>"
	}
	var account string
	f.inSegment(t, func(ctx context.Context, tx *records.Tx, _ *records.Automation) error {
		var err error
		account, err = tx.Create(ctx, "Account", map[string]any{"Name": "ok"})
		return err
	})
	interview := func(g string, stored bool) {
		t.Helper()
		graph := f.compile(t, g)
		f.inSegment(t, func(ctx context.Context, tx *records.Tx, a *records.Automation) error {
			var rec map[string]any
			if stored {
				var err error
				if rec, err = a.StoredRecord(ctx, "Account", account); err != nil {
					return err
				}
			}
			res, err := RunScheduledInterview(ctx, tx, graph, Origin{}, rec, nil, time.Now())
			if err == nil && !res.OK {
				err = fmt.Errorf("the interview failed: %+v", res)
			}
			return err
		})
	}

	interview(src("<object>Account</object>", apexRef("$Record.Name")), true)
	if got := f.requests(); len(got) != 1 || got[0].path != "/pets/ok" {
		t.Fatalf("with a record: %+v", got)
	}
	interview(src("", apexText("ok")), false)
	if got := f.requests(); len(got) != 2 || got[1].path != "/pets/ok" {
		t.Fatalf("without an object: %+v", got)
	}
}
