package platform

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"salescompel/internal/flow/runlog"
	"salescompel/internal/mail"
	"salescompel/internal/records"
)

// holdVersionLock takes the lock that queueing an error email for version
// needs, on a connection of its own, until the test ends.
func (f errorMailFixture) holdVersionLock(version string) {
	f.t.Helper()
	ctx := context.Background()
	tx, err := f.s.pool.Begin(ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() {
		if err := tx.Rollback(ctx); err != nil {
			f.t.Error(err)
		}
	})
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1::text||' '||$2::text,71))", f.tenant, version); err != nil {
		f.t.Fatal(err)
	}
}

// failOutbox makes every insert of the tenant into the outbox fail.
func (f errorMailFixture) failOutbox(string) {
	f.t.Helper()
	ctx := context.Background()
	name := fmt.Sprintf("fail_outbox_%d", time.Now().UnixNano())
	// Leftovers would fail the runtime's privilege check in other packages.
	undo := func(sql string) {
		f.t.Cleanup(func() {
			if _, err := f.s.pool.Exec(ctx, sql); err != nil {
				f.t.Errorf("%s: %v", sql, err)
			}
		})
	}
	f.exec("CREATE FUNCTION public." + name + "() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected for admin@example.com'; END $$")
	undo("DROP FUNCTION public." + name)
	f.exec("REVOKE EXECUTE ON FUNCTION public." + name + " FROM PUBLIC")
	f.exec(fmt.Sprintf("CREATE TRIGGER %s BEFORE INSERT ON sc_flow.email_outbox FOR EACH ROW WHEN (NEW.tenant_id='%s') EXECUTE FUNCTION public.%s()", name, f.tenant, name))
	undo("DROP TRIGGER " + name + " ON sc_flow.email_outbox")
}

var errorMailProblems = map[string]func(errorMailFixture, string){
	"lock held":      errorMailFixture.holdVersionLock,
	"queueing fails": errorMailFixture.failOutbox,
}

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var out bytes.Buffer
	old := log.Writer()
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(old) })
	return &out
}

func TestFlowErrorEmailProblemKeepsLog(t *testing.T) {
	for name, cause := range errorMailProblems {
		t.Run(name, func(t *testing.T) {
			f := newErrorMailFixture(t)
			cause(f, f.version)
			out := captureLog(t)
			f.flush(f.failure(time.Now()), f.failure(time.Now()))
			if s := f.statuses(); s["none"] != 2 || len(s) != 1 || len(f.errorMails()) != 0 {
				t.Fatal(s, f.errorMails())
			}
			if line := out.String(); !strings.Contains(line, f.version) || strings.Contains(line, "@") || strings.Contains(line, "Last name") || strings.Contains(line, "injected") {
				t.Fatalf("log line %q", line)
			}
		})
	}
}

// One version's problem leaves the other versions' emails alone.
func TestFlowErrorEmailProblemIsPerVersion(t *testing.T) {
	f := newErrorMailFixture(t)
	d, vs := deployFlowVersions(t, f.readFixture, "Y", "one")
	f.holdVersionLock(f.version)
	y := f.failure(time.Now())
	y.DefinitionID, y.VersionID, y.FlowName = d, vs[0], "Y"
	f.flush(f.failure(time.Now()), y)
	if s := f.statuses(); s["none"] != 1 || s["queued"] != 1 {
		t.Fatal(s)
	}
	if got := f.errorMails(); len(got) != 1 || got[0].Subject != "Error in flow Y" {
		t.Fatal(got)
	}
}

func TestFlowErrorEmailCappedSkipsLock(t *testing.T) {
	f := newErrorMailFixture(t)
	now := time.Now()
	for range 10 {
		f.flush(f.failure(now))
	}
	f.holdVersionLock(f.version)
	f.flush(f.failure(now))
	if s := f.statuses(); s["queued"] != 10 || s["capped"] != 1 {
		t.Fatal(s)
	}
}

