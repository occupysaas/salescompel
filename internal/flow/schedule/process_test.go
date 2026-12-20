package schedule

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/records"
	"salescompel/internal/soql"
)

// processFlow is a process for Contacts whose last name starts with "go", as
// Process Builder writes it. Each event is due at midnight UTC on Birthdate and
// runs later, elements that begin at Later.
func processFlow(repeat bool, later string, events ...string) string {
	starts := func(ref, next string) string {
		return "<conditions><leftValueReference>" + ref + ".LastName</leftValueReference><operator>StartsWith</operator><rightValue><stringValue>go</stringValue></rightValue></conditions>" + connect(next)
	}
	meta := func(name, kind, val string) string {
		return "<processMetadataValues><name>" + name + "</name><value><" + kind + ">" + val + "</" + kind + "></value></processMetadataValues>"
	}
	xml := "<Flow><label>Process probe</label><processType>Workflow</processType>" + meta("ObjectType", "stringValue", "Contact") + meta("TriggerType", "stringValue", "onAllChanges") +
		meta("ObjectVariable", "elementReference", "current") + meta("OldObjectVariable", "elementReference", "prior")
	if repeat {
		xml += meta("RecursiveCountVariable", "elementReference", "RepeatCount") + "<variables><name>RepeatCount</name><dataType>Number</dataType></variables>"
	}
	for _, name := range []string{"current", "prior"} {
		xml += "<variables><name>" + name + "</name><dataType>SObject</dataType><objectType>Contact</objectType><isInput>true</isInput></variables>"
	}
	xml += "<startElementReference>Holds</startElementReference>" +
		"<decisions><name>Holds</name><rules><name>Match</name>" + starts("current", "Newly") + "</rules><defaultConnector><targetReference>Cancel</targetReference></defaultConnector></decisions>" +
		"<assignments><name>Cancel</name><assignmentItems><assignToReference>cancelWaits</assignToReference><operator>Add</operator><value><stringValue>W</stringValue></value></assignmentItems></assignments>" +
		"<decisions><name>Newly</name><rules><name>New</name><conditions><leftValueReference>prior</leftValueReference><operator>IsNull</operator><rightValue><booleanValue>true</booleanValue></rightValue></conditions>" + connect("W") + "</rules>" +
		"<rules><name>Already</name>" + starts("prior", "") + "</rules><defaultConnector><targetReference>W</targetReference></defaultConnector></decisions><waits><name>W</name>"
	for _, name := range events {
		param := func(name, kind, val string) string {
			return "<inputParameters><name>" + name + "</name><value><" + kind + ">" + val + "</" + kind + "></value></inputParameters>"
		}
		xml += "<waitEvents><name>" + name + "</name><conditionLogic>and</conditionLogic><conditions><leftValueReference>" + name + "_postActionExecutionVariable</leftValueReference><operator>EqualTo</operator><rightValue><booleanValue>false</booleanValue></rightValue></conditions>" +
			connect("Later") + "<eventType>DateRefAlarmEvent</eventType>" + param("TimeTableColumnEnumOrId", "stringValue", "Contact") + param("TimeFieldColumnEnumOrId", "stringValue", "Birthdate") +
			param("EntityObjectId", "elementReference", "current.Id") + param("TimeOffset", "numberValue", "0") + param("TimeOffsetUnit", "stringValue", "Days") + "</waitEvents>"
	}
	xml += "</waits>" + later + "<variables><name>cancelWaits</name><dataType>String</dataType><isCollection>true</isCollection><isOutput>true</isOutput></variables>"
	for _, name := range events {
		xml += "<variables><name>" + name + "_postActionExecutionVariable</name><dataType>Boolean</dataType><value><booleanValue>false</booleanValue></value></variables>"
	}
	return xml + "</Flow>"
}

func connect(next string) string {
	if next == "" {
		return ""
	}
	return "<connector><targetReference>" + next + "</targetReference></connector>"
}

func createLater(object, field, val string) string {
	return "<recordCreates><name>Later</name><inputAssignments><field>" + field + "</field><value>" + val + "</value></inputAssignments><object>" + object + "</object></recordCreates>"
}

func updateContact(name, field, val, next string) string {
	return "<recordUpdates><name>" + name + "</name><inputReference>current</inputReference>" + connect(next) + "<inputAssignments><field>" + field + "</field><value>" + val + "</value></inputAssignments></recordUpdates>"
}

const currentDescription = "<elementReference>current.Description</elementReference>"

