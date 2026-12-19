package records

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

var queueNow = time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC) // January 1, 19:04 in Los Angeles

// queueFixture has Account fields Day__c, Other__c and At__c and the formula
// field Later__c, an org in Los Angeles and saves at queueNow.
func queueFixture(t *testing.T) *binDB {
	b := ruleFixture(t)
	losAngelesOrg(b)
	b.ctx = WithRequestTime(b.ctx, queueNow)
	b.customObjects(nil, []metadata.FieldInput{
		{Object: "Account", Name: "Day__c", Label: "Day", Type: "Date"}, {Object: "Account", Name: "Other__c", Label: "Other", Type: "Date"},
		{Object: "Account", Name: "At__c", Label: "At", Type: "DateTime"},
	})
	if err := metadata.OwnerTx(b.ctx, b.pool, b.p.Tenant, func(tx pgx.Tx) error {
		for _, raw := range []string{
			`{"name":"Later__c","label":"Later","type":"Formula","formula":"Day__c + 30","returnType":"Date"}`,
			`{"name":"Moment__c","label":"Moment","type":"Formula","formula":"At__c + 1","returnType":"DateTime"}`,
		} {
			if _, err := metadata.CreateStoredFieldTx(b.ctx, tx, b.p.Tenant, "Account", []byte(raw)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	b.customObjects(nil, nil) // reload the catalog
	return b
}

// timed is a rule on Accounts named "yes" with time triggers.
func timed(name string, trigger workflow.Trigger, triggers ...workflow.TimeTrigger) workflow.Rule {
	return workflow.Rule{Name: name, Trigger: trigger, Formula: `Name = "yes"`, Timed: triggers}
}

func after(field string, offset int, unit string) workflow.TimeTrigger {
	return workflow.TimeTrigger{Field: field, Offset: offset, Unit: unit}
}

type queuedItem struct{ ID, Rule, Due, User, State string }

// queued lists the record's items by due time. It also checks what each says
// about its rule and trigger.
func (b *binDB) queued(record string) []queuedItem {
	b.t.Helper()
	rows, err := b.pool.Query(b.ctx, `SELECT i.id,r.name,to_char(i.due_at AT TIME ZONE 'UTC','YYYY-MM-DD HH24:MI:SS'),i.run_as,i.state
 FROM sc_flow.scheduled_items i LEFT JOIN sc_setup.workflow_time_triggers t ON t.tenant_id=i.tenant_id AND t.rule_id=i.definition_id AND t.id=i.path_name
 LEFT JOIN sc_setup.workflow_rules r ON r.tenant_id=t.tenant_id AND r.id=t.rule_id
 WHERE i.tenant_id=$1 AND i.record_id=$2 AND i.kind='workflow' AND i.version_id='' ORDER BY i.due_at,i.id`, b.p.Tenant, record)
	if err != nil {
		b.t.Fatal(err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[queuedItem])
	if err != nil {
		b.t.Fatal(err)
	}
	return items
}

func (b *binDB) wantQueued(record string, want ...string) []queuedItem {
	b.t.Helper()
	items := b.queued(record)
	var got []string
	for _, i := range items {
		got = append(got, i.Due)
	}
	if !slices.Equal(got, want) {
		b.t.Fatalf("due %v, want %v", got, want)
	}
	return items
}

func (b *binDB) changeItems(record, set string) {
	b.t.Helper()
	if tag, err := b.pool.Exec(b.ctx, "UPDATE sc_flow.scheduled_items SET "+set+" WHERE tenant_id=$1 AND record_id=$2", b.p.Tenant, record); err != nil || tag.RowsAffected() == 0 {
		b.t.Fatal(tag, err)
	}
}

func TestWorkflowDue(t *testing.T) {
	la, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	row := map[string]any{"Day__c": "2030-03-09", "At__c": "2030-03-09T18:30:00.5+00:00", "Empty__c": nil}
	for _, tc := range []struct {
		trigger workflow.TimeTrigger
		want    string // "" means not due
	}{
		{after("", 2, "Hours"), "2030-01-02T05:04:05Z"},
		{after("", -1, "Days"), "2030-01-01T03:04:05Z"},
		{after("Account.day__c", 0, "Days"), "2030-03-09T08:00:00Z"},
		// The clocks go forward on March 10.
		{after("Day__c", 2, "Days"), "2030-03-11T07:00:00Z"},
		{after("Day__c", 48, "hours"), "2030-03-11T08:00:00Z"},
		{after("At__c", 1, "days"), "2030-03-10T17:30:00.5Z"},
		{after("At__c", 24, "Hours"), "2030-03-10T18:30:00.5Z"},
		{after("Empty__c", 1, "Days"), ""},
		{after("Missing__c", 1, "Days"), ""},
		{after("", 1, "Weeks"), ""},
	} {
		due, ok := workflowDue(tc.trigger, row, queueNow, la)
		if got := due.UTC().Format(time.RFC3339Nano); ok != (tc.want != "") || ok && got != tc.want {
			t.Errorf("%+v: %s %t, want %q", tc.trigger, got, ok, tc.want)
		}
	}
	// Clocks in these zones change at midnight. The day a change takes its
	// first hour from starts at the change, and a day that repeats it at the
	// first midnight.
	for _, tc := range []struct {
		zone, from string
		offset     int
		want       string
	}{
		{"America/Santiago", "2026-09-06", 0, "2026-09-06T04:00:00Z"},
		{"America/Santiago", "2026-09-06", 3, "2026-09-09T03:00:00Z"},
		{"America/Santiago", "2026-09-05", 1, "2026-09-06T04:00:00Z"},
		{"America/Santiago", "2026-09-09", -3, "2026-09-06T04:00:00Z"},
		{"America/Santiago", "2026-09-05T04:30:00Z", 1, "2026-09-06T04:00:00Z"}, // 00:30
		{"America/Santiago", "2026-09-05T16:00:00Z", 1, "2026-09-06T15:00:00Z"}, // noon
		{"America/Havana", "2026-03-08", 0, "2026-03-08T05:00:00Z"},
		{"America/Havana", "2026-03-08", 1, "2026-03-09T04:00:00Z"},
		{"America/Havana", "2026-11-01", 0, "2026-11-01T04:00:00Z"},
		{"America/Havana", "2026-11-01T05:30:00Z", 0, "2026-11-01T05:30:00Z"}, // the second 00:30
		{"Africa/Cairo", "2026-04-24", 0, "2026-04-23T22:00:00Z"},
		{"Africa/Cairo", "2026-04-24", 3, "2026-04-26T21:00:00Z"},
	} {
		loc, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Fatal(err)
		}
		due, ok := workflowDue(after("On__c", tc.offset, "Days"), map[string]any{"On__c": tc.from}, queueNow, loc)
		if got := due.UTC().Format(time.RFC3339); !ok || got != tc.want {
			t.Errorf("%s %s %+d days: %s %t, want %s", tc.zone, tc.from, tc.offset, got, ok, tc.want)
		}
	}
}

func TestWorkflowQueue(t *testing.T) {
	b := queueFixture(t)
	installWorkflow(b, "Account",
		timed("Queue", "onCreateOnly", after("", 2, "Hours"), after("Account.Day__c", -1, "Days"), after("Day__c", 1, "Days"),
			after("At__c", 3, "Hours"), after("Later__c", 0, "Days"), after("Moment__c", 0, "Hours"), after("Other__c", 1, "Days")),
		timed("Inactive", "onCreateOnly", after("", 1, "Hours")),
	)
	id := b.create("Account", map[string]any{"Name": "yes", "Day__c": "2001-02-03", "At__c": "2030-06-01T10:00:00Z"})
	items := b.wantQueued(id, "2001-02-02 08:00:00", "2001-02-04 08:00:00", "2001-03-05 08:00:00", "2030-01-02 05:04:05", "2030-06-01 13:00:00", "2030-06-02 10:00:00")
	for _, i := range items {
		if i.Rule != "Queue" || i.User != b.p.User || i.State != "pending" {
			t.Fatal(i)
		}
	}
	b.wantQueued(b.create("Account", map[string]any{"Name": "no", "Day__c": "2001-02-03"}))
}

func TestWorkflowRetime(t *testing.T) {
	b := queueFixture(t)
	installWorkflow(b, "Account", timed("Timed", "onCreateOnly", after("Day__c", 0, "Days"), after("Later__c", 0, "Days"), after("", 1, "Days")))
	id := b.create("Account", map[string]any{"Name": "yes", "Day__c": "2030-02-03"})
	const fixed = "2030-01-03 03:04:05"
	first := b.wantQueued(id, fixed, "2030-02-03 08:00:00", "2030-03-05 08:00:00")
	b.ctx = WithRequestTime(b.ctx, queueNow.Add(time.Hour))
	b.update("Account", id, map[string]any{"Day__c": "2030-02-10"})
	moved := b.wantQueued(id, fixed, "2030-02-10 08:00:00", "2030-03-12 07:00:00")
	if moved[0] != first[0] || moved[1].ID != first[1].ID {
		t.Fatal("a moved date must move its item", first, moved)
	}
	b.update("Account", id, map[string]any{"Day__c": "2001-02-03"})
	b.wantQueued(id, "2001-02-03 08:00:00", "2001-03-05 08:00:00", fixed)
	b.update("Account", id, map[string]any{"Day__c": nil})
	b.wantQueued(id, fixed)
	// Only a rule that fires queues; a new date doesn't bring an item back.
	b.update("Account", id, map[string]any{"Day__c": "2030-02-10"})
	b.wantQueued(id, fixed)
}

// An item that failed once waits for its next attempt; an edit that leaves
// its date in the past must not bring it forward.
func TestWorkflowRetimeKeepsRetry(t *testing.T) {
	b := queueFixture(t)
	installWorkflow(b, "Account", timed("Timed", "onCreateOnly", after("Day__c", 0, "Days")))
	id := b.create("Account", map[string]any{"Name": "yes", "Day__c": "2001-02-03"})
	failures := func() int {
		return b.count("SELECT sum(attempts+reclaims)+count(last_error) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND record_id=$2", id)
	}
	// A refused save raises attempts, a storage error reclaims.
	for i, failed := range []string{"attempts=1", "reclaims=1"} {
		b.update("Account", id, map[string]any{"Day__c": "2001-02-03"})
		b.changeItems(id, failed+",last_error='x',due_at='2030-01-02 03:34:05+00'")
		b.update("Account", id, map[string]any{"Phone": strconv.Itoa(i)})
		b.wantQueued(id, "2030-01-02 03:34:05")
		if n := failures(); n != 2 {
			t.Fatal(failed, n)
		}
		b.update("Account", id, map[string]any{"Day__c": "2030-05-01"})
		b.wantQueued(id, "2030-05-01 07:00:00")
		if n := failures(); n != 0 {
			t.Fatal("a new date must start fresh:", failed, n)
		}
	}
}

// A triggering rule that fires while its item is pending starts over, also
// when a displaced retry left a second item.
func TestWorkflowRefire(t *testing.T) {
	b := queueFixture(t)
	installWorkflow(b, "Opportunity",
		timed("Entry", "onCreateOrTriggeringUpdate", after("", 1, "Days")), timed("Create", "onCreateOnly", after("", 2, "Days")))
	one, two := b.create("Account", map[string]any{"Name": "1"}), b.create("Account", map[string]any{"Name": "2"})
	id := b.create("Opportunity", map[string]any{"Name": "yes", "CloseDate": "2030-01-01", "StageName": "Prospecting", "AccountId": one})
	b.changeItems(id, "attempts=2,last_error='x',run_as='005000000000AW5'")
	if _, err := b.pool.Exec(b.ctx, `INSERT INTO sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at,pending_slot)
 SELECT i.tenant_id,'displaced',i.kind,i.definition_id,'',i.path_name,i.record_id,i.run_as,i.due_at,'displaced'
 FROM sc_flow.scheduled_items i JOIN sc_setup.workflow_rules r ON r.tenant_id=i.tenant_id AND r.id=i.definition_id AND r.name='Entry' WHERE i.tenant_id=$1 AND i.record_id=$2`, b.p.Tenant, id); err != nil {
		t.Fatal(err)
	}
	b.ctx = WithRequestTime(b.ctx, queueNow.Add(time.Hour))
	b.update("Opportunity", id, map[string]any{"AccountId": two})
	items := b.wantQueued(id, "2030-01-03 04:04:05", "2030-01-04 03:04:05")
	if items[0].User != b.p.User || items[1].User == b.p.User {
		t.Fatal(items)
	}
	if n := b.count("SELECT sum(attempts) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND record_id=$2", id); n != 2 {
		t.Fatal("attempts", n)
	}
}

func TestWorkflowCancelNoLongerMatches(t *testing.T) {
	b := queueFixture(t)
	installWorkflow(b, "Account", timed("Create", "onCreateOnly", after("", 1, "Days")), timed("Entry", "onCreateOrTriggeringUpdate", after("", 2, "Days")))
	id := b.create("Account", map[string]any{"Name": "yes"})
	first := b.wantQueued(id, "2030-01-03 03:04:05", "2030-01-04 03:04:05")
	b.update("Account", id, map[string]any{"Phone": "1"})
	if kept := b.queued(id); !slices.Equal(kept, first) {
		t.Fatal("an edit that still matches must keep the items", kept)
	}
	b.update("Account", id, map[string]any{"Name": "no"})
	b.wantQueued(id)
	b.update("Account", id, map[string]any{"Name": "yes"})
	if again := b.wantQueued(id, "2030-01-04 03:04:05"); again[0].Rule != "Entry" {
		t.Fatal(again)
	}
}

func TestWorkflowCancelInactiveOnEdit(t *testing.T) {
	b := queueFixture(t)
	installWorkflow(b, "Account", timed("Off", "onCreateOnly", after("", 1, "Days")), timed("On", "onCreateOnly", after("", 2, "Days")))
	touched, untouched := b.create("Account", map[string]any{"Name": "yes"}), b.create("Account", map[string]any{"Name": "yes"})
	both := []string{"2030-01-03 03:04:05", "2030-01-04 03:04:05"}
	b.wantQueued(touched, both...)
	off := func(name string) {
		if err := metadata.OwnerTx(b.ctx, b.pool, b.p.Tenant, func(tx pgx.Tx) error {
			set, err := workflow.Load(b.ctx, tx, "Account")
			if err != nil {
				return err
			}
			i := slices.IndexFunc(set.Rules, func(r workflow.Rule) bool { return r.Name == name })
			return workflow.SetActive(b.ctx, tx, set.Rules[i].ID, false)
		}); err != nil {
			t.Fatal(err)
		}
		b.customObjects(nil, nil) // reload the catalog
	}
	off("Off")
	b.update("Account", touched, map[string]any{})
	b.wantQueued(touched, both[1])
	off("On") // no active rule is left
	b.update("Account", touched, map[string]any{})
	b.wantQueued(touched)
	b.wantQueued(untouched, both...)
}

// What the rule's own updates leave decides: a record that stops matching
// queues nothing, and a date they set is the one that counts.
func TestWorkflowOwnUpdateQueuesNothing(t *testing.T) {
	b := queueFixture(t)
	stops, moves := timed("Stops", "onCreateOnly", after("", 1, "Hours")), timed("Moves", "onCreateOrTriggeringUpdate", after("Day__c", 0, "Days"))
	moves.Formula = `Phone = "1"`
	stops.Actions = []workflow.ActionRef{{Type: "FieldUpdate", Name: "rename"}}
	moves.Actions = []workflow.ActionRef{{Type: "FieldUpdate", Name: "day"}}
	installUpdates(b, "Account", []workflow.FieldUpdate{literal("rename", "Name", "no"), literal("day", "Day__c", "2030-02-03")}, stops, moves)
	b.wantQueued(b.create("Account", map[string]any{"Name": "yes"}))
	id := b.create("Account", map[string]any{"Name": "yes", "Phone": "1", "Day__c": "2030-01-05"})
	if items := b.wantQueued(id, "2030-02-03 08:00:00"); items[0].Rule != "Moves" {
		t.Fatal(items)
	}
}

// An update of the master can end a match that reads the master.
func TestWorkflowMasterUpdateQueuesNothing(t *testing.T) {
	r, m := masterFixture(t)
	r.masterStatus("Rm__c")
	rule := timed("Once", "onCreateOnly", after("", 1, "Hours"))
	rule.Formula = `Master__r.Status__c <> "A"`
	rule.Actions = []workflow.ActionRef{{Type: "FieldUpdate", Name: "seen"}}
	r.update("Rm__c", m, map[string]any{"Status__c": "B"})
	installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{onMaster(literal("seen", "Status__c", "A"), "Master__c")}, rule)
	id := r.create("Rd__c", detailAmount(m, "1"))
	if got := r.textOf("Rm__c", "Status__c", m); got != "A" {
		t.Fatal("the rule didn't fire", got)
	}
	r.wantQueued(id)
}

func TestWorkflowDeleteDropsItems(t *testing.T) {
	r, m := masterFixture(t)
	rule := timed("Timed", "onCreateOnly", after("", 1, "Hours"))
	rule.Formula = "TRUE"
	installWorkflow(r.binDB, "Rd__c", rule)
	var ids []string
	for range 3 {
		id := r.create("Rd__c", detailAmount(m, "1"))
		if len(r.queued(id)) != 1 {
			t.Fatal("nothing queued")
		}
		ids = append(ids, id)
	}
	r.mustRemove("Rd__c", ids[0])
	r.wantQueued(ids[0])
	if len(r.queued(ids[1])) != 1 {
		t.Fatal("another record lost its item")
	}
	succeeded(r.binDB, r.undelete(ids[0])[0], ids[0])
	r.wantQueued(ids[0])
	r.mustRemove("Rm__c", m) // takes its details along
	for _, id := range ids {
		r.wantQueued(id)
	}
}

// An item a worker has claimed is the worker's. A save waits for a claim in
// progress rather than deleting or moving what it takes.
func TestWorkflowClaimedItem(t *testing.T) {
	r := &rollupDB{queueFixture(t)}
	installWorkflow(r.binDB, "Account", timed("Timed", "onCreateOnly", after("Day__c", 0, "Days")))
	id := r.create("Account", map[string]any{"Name": "yes", "Day__c": "2030-02-03"})
	claim := r.openTx()
	var claimer int
	if err := claim.QueryRow(r.ctx, "UPDATE sc_flow.scheduled_items SET state='running' WHERE tenant_id=$1 AND record_id=$2 RETURNING pg_backend_pid()", r.p.Tenant, id).Scan(&claimer); err != nil {
		t.Fatal(err)
	}
	pid, done := r.goTx(func(ctx context.Context, db database) error {
		return update(ctx, db, r.p, "Account", id, map[string]any{"Name": "no"})
	})
	deadline := time.Now().Add(rollupRaceDeadline)
	for blocked := false; !blocked; time.Sleep(20 * time.Millisecond) {
		select {
		case err := <-done:
			t.Fatal("the save didn't wait for the claim:", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the save never waited")
		}
		if err := r.pool.QueryRow(r.ctx, "SELECT $1::int=ANY(pg_blocking_pids($2::int))", claimer, pid).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
	}
	if err := claim.Commit(r.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if items := r.wantQueued(id, "2030-02-03 08:00:00"); items[0].State != "running" {
		t.Fatal(items)
	}
	r.update("Account", id, map[string]any{"Name": "yes", "Day__c": "2030-03-01"})
	r.wantQueued(id, "2030-02-03 08:00:00")
}

// A record without items pays one query, and nothing when no rule has a time
// trigger (TestWorkflowNoFlagNoQuery). Values judged already aren't again.
func TestWorkflowMaintainQueries(t *testing.T) {
	b := queueFixture(t)
	entry := timed("Entry", "onCreateOrTriggeringUpdate", after("", 1, "Days"))
	installWorkflow(b, "Account", entry)
	plain, pending := b.create("Account", map[string]any{"Name": "no"}), b.create("Account", map[string]any{"Name": "yes"})
	count := func(id string) (n int) {
		old := setObserver(func(_ context.Context, st Stage, s *saveState) {
			if st == StageWorkflowRules {
				s.db = &workflowCountingDB{ruleCountingDB{database: s.db}}
			} else if c, ok := s.db.(*workflowCountingDB); ok {
				n, s.db = c.queries, c.database
			}
		})
		defer setObserver(old)
		b.update("Account", id, map[string]any{"Phone": strconv.Itoa(len(id))})
		return n
	}
	// Zone, rules, new row, one formula batch; the items. An update that
	// still matches also judges the prior values.
	if p, q := count(plain), count(pending); p != 5 || q != 6 {
		t.Fatalf("queries without items %d, with one %d", p, q)
	}
}
