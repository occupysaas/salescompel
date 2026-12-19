package schedule

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/records"
	"salescompel/internal/soql"
)

const fixedStep = "<recordCreates><name>Step</name><inputAssignments><field>Subject</field><value><stringValue>scheduled</stringValue></value></inputAssignments><object>Task</object></recordCreates>"
const accountFilter = "<object>Account</object><filters><field>Name</field><operator>StartsWith</operator><value><stringValue>match</stringValue></value></filters>"

func (f *fixture) schedule(freq string, at time.Time, filters, step string) {
	ctx := f.t.Context()
	f.sql("UPDATE sc_catalog.settings SET time_zone_sid_key='UTC' WHERE tenant_id=$1")
	xml := fmt.Sprintf("<Flow><label>Clock</label><processType>AutoLaunchedFlow</processType><start><triggerType>Scheduled</triggerType><schedule><frequency>%s</frequency><startDate>%s</startDate><startTime>%sZ</startTime></schedule>%s<connector><targetReference>Step</targetReference></connector></start>%s</Flow>", freq, at.Format(time.DateOnly), at.Format(time.TimeOnly), filters, step)
	f.use(func(tx *records.Tx) error {
		_, a := tx.Automation(ctx)
		n, _, err := flow.AddVersion(ctx, a.FlowTx(), "Clock", []byte(xml), f.user)
		if err != nil {
			return err
		}
		report, err := flow.Activate(ctx, a.FlowTx(), "Clock", n)
		if err == nil && !report.Supported {
			return fmt.Errorf("activation: %v", report)
		}
		return err
	})
}
func (f *fixture) pendingSchedule(at time.Time) string {
	f.t.Helper()
	var id string
	var due time.Time
	err := f.pool.QueryRow(f.t.Context(), `SELECT s.id,s.due_at FROM sc_flow.scheduled_items s JOIN sc_catalog.flow_versions v ON (v.tenant_id,v.id,v.definition_id,v.deployed_by)=(s.tenant_id,s.version_id,s.definition_id,s.run_as) JOIN sc_catalog.flow_definitions d ON (d.tenant_id,d.id,d.active_version)=(v.tenant_id,v.definition_id,v.version_number) WHERE s.tenant_id=$1 AND kind='schedule' AND state='pending' AND record_id IS NULL`, f.tenant).Scan(&id, &due)
	must(f.t, err)
	if !due.Equal(at) {
		f.t.Fatal(due, at)
	}
	return id
}
func TestScheduleRowCreatedOnActivation(t *testing.T) {
	f := probe(t, timed, taskStep)
	at := f.now.Add(time.Hour)
	f.schedule("Daily", at, "", fixedStep)
	f.sql("UPDATE sc_catalog.settings SET time_zone_sid_key='America/Los_Angeles' WHERE tenant_id=$1")
	// The XML start is 01:00 local in January.
	at = at.Add(8 * time.Hour)
	f.turn(false)
	id := f.pendingSchedule(at)
	f.turn(false)
	if f.pendingSchedule(at) != id {
		t.Fatal("replaced pending row")
	}
	f.count("", 1)
}
func TestScheduleRunsOverMatchingRecords(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.sql("UPDATE sc_catalog.flow_definitions SET active_version=NULL WHERE tenant_id=$1")
	for range 9 {
		names := make([]string, 50)
		for i := range names {
			names[i] = "match"
		}
		f.seed(names...)
	}
	f.seed("exclude")
	f.schedule("Daily", f.now, accountFilter, taskStep)
	// Observe committed writes at each records transaction boundary.
	var sizes []int
	var before int
	f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, fn func(*records.Tx) error) error {
		err := f.Within(ctx, tenant, user, fn)
		if err != nil {
			return err
		}
		var count int
		f.use(func(tx *records.Tx) error {
			rs, err := tx.Query(ctx, "SELECT Subject FROM Task", soql.Options{})
			count = rs.TotalSize
			return err
		})
		if count != before {
			sizes = append(sizes, count-before)
			before = count
		}
		return nil
	})
	f.turn(true)
	if fmt.Sprint(sizes) != "[200 200 50]" {
		t.Fatalf("committed batch sizes = %v", sizes)
	}
	f.tasks(450, "match")
	f.pendingSchedule(f.now.AddDate(0, 0, 1))
}
func TestScheduleNoObjectRunsOnce(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.schedule("Daily", f.now, "", fixedStep)
	f.turn(true)
	f.turn(false)
	f.tasks(1, "scheduled")
}
func TestScheduleOnceDeletedAfterRun(t *testing.T) {
	f := probe(t, timed, taskStep)
	at := f.now.Add(time.Hour)
	f.schedule("Once", at, "", fixedStep)
	f.turn(false)
	f.pendingSchedule(at)
	f.now = at.Add(time.Minute)
	f.turn(true)
	f.count("", 0)
	f.turn(false)
	f.tasks(1, "scheduled")
	f.schedule("Once", at.Add(-time.Hour), "", fixedStep)
	f.turn(false)
	f.count("", 0)
}
func TestScheduleRowRemovedOnDeactivate(t *testing.T) {
	f := probe(t, timed, taskStep)
	at := f.now.Add(time.Hour)
	f.schedule("Daily", at, "", fixedStep)
	f.turn(false)
	f.pendingSchedule(at)
	f.sql("UPDATE sc_catalog.flow_definitions SET active_version=NULL WHERE tenant_id=$1")
	f.now = at
	f.turn(false)
	f.count("", 0)
}
func TestScheduleNewVersionNewRow(t *testing.T) {
	f := probe(t, timed, taskStep)
	at := f.now.Add(time.Hour)
	f.schedule("Daily", at, "", fixedStep)
	f.turn(false)
	id := f.pendingSchedule(at)
	f.schedule("Weekly", at.Add(time.Hour), "", fixedStep)
	f.now = at
	f.turn(false)
	if id == f.pendingSchedule(at.Add(time.Hour)) {
		t.Fatal("old version row survived")
	}
	f.count("", 1)
}
func TestSchedulerCatchUpAfterDowntime(t *testing.T) {
	f := probe(t, timed, taskStep)
	at := f.now.Add(time.Hour)
	f.schedule("Daily", at, "", fixedStep)
	f.turn(false)
	f.pendingSchedule(at)
	f.seed("one", "two", "three", "four", "five")
	f.now = f.now.AddDate(0, 0, 3)
	f.turn(true)
	f.turn(false)
	f.count("pending", 1)
	f.pendingSchedule(f.now.Add(time.Hour))
	f.use(func(tx *records.Tx) error {
		rs, err := tx.Query(t.Context(), "SELECT Subject FROM Task", soql.Options{})
		if err != nil {
			return err
		}
		seen := map[string]int{}
		for _, r := range rs.Records {
			seen[r["Subject"].(string)]++
		}
		for _, s := range strings.Fields("one two three four five scheduled") {
			if seen[s] != 1 {
				return fmt.Errorf("subjects: %v", seen)
			}
		}
		return nil
	})
}