// logRecord makes a Task that names the values its run saw.
var logRecord = createLater("Task", "Subject", currentDescription)

// needsDescription fails for a Contact without a description.
var needsDescription = createLater("Account", "Name", currentDescription)

type processFixture struct {
	*fixture
	definition, version string
}

func processProbe(t *testing.T, xml string) *processFixture {
	t.Helper()
	f := &processFixture{fixture: probe(t, timed, taskStep)}
	f.sql("UPDATE sc_catalog.settings SET time_zone_sid_key='UTC' WHERE tenant_id=$1")
	f.deploy(xml)
	return f
}

// deploy activates xml as the next version of the process Proc.
func (f *processFixture) deploy(xml string) {
	f.t.Helper()
	ctx := f.t.Context()
	f.use(func(tx *records.Tx) error {
		_, a := tx.Automation(ctx)
		n, _, err := flow.AddVersion(ctx, a.FlowTx(), "Proc", []byte(xml), f.user)
		if err != nil {
			return err
		}
		r, err := flow.Activate(ctx, a.FlowTx(), "Proc", n)
		if err == nil && !r.Supported {
			return fmt.Errorf("%v", r)
		}
		return err
	})
	must(f.t, f.pool.QueryRow(ctx, `SELECT d.id,v.id FROM sc_catalog.flow_definitions d JOIN sc_catalog.flow_versions v ON (v.tenant_id,v.definition_id,v.version_number)=(d.tenant_id,d.id,d.active_version)
 WHERE d.tenant_id=$1 AND d.api_name='Proc'`, f.tenant).Scan(&f.definition, &f.version))
}

// save runs a save as the worker's database role, like the server does. A save
// that waits for a lock the worker never gives up fails instead of hanging.
func (f *processFixture) save(fn func(*records.Tx) error) {
	f.t.Helper()
	must(f.t, f.saveErr(fn))
}

func (f *processFixture) saveErr(fn func(*records.Tx) error) error {
	ctx := f.t.Context()
	return bindUser(ctx, f.w.Pool, f.tenant, f.user, true, func(tx *records.Tx) error {
		_, a := tx.Automation(ctx)
		if _, err := a.FlowTx().Exec(ctx, "SET LOCAL lock_timeout='60s'"); err != nil {
			return err
		}
		return fn(tx)
	})
}

func (f *processFixture) contact(description, date any) string {
	f.t.Helper()
	var id string
	f.save(func(tx *records.Tx) (err error) {
		id, err = tx.Create(f.t.Context(), "Contact", map[string]any{"LastName": "go", "Description": description, "Birthdate": date})
		return err
	})
	return id
}

func (f *processFixture) edit(id string, values map[string]any) {
	f.t.Helper()
	f.save(func(tx *records.Tx) error { return tx.Update(f.t.Context(), "Contact", id, values) })
}

// items counts the process items that also meet where.
func (f *processFixture) items(want int, where string, args ...any) {
	f.t.Helper()
	var n int
	must(f.t, f.pool.QueryRow(f.t.Context(), "SELECT count(*) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND kind='process' AND "+where, append([]any{f.tenant}, args...)...).Scan(&n))
	if n != want {
		f.t.Fatalf("items where %s = %d, want %d", where, n, want)
	}
}

func (f *processFixture) total(object string, want int) {
	f.t.Helper()
	f.use(func(tx *records.Tx) error {
		rs, err := tx.Query(f.t.Context(), "SELECT Id FROM "+object, soql.Options{})
		if err == nil && rs.TotalSize != want {
			return fmt.Errorf("%d %s records, want %d", rs.TotalSize, object, want)
		}
		return err
	})
}

func (f *processFixture) claimed(token string) []pathGroup {
	f.t.Helper()
	groups, did, err := f.w.claim(f.t.Context(), f.tenant, token)
	must(f.t, err)
	if !did {
		f.t.Fatal("claimed nothing")
	}
	return groups
}

func (f *processFixture) runGroups(token string, groups []pathGroup) {
	f.t.Helper()
	for _, g := range groups {
		must(f.t, f.w.processGuarded(f.t.Context(), f.tenant, token, g.key, g.items))
	}
}

// afterRun calls fn when a run has done its work but hasn't committed.
func (f *processFixture) afterRun(fn func(context.Context) error) {
	f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, run func(*records.Tx) error) error {
		return f.Within(ctx, tenant, user, func(tx *records.Tx) error {
			if err := run(tx); err != nil {
				return err
			}
			return fn(ctx)
		})
	})
}