// The bound on the lock wait must not outlive the wait.
func TestFlowErrorEmailLockTimeoutRestored(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held %v", held), func(t *testing.T) {
			f := newErrorMailFixture(t)
			if held {
				f.holdVersionLock(f.version)
			}
			ctx := t.Context()
			tx, err := f.s.pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true),set_config('lock_timeout','70s',true)", f.tenant); err != nil {
				t.Fatal(err)
			}
			if err := runlog.Record(ctx, tx, f.tenant, []records.FlowFailure{f.failure(time.Now())}, f.s.errorMail()); err != nil {
				t.Fatal(err)
			}
			var got string
			if err := tx.QueryRow(ctx, "SELECT current_setting('lock_timeout')").Scan(&got); err != nil || got != "70s" {
				t.Fatal(got, err)
			}
		})
	}
}

// A flow that can't start still finishes its item when its email can't be queued.
func TestFlowErrorEmailProblemInScheduler(t *testing.T) {
	for name, cause := range errorMailProblems {
		for _, path := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, path %v", name, path), func(t *testing.T) {
				f := newErrorMailFixture(t)
				now := time.Now().UTC().Truncate(time.Second)
				f.exec("UPDATE sc_catalog.settings SET time_zone_sid_key='UTC' WHERE tenant_id=$1", f.tenant)
				start := fmt.Sprintf("<triggerType>Scheduled</triggerType><schedule><frequency>Daily</frequency><startDate>%s</startDate><startTime>%sZ</startTime></schedule><connector><targetReference>Step</targetReference></connector>", now.Format(time.DateOnly), now.Format(time.TimeOnly))
				if path {
					start = "<object>Opportunity</object><triggerType>RecordAfterSave</triggerType><recordTriggerType>Create</recordTriggerType><scheduledPaths><name>Later</name><timeSource>RecordTriggerEvent</timeSource><offsetNumber>1</offsetNumber><offsetUnit>Hours</offsetUnit><connector><targetReference>Step</targetReference></connector></scheduledPaths>"
				}
				seedAction(t, f.readFixture, "Clock", strings.Replace(actionXML, "<start/>", "<start>"+start+"</start>"+missingContact, 1), true)
				if path {
					f.created("Opportunity", f.oppBody("later"))
					now = now.Add(2 * time.Hour)
				}
				f.exec("UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1", f.tenant)
				f.recipients("ops@example.com")
				s, err := OpenSchedulerWorker(t.Context(), os.Getenv("TEST_RECORDS_URL"), os.Getenv("TEST_IDENTITY_URL"), 1)
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				m, err := mail.NewSMTP(f.sink.URL(), "", "relay@example.com")
				if err != nil {
					t.Fatal(err)
				}
				s.SetMailer(m)
				var version string
				f.sqlScan(&version, "SELECT v.id FROM sc_catalog.flow_versions v JOIN sc_catalog.flow_definitions d ON (d.tenant_id,d.id)=(v.tenant_id,v.definition_id) WHERE d.tenant_id=$1 AND d.api_name='Clock'", f.tenant)
				cause(f, version)
				w := s.schedulerWorker(0)
				w.Now = func() time.Time { return now }
				w.TenantScope = f.tenant
				ctx, cancel := context.WithTimeout(t.Context(), time.Minute) // hang guard
				defer cancel()
				if did, err := w.RunOnce(ctx); err != nil || !did {
					t.Fatal(did, err)
				}
				if got := f.statuses(); got["none"] != 1 || len(got) != 1 || len(f.errorMails()) != 0 {
					t.Fatal(got)
				}
				// Moved on by finishSchedule or failItem, not released after an error.
				var moved bool
				f.sqlScan(&moved, "SELECT count(*)=1 AND bool_and(state='pending' AND lease_owner IS NULL AND reclaims=0 AND due_at>$2 AND last_error LIKE '%available%') FROM sc_flow.scheduled_items WHERE tenant_id=$1", f.tenant, now)
				if !moved {
					t.Fatal("the item's own state change didn't commit")
				}
			})
		}
	}
}