func (f *fixture) invalidateSchedule() {
	f.sql("UPDATE sc_catalog.flow_versions SET content=convert_to('<broken/>','UTF8') WHERE tenant_id=$1 AND trigger_type='Scheduled'")
}

func TestScheduleSkipsUncompilableVersion(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.schedule("Daily", f.now, "", fixedStep)
	f.invalidateSchedule()
	f.seed("healthy")
	f.turn(true)
	f.tasks(1, "healthy")
	f.count("", 0)
}

func TestScheduleAdvancesUncompilableItem(t *testing.T) {
	for _, freq := range []string{"Weekly", "Once"} {
		t.Run(freq, func(t *testing.T) {
			f := probe(t, timed, taskStep)
			at := f.now.Add(time.Hour)
			f.schedule(freq, at, "", fixedStep)
			f.turn(false)
			id := f.pendingSchedule(at)
			f.invalidateSchedule()
			f.now = at.AddDate(0, 0, 8)
			f.turn(true)
			if freq == "Once" {
				f.count("", 0)
			} else {
				f.pendingSchedule(at.AddDate(0, 0, 14))
				var message string
				must(t, f.pool.QueryRow(t.Context(), "SELECT last_error FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND id=$2", f.tenant, id).Scan(&message))
				if !strings.Contains(message, "root element is broken") {
					t.Fatal(message)
				}
			}
			f.turn(false)
			f.wantStartFailure("schedule", "root element is broken")
			f.tasks(0, "")
		})
	}
}

func TestScheduleFaultAdvances(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.sql("UPDATE sc_catalog.flow_definitions SET active_version=NULL WHERE tenant_id=$1")
	f.seed("match without description")
	id := f.seed("match with description")
	f.use(func(tx *records.Tx) error {
		return tx.Update(t.Context(), "Account", id, map[string]any{"Description": "survived"})
	})
	f.schedule("Daily", f.now, accountFilter, contactStep)
	f.turn(true)
	f.pendingSchedule(f.now.AddDate(0, 0, 1))
	f.turn(false)
	var message string
	must(t, f.pool.QueryRow(t.Context(), "SELECT last_error FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND attempts=0", f.tenant).Scan(&message))
	if !strings.Contains(message, "REQUIRED_FIELD_MISSING") {
		t.Fatal(message)
	}
	f.use(func(tx *records.Tx) error {
		rs, err := tx.Query(t.Context(), "SELECT LastName FROM Contact", soql.Options{})
		if err == nil && (rs.TotalSize != 1 || rs.Records[0]["LastName"] != "survived") {
			return fmt.Errorf("contacts: %v", rs.Records)
		}
		return err
	})
}

func TestScheduleResumesCommittedBatch(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.sql("UPDATE sc_catalog.flow_definitions SET active_version=NULL WHERE tenant_id=$1")
	for range 5 {
		names := make([]string, 41)
		for i := range names {
			names[i] = "match"
		}
		f.seed(names...)
	}
	f.schedule("Daily", f.now, accountFilter, taskStep)
	stopped := errors.New("interrupted after the first committed batch")
	f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, fn func(*records.Tx) error) error {
		err := f.Within(ctx, tenant, user, fn)
		if err != nil {
			return err
		}
		var n int
		f.use(func(tx *records.Tx) error {
			rs, err := tx.Query(ctx, "SELECT Subject FROM Task", soql.Options{})
			n = rs.TotalSize
			return err
		})
		if n == 200 {
			return stopped
		}
		return nil
	})
	_, err := f.w.RunOnce(t.Context())
	if !errors.Is(err, stopped) {
		t.Fatal(err)
	}
	f.w.Records = f
	// The interrupted run backs off a minute before it resumes.
	start := f.now
	f.turn(false)
	f.now = start.Add(time.Minute)
	f.turn(true)
	f.tasks(205, "match")
	f.pendingSchedule(start.AddDate(0, 0, 1))
}