// S1
func TestProcessItemRuns(t *testing.T) {
	f := processProbe(t, processFlow(false, logRecord, "One"))
	id := f.contact("old", "2040-01-01")
	f.edit(id, map[string]any{"Description": "current"})
	parked := f.contact("parked", nil)
	f.afterRun(func(context.Context) error {
		// Neither the action nor the item's removal shows before the other.
		f.tasks(0, "")
		f.items(1, "state='running'")
		return nil
	})
	f.now = f.now.Add(-time.Second)
	f.turn(false)
	f.now = f.now.Add(time.Second)
	f.turn(true)
	f.tasks(1, "current")
	f.items(1, "record_id=$2 AND due_at IS NULL", parked)
	f.items(0, "record_id=$2", id)
	f.turn(false)
}

// S8
func TestProcessItemRunsDeactivated(t *testing.T) {
	for _, newer := range []bool{false, true} {
		t.Run(fmt.Sprintf("newer=%t", newer), func(t *testing.T) {
			f := processProbe(t, processFlow(false, logRecord, "One"))
			f.contact("first", "2040-01-01")
			if newer {
				// It doesn't even have the event.
				f.deploy(processFlow(false, createLater("Task", "Subject", "<stringValue>second</stringValue>"), "Two"))
			} else {
				f.use(func(tx *records.Tx) error {
					_, a := tx.Automation(t.Context())
					return flow.Deactivate(t.Context(), a.FlowTx(), "Proc")
				})
			}
			f.turn(true)
			f.tasks(1, "first")
			f.items(0, "true")
		})
	}
}

// Each item runs its own version, also when both are due together.
func TestProcessItemVersionsApart(t *testing.T) {
	f := processProbe(t, processFlow(false, logRecord, "One"))
	f.contact("v1", "2040-01-01")
	f.deploy(processFlow(false, needsDescription, "One"))
	f.contact("v2", "2040-01-01")
	f.units.Store(0)
	f.turn(true)
	if n := f.units.Load(); n != 2 {
		t.Fatalf("%d batches, want one for each version", n)
	}
	f.tasks(1, "v1")
	f.total("Account", 1)
	f.items(0, "true")
}

func TestProcessItemRecordGone(t *testing.T) {
	f := processProbe(t, processFlow(false, logRecord, "One"))
	id := f.contact("gone", "2040-01-01")
	groups := f.claimed("w") // so that the deletion leaves the item
	f.save(func(tx *records.Tx) error { return tx.Delete(t.Context(), "Contact", id) })
	f.items(1, "state='running'")
	f.runGroups("w", groups)
	f.tasks(0, "")
	f.items(0, "true")
}

func TestProcessItemTwoWorkers(t *testing.T) {
	f := processProbe(t, processFlow(false, logRecord, "One"))
	f.contact("once", "2040-01-01")
	second := f.w
	// By its clock the first worker's lease has expired.
	second.Now = func() time.Time { return f.now.Add(3 * time.Minute) }
	f.afterRun(func(ctx context.Context) error {
		did, err := second.RunOnce(ctx)
		if did {
			return errors.New("reclaimed a locked item")
		}
		return err
	})
	f.turn(true)
	f.tasks(1, "once")

	// The lease expires before the first worker gets to run the item.
	f.contact("twice", "2040-01-01")
	f.w.Records = f
	late := f.claimed("late")
	f.now = f.now.Add(2 * time.Minute)
	f.turn(true)
	f.runGroups("late", late)
	f.tasks(2, "")
	f.items(0, "true")
}

func TestProcessItemCrash(t *testing.T) {
	f := processProbe(t, processFlow(false, logRecord, "One"))
	f.contact("once", "2040-01-01")
	lost := errors.New("connection lost")
	f.afterRun(func(context.Context) error { return lost })
	g := f.claimed("crashed")[0]
	if err := f.w.processGuarded(t.Context(), f.tenant, "crashed", g.key, g.items); !errors.Is(err, lost) {
		t.Fatal(err)
	}
	// The worker is gone, so nothing released the item.
	f.tasks(0, "")
	f.items(1, "state='running' AND lease_owner='crashed'")
	f.w.Records = f
	f.turn(false)
	f.now = f.now.Add(2 * time.Minute)
	f.turn(true)
	f.tasks(1, "once")
	f.items(0, "true")
	f.turn(false)
}

func TestProcessItemRetries(t *testing.T) {
	f := processProbe(t, processFlow(false, needsDescription, "One"))
	id := f.contact(nil, "2040-01-01")
	log := new(records.Outcomes)
	f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, run func(*records.Tx) error) error {
		return f.Within(records.WithOutcomes(ctx, log), tenant, user, run)
	})
	for i, minutes := range []int{15, 30, 60, 120, 240} {
		f.turn(true)
		f.items(1, "state='pending' AND lease_owner IS NULL AND last_error<>'' AND attempts=$2 AND due_at=$3", i+1, f.now.Add(time.Duration(minutes)*time.Minute))
		f.turn(false)
		f.now = f.now.Add(time.Duration(minutes) * time.Minute)
	}
	f.turn(true)
	f.items(1, "state='failed' AND last_error<>''")
	// The server writes what the unit reports to the failure log.
	failures := log.Failures()
	if len(failures) != 6 {
		t.Fatalf("%d failures logged, want 6", len(failures))
	}
	for _, e := range failures {
		if e.DefinitionID != f.definition || e.VersionID != f.version || e.FlowName != "Proc" || e.RecordID != id || e.Element != "Later" || e.Source != "scheduled-path" {
			t.Fatalf("logged as %+v", e)
		}
	}
}

// An item that can't start keeps a message; it is never dropped silently.
func TestProcessItemCannotStart(t *testing.T) {
	for _, tc := range []struct{ name, query, message string }{
		{"version", "UPDATE sc_flow.scheduled_items SET version_id='gone' WHERE tenant_id=$1 AND kind='process'", "no longer exists"},
		{"process", "UPDATE sc_flow.scheduled_items SET definition_id='gone' WHERE tenant_id=$1 AND kind='process'", "no longer exists"},
		{"event", "UPDATE sc_flow.scheduled_items SET path_name='W.Gone' WHERE tenant_id=$1 AND kind='process'", "W.Gone"},
		{"compile", "UPDATE sc_catalog.flow_versions SET content=convert_to('<Flow><processType>Workflow</processType><unsupported/></Flow>','UTF8') WHERE tenant_id=$1 AND process_type='Workflow'", "can't run"},
		{"user", "UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1", "deployer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := processProbe(t, processFlow(false, logRecord, "One"))
			f.contact("stays", "2040-01-01")
			f.sql(tc.query)
			f.turn(true)
			f.checkGroupFault(tc.message)
			if tc.name != "process" { // a deleted process has no log
				f.wantStartFailure("scheduled-path", tc.message)
			}
			f.sql("UPDATE sc_flow.scheduled_items SET attempts=5,due_at=$2 WHERE tenant_id=$1", f.now)
			f.turn(true)
			f.items(1, "state='failed' AND strpos(last_error,$2)>0", tc.message)
			f.sql("UPDATE sc_setup.users SET is_active=true WHERE tenant_id=$1")
			f.tasks(0, "")
		})
	}
}

// D70-04a: without its user, the item runs as the deployer of its version.
func TestProcessItemFallsBackToDeployer(t *testing.T) {
	f := processProbe(t, processFlow(false, logRecord, "One"))
	f.contact("runs", "2040-01-01")
	f.deploy(processFlow(false, createLater("Task", "Subject", "<stringValue>newer</stringValue>"), "One"))
	f.sql("UPDATE sc_catalog.flow_versions SET deployed_by='005000000000099AAA' WHERE tenant_id=$1 AND id=$2", f.version)
	f.sql("UPDATE sc_flow.scheduled_items SET run_as='005000000000098AAA' WHERE tenant_id=$1 AND kind='process'")
	f.turn(true)
	f.tasks(1, "runs")
}

func TestProcessItemSelfRequeue(t *testing.T) {
	for _, tc := range []struct {
		name, date string
		ok         bool
	}{{"at once", "2039-12-01", false}, {"tomorrow", "2040-01-02", true}} {
		t.Run(tc.name, func(t *testing.T) {
			// Both updates are process saves, so the repeat option runs the
			// process again on the second, which meets the criteria anew.
			later := updateContact("Later", "LastName", "<stringValue>left</stringValue>", "Date") +
				updateContact("Date", "Birthdate", "<dateValue>"+tc.date+"</dateValue>", "Again") +
				updateContact("Again", "LastName", "<stringValue>go on</stringValue>", "")
			f := processProbe(t, processFlow(true, later, "One"))
			id := f.contact("self", "2040-01-01")
			var old string
			must(t, f.pool.QueryRow(t.Context(), "SELECT id FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND kind='process'", f.tenant).Scan(&old))
			f.turn(true)
			if !tc.ok {
				f.items(1, "true")
				f.items(1, "id=$2 AND state='pending' AND attempts=1 AND strpos(last_error,'SELF_RESCHEDULING_ASYNC_PATH')>0", old)
				f.total("Contact WHERE LastName='go'", 1) // rolled back
				return
			}
			f.items(1, "true")
			f.items(1, "id<>$2 AND record_id=$3 AND state='pending' AND attempts=0 AND due_at='2040-01-02 00:00:00+00'", old, id)
			f.total("Contact WHERE LastName='go on'", 1)
		})
	}
}

func TestProcessItemBatch(t *testing.T) {
	f := processProbe(t, processFlow(false, needsDescription, "One"))
	for range 4 {
		f.save(func(tx *records.Tx) error {
			for range 50 {
				if _, err := tx.Create(t.Context(), "Contact", map[string]any{"LastName": "go", "Description": "good", "Birthdate": "2040-01-01"}); err != nil {
					return err
				}
			}
			return nil
		})
	}
	f.items(200, "state='pending'")
	var bad string
	must(t, f.pool.QueryRow(t.Context(), "SELECT record_id FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND kind='process' ORDER BY id LIMIT 1 OFFSET 70", f.tenant).Scan(&bad))
	f.edit(bad, map[string]any{"Description": nil})
	f.units.Store(0)
	f.turn(true)
	if n := f.units.Load(); n != 1 {
		t.Fatalf("%d transactions, want 1", n)
	}
	f.total("Account", 199)
	f.items(1, "true")
	f.items(1, "record_id=$2 AND state='pending' AND attempts=1", bad)
}

// The queue as the worker's role sees it: no owner's or superuser's rights.
func TestProcessItemWorkerRole(t *testing.T) {
	f := processProbe(t, processFlow(false, logRecord, "One", "Two"))
	f.save(func(tx *records.Tx) error {
		_, a := tx.Automation(t.Context())
		var elevated bool
		err := a.FlowTx().QueryRow(t.Context(), `SELECT r.rolsuper OR r.rolbypassrls OR pg_has_role(r.oid,c.relowner,'MEMBER')
 FROM pg_roles r,pg_class c WHERE r.rolname=current_user AND c.oid='sc_flow.scheduled_items'::regclass`).Scan(&elevated)
		if err == nil && elevated {
			return errors.New("the worker's role owns the queue or bypasses its policies")
		}
		return err
	})
	id, other := f.contact("role", nil), f.contact("other", "2040-01-01")
	f.items(2, "record_id=$2 AND due_at IS NULL", id)
	f.edit(id, map[string]any{"Birthdate": "2040-02-01"})
	f.items(2, "record_id=$2 AND due_at='2040-02-01 00:00:00+00'", id)
	f.edit(other, map[string]any{"LastName": "left"})
	f.items(0, "record_id=$2", other)
	f.edit(id, map[string]any{"Birthdate": "2040-01-01"})
	f.turn(true)
	f.tasks(2, "role")
	f.items(0, "true")
}

func TestProcessReleaseAfterStorageFailure(t *testing.T) {
	f := processProbe(t, processFlow(false, logRecord, "One"))
	f.contact("once", "2040-01-01")
	f.afterRun(func(context.Context) error { return errors.New("storage failed") })
	if did, err := f.w.RunOnce(t.Context()); !did || err == nil || !strings.Contains(err.Error(), "storage failed") {
		t.Fatal(did, err)
	}
	f.tasks(0, "")
	f.items(1, "state='pending' AND reclaims=1 AND attempts=0 AND due_at=$2", f.now.Add(releaseBackoff))
	f.w.Records = f
	f.now = f.now.Add(releaseBackoff)
	f.turn(true)
	f.tasks(1, "once")
}

// blocking returns the server process of tx, for waitsFor.
func blocking(ctx context.Context, tx pgx.Tx) (pid int, err error) {
	err = tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid)
	return pid, err
}

// waitsFor returns when another session waits for a lock that pid holds. done
// receives the result of the work that should come to wait.
func (f *processFixture) waitsFor(pid int, done <-chan error) error {
	deadline := time.Now().Add(2 * time.Minute) // reached only by a hang
	for time.Now().Before(deadline) {
		var blocked bool
		if err := f.pool.QueryRow(f.t.Context(), "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)))", pid).Scan(&blocked); err != nil || blocked {
			return err
		}
		select {
		case err := <-done:
			return fmt.Errorf("finished without waiting: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	return errors.New("nothing waits for the lock")
}
