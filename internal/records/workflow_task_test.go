package records

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/workflow"
)

func ownerTask(name string) workflow.Task {
	return workflow.Task{Name: name, Subject: name, Status: "Not Started", Priority: "Normal", AssignedToType: "owner"}
}

// tasking is an onCreateOnly rule that creates tasks on every record.
func tasking(name string, tasks ...string) workflow.Rule {
	r := workflow.Rule{Name: name, Trigger: "onCreateOnly", Formula: "TRUE"}
	for _, n := range tasks {
		r.Actions = append(r.Actions, workflow.ActionRef{Type: "Task", Name: n})
	}
	return r
}

func installTasks(b *binDB, object string, tasks []workflow.Task, rules ...workflow.Rule) {
	b.t.Helper()
	set := workflow.Set{Object: object, Rules: rules, Tasks: map[string]workflow.Task{}}
	for _, t := range tasks {
		set.Tasks[t.Name] = t
	}
	installWorkflowSet(b, set)
}

func TestWorkflowTask(t *testing.T) {
	b := queueFixture(t)
	other := testUserID("005000000000AW5")
	b.leadUser(other)
	account := b.create("Account", map[string]any{"Name": "Ac", "OwnerId": other})
	var tasks []workflow.Task
	var names []string
	add := func(kind, field string, offset int) {
		name := fmt.Sprintf("T%d", len(tasks))
		tasks = append(tasks, workflow.Task{Name: name, Subject: "On " + name, Status: "Completed", Priority: "High", Description: "details", AssignedToType: kind, OffsetField: field, DueOffset: offset})
		names = append(names, name)
	}
	add("owner", "", 0)
	add("creator", "", 3)
	add("user", "Contact.Birthdate", -1)
	tasks[2].AssignedTo = strings.ToUpper(leadUsername(other))
	add("accountOwner", "Contact.CreatedDate", 1)
	add("accountCreator", "LastCUUpdateDate", 1)
	add("role", "", 0)
	add("accountTeam", "", 0)
	installTasks(b, "Contact", tasks, tasking("All", names...))
	contact := b.create("Contact", map[string]any{"LastName": "Co", "AccountId": account, "OwnerId": other, "Birthdate": "2020-03-01"})
	createdAt, err := b.p.Catalog.Field("Contact", "CreatedDate")
	if err != nil {
		t.Fatal(err)
	}
	dayAfter := b.text("SELECT (("+createdAt.Column+" AT TIME ZONE 'America/Los_Angeles')::date+1)::text FROM "+b.object("Contact").TableSQL()+" WHERE tenant_id=$1 AND id=$2", contact)
	rows := b.query(b.p, "SELECT Subject,Status,Priority,Description,IsReminderSet,TaskSubtype,OwnerId,ActivityDate,WhatId,CreatedById FROM Task WHERE WhoId='"+contact+"' ORDER BY Subject")
	want := []struct {
		owner string
		due   any
	}{{other, "2030-01-01"}, {b.p.User, "2030-01-04"}, {other, "2020-02-29"}, {other, dayAfter}, {b.p.User, nil}}
	if len(rows) != len(want) {
		t.Fatal(rows)
	}
	for i, row := range rows {
		if row["Subject"] != "On "+names[i] || row["Status"] != "Completed" || row["Priority"] != "High" || row["Description"] != "details" || row["IsReminderSet"] != true || row["TaskSubtype"] != "Task" || row["CreatedById"] != b.p.User {
			t.Fatal(row)
		}
		if row["OwnerId"] != want[i].owner || row["ActivityDate"] != want[i].due {
			t.Fatal(i, row, want[i])
		}
	}
	// Without an account nobody can be its owner; the other tasks stay.
	alone := b.create("Contact", map[string]any{"LastName": "Alone"})
	if n := len(b.query(b.p, "SELECT Id FROM Task WHERE WhoId='"+alone+"'")); n != 3 {
		t.Fatal(n)
	}
	for object, data := range map[string]map[string]any{"Lead": newLead("Le"), "Account": {"Name": "Ac"}} {
		installTasks(b, object, []workflow.Task{ownerTask("Call")}, tasking("Call", "Call"))
		id, field := b.create(object, data), map[string]string{"Lead": "WhoId", "Account": "WhatId"}[object]
		if n := len(b.query(b.p, "SELECT Id FROM Task WHERE "+field+"='"+id+"'")); n != 1 {
			t.Fatal(object, n)
		}
	}
}

// A task reads the values the field updates left: its owner and its due date.
func TestWorkflowTaskAfterUpdates(t *testing.T) {
	b := queueFixture(t)
	other := testUserID("005000000000AW5")
	b.leadUser(other)
	task := ownerTask("Call")
	task.OffsetField, task.DueOffset = "Later__c", 1
	rule := updating("Go", `Name = "yes"`, "owner", "day")
	rule.Actions = append([]workflow.ActionRef{{Type: "Task", Name: "Call"}}, rule.Actions...)
	owner := workflow.FieldUpdate{Name: "owner", Field: "OwnerId", Operation: "LookupValue", Lookup: leadUsername(other), LookupType: "User"}
	installWorkflowSet(b, workflow.Set{Object: "Account", Rules: []workflow.Rule{rule}, Tasks: map[string]workflow.Task{"Call": task},
		Updates: map[string]workflow.FieldUpdate{"owner": owner, "day": literal("day", "Day__c", "2030-02-01")}})
	id := b.create("Account", map[string]any{"Name": "yes"})
	rows := b.query(b.p, "SELECT OwnerId,ActivityDate FROM Task WHERE WhatId='"+id+"'")
	if len(rows) != 1 || rows[0]["OwnerId"] != other || rows[0]["ActivityDate"] != "2030-03-04" {
		t.Fatal(rows)
	}
}

// Tasks follow the rules' positions, then the order a rule lists them in,
// whatever round a rule fired in.
func TestWorkflowTaskOrder(t *testing.T) {
	b := ruleFixture(t)
	var order []string
	t.Cleanup(resetSlotsForTest)
	RegisterSlot(StageAfterTriggers, "Task", func(_ context.Context, _ *Automation, row SlotRow) error {
		order = append(order, row.New("Subject").(string))
		return nil
	})
	late := tasking("Late", "Z", "B")
	late.Formula, late.Trigger = `Name = "renamed"`, "onAllChanges"
	first := tasking("First", "C", "A")
	first.Actions = append(first.Actions, workflow.ActionRef{Type: "FieldUpdate", Name: "rename"})
	rename := literal("rename", "Name", "renamed")
	rename.Reevaluate = true
	tasks := map[string]workflow.Task{}
	for _, n := range []string{"A", "B", "C", "Z"} {
		tasks[n] = ownerTask(n)
	}
	installWorkflowSet(b, workflow.Set{Object: "Account", Rules: []workflow.Rule{late, first}, Tasks: tasks, Updates: map[string]workflow.FieldUpdate{"rename": rename}})
	b.create("Account", map[string]any{"Name": "new"})
	if got := strings.Join(order, ""); got != "ZBCA" {
		t.Fatal(got)
	}
}

// A task nobody can own fails the save, and the error names the rule.
func TestWorkflowTaskRefused(t *testing.T) {
	b := ruleFixture(t)
	inactive, reader := testUserID("005000000000AW6"), testUserID("005000000000AW7")
	b.profileUser(inactive, "Standard User", false)
	b.profileUser(reader, "Standard User", true) // has no permission set, so can't read tasks
	for _, user := range []string{"nobody@example.invalid", leadUsername(inactive), leadUsername(reader)} {
		task := ownerTask("Call")
		task.AssignedToType, task.AssignedTo = "user", user
		installTasks(b, "Account", []workflow.Task{task}, tasking("Call them", "Call"))
		_, err := b.createAs(b.p, "Account", map[string]any{"Name": "Refused"})
		wantCode(t, err, "INVALID_CROSS_REFERENCE_KEY")
		if api := apiError(t, err); !strings.HasPrefix(api.Message, "Workflow rule Call them: ") || len(api.Fields) != 1 || api.Fields[0] != "OwnerId" {
			t.Fatal(api)
		}
	}
	if n := b.rowCount("Account") + b.rowCount("Task"); n != 0 {
		t.Fatal("rows left", n)
	}
}

func TestWorkflowTaskRunsAutomation(t *testing.T) {
	b := ruleFixture(t)
	installTasks(b, "Account", []workflow.Task{ownerTask("Call")}, tasking("Call", "Call"))
	var related any
	t.Cleanup(resetSlotsForTest)
	RegisterSlot(StageAfterTriggers, "Task", func(_ context.Context, _ *Automation, row SlotRow) error {
		related = row.New("WhatId")
		return nil
	})
	if id := b.create("Account", map[string]any{"Name": "Trigger"}); related != id {
		t.Fatal(related)
	}
}

// A detail has no owner: its task goes to the master's.
func TestWorkflowTaskDetailOwner(t *testing.T) {
	r, m := masterFixture(t)
	other := testUserID("005000000000AW5")
	r.leadUser(other)
	if _, err := r.pool.Exec(r.ctx, "UPDATE "+r.object("Rm__c").TableSQL()+" SET owner_id=$3 WHERE tenant_id=$1 AND id=$2", r.p.Tenant, m, other); err != nil {
		t.Fatal(err)
	}
	installTasks(r.binDB, "Rd__c", []workflow.Task{ownerTask("Call")}, tasking("Call", "Call"))
	id := r.create("Rd__c", detailAmount(m, "1"))
	if rows := r.query(r.p, "SELECT OwnerId FROM Task WHERE WhatId='"+id+"'"); len(rows) != 1 || rows[0]["OwnerId"] != other {
		t.Fatal(rows)
	}
}

// One request can save more records than the limit on statements: a rule's
// tasks count against none, as its updates do.
func TestWorkflowTaskNoLimit(t *testing.T) {
	b := ruleFixture(t)
	installTasks(b, "Account", []workflow.Task{ownerTask("Call")}, tasking("Call", "Call"))
	ctx := BeginUnit(b.ctx)
	if err := b.attempt(func(db database) error {
		tx := &Tx{db: db.(pgx.Tx), principal: b.p, catalog: *b.p.Catalog}
		for i := range maxDMLStatements + 1 {
			if _, err := tx.Create(ctx, "Account", map[string]any{"Name": fmt.Sprint(i)}); err != nil {
				return err
			}
		}
		return tx.EndUnit(ctx)
	}); err != nil {
		t.Fatal(err)
	}
	if n := b.rowCount("Task"); n != maxDMLStatements+1 {
		t.Fatal(n)
	}
}

// doneAndQueued reports the tasks and items on record, or on any record.
func (b *binDB) doneAndQueued(record string) (tasks, items int) {
	b.t.Helper()
	return b.count("SELECT count(*) FROM "+b.object("Task").TableSQL()+" WHERE tenant_id=$1 AND ($2='' OR what_id=$2)", record),
		b.count("SELECT count(*) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND ($2='' OR record_id=$2)", record)
}

// Review Focus 5: a row that fails after its actions ran leaves nothing, in a
// batch and in a chunk that is replayed, and the good rows get theirs once.
func TestWorkflowPartialSuccessNoDuplicates(t *testing.T) {
	r, m := masterFixture(t)
	r.masterStatus("Rm__c")
	rule := tasking("Both", "Call")
	rule.Timed = []workflow.TimeTrigger{after("", 1, "Hours")}
	installTasks(r.binDB, "Account", []workflow.Task{ownerTask("Call")}, rule)
	installTasks(r.binDB, "Rd__c", []workflow.Task{ownerTask("Call")}, rule)
	t.Cleanup(resetSlotsForTest)
	RegisterSlot(StageAfterSaveFlows, "Account", func(_ context.Context, _ *Automation, row SlotRow) error {
		if row.New("Name") == "bad" {
			return invalid("CANNOT_EXECUTE_FLOW_TRIGGER", "refused")
		}
		return nil
	})
	if err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		ctx, a := tx.Automation(ctx)
		results, err := a.SaveBatch(ctx, ModeSystem, "Account", []BatchRow{{Data: map[string]any{"Name": "good"}}, {Data: map[string]any{"Name": "bad"}}, {Data: map[string]any{"Name": "good"}}})
		if err != nil || results[0].Err != nil || results[1].Err == nil || results[2].Err != nil {
			t.Fatal(results, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if tasks, items := r.doneAndQueued(""); tasks != 2 || items != 2 {
		t.Fatal("batch", tasks, items)
	}

	r.installRule("Rm__c", "Small", "Total__c > 10", true, false)
	full := r.create("Rm__c", map[string]any{"Name": "full"})
	ctx := BeginUnit(r.ctx)
	attempts, good := 0, ""
	r.do(func(db database) {
		failed, err := RetryChunk(ctx, &unitTx{Tx: db.(pgx.Tx), u: unit(ctx)}, 2, func(ctx context.Context, sp pgx.Tx, skip map[int]error) error {
			attempts++
			tx := &Tx{db: sp, principal: r.p, catalog: *r.p.Catalog}
			for i, data := range []map[string]any{detailAmount(m, "1"), detailAmount(full, "11")} {
				if skip[i] != nil {
					continue
				}
				MarkRow(ctx, i)
				id, err := tx.Create(ctx, "Rd__c", data)
				if err != nil {
					return err
				}
				if i == 0 {
					good = id
				}
			}
			return tx.EndUnit(ctx)
		})
		if err != nil || len(failed) != 1 || failed[1] == nil || attempts != 2 {
			t.Fatal(failed, attempts, err)
		}
	})
	if tasks, items := r.doneAndQueued(good); tasks != 1 || items != 1 {
		t.Fatal("chunk", tasks, items)
	}
	if tasks, items := r.doneAndQueued(""); tasks != 3 || items != 3 {
		t.Fatal("the refused row left something", tasks, items)
	}
}

// A master's own save that is refused takes its tasks and items back, and the
// other masters keep theirs.
func TestWorkflowMasterRefusedLeavesNothing(t *testing.T) {
	r, good := masterFixture(t)
	bad := r.create("Rm__c", map[string]any{"Name": "bad"})
	fine, refused := tasking("Fine", "Call"), tasking("Refused", "Missing")
	fine.Formula, fine.Trigger, fine.Timed = "Total__c > 0", "onCreateOrTriggeringUpdate", []workflow.TimeTrigger{after("", 1, "Hours")}
	refused.Formula, refused.Trigger = "Total__c > 10", "onCreateOrTriggeringUpdate"
	missing := ownerTask("Missing")
	missing.AssignedToType, missing.AssignedTo = "user", "nobody@example.invalid"
	installTasks(r.binDB, "Rm__c", []workflow.Task{ownerTask("Call"), missing}, fine, refused)
	ctx := BeginUnit(r.ctx)
	r.do(func(db database) {
		tx := &Tx{db: &unitTx{Tx: db.(pgx.Tx), u: unit(ctx)}, principal: r.p, catalog: *r.p.Catalog}
		for i, data := range []map[string]any{detailAmount(good, "1"), detailAmount(bad, "11")} {
			MarkRow(ctx, i)
			if _, err := tx.Create(ctx, "Rd__c", data); err != nil {
				t.Fatal(err)
			}
		}
		var chunk *ChunkError
		if err := tx.EndChunk(ctx); !errors.As(err, &chunk) || len(chunk.Failures) != 1 || chunk.Failures[0].ID != bad {
			t.Fatal(err)
		}
	})
	if tasks, items := r.doneAndQueued(bad); tasks != 0 || items != 0 {
		t.Fatal("refused master", tasks, items)
	}
	if tasks, items := r.doneAndQueued(good); tasks != 1 || items != 1 {
		t.Fatal("good master", tasks, items)
	}
}

// A due date is a calendar date: Santiago has no midnight on September 6.
func TestWorkflowTaskDueDateAtClockChange(t *testing.T) {
	b := queueFixture(t)
	if _, err := b.pool.Exec(b.ctx, "UPDATE sc_catalog.settings SET time_zone_sid_key='America/Santiago' WHERE tenant_id=$1", b.p.Tenant); err != nil {
		t.Fatal(err)
	}
	same, later := ownerTask("A"), ownerTask("B")
	same.OffsetField, later.OffsetField, later.DueOffset = "Day__c", "Day__c", 3
	installTasks(b, "Account", []workflow.Task{same, later}, tasking("Call", "A", "B"))
	id := b.create("Account", map[string]any{"Name": "Ac", "Day__c": "2026-09-06"})
	rows := b.query(b.p, "SELECT ActivityDate FROM Task WHERE WhatId='"+id+"' ORDER BY Subject")
	if len(rows) != 2 || rows[0]["ActivityDate"] != "2026-09-06" || rows[1]["ActivityDate"] != "2026-09-09" {
		t.Fatal(rows)
	}
}

// Items follow the record as the automation of a created task leaves it.
func TestWorkflowTaskAutomationWritesRecord(t *testing.T) {
	b := queueFixture(t)
	rule := tasking("Both", "A", "B")
	rule.Formula, rule.Timed = `Name <> "stop"`, []workflow.TimeTrigger{after("Day__c", 0, "Days")}
	installTasks(b, "Account", []workflow.Task{ownerTask("A"), ownerTask("B")}, rule)
	t.Cleanup(resetSlotsForTest)
	RegisterSlot(StageAfterTriggers, "Task", func(ctx context.Context, a *Automation, row SlotRow) error {
		id := row.New("WhatId").(string)
		account, err := a.StoredRecord(ctx, "Account", id)
		if err != nil {
			return err
		}
		switch account["Name"] {
		case "delete":
			return a.Delete(ctx, ModeSystem, "Account", id)
		case "move":
			_, err = a.Save(ctx, ModeSystem, "Account", id, map[string]any{"Day__c": "2030-03-01"})
		case "end":
			_, err = a.Save(ctx, ModeSystem, "Account", id, map[string]any{"Name": "stop"})
		}
		return err
	})
	for name, want := range map[string][]string{"keep": {"2030-02-01 08:00:00"}, "move": {"2030-03-01 08:00:00"}, "end": nil, "delete": nil} {
		b.wantQueued(b.create("Account", map[string]any{"Name": name, "Day__c": "2030-02-01"}), want...)
	}
}

type userQueryDB struct {
	database
	n int
}

func (d *userQueryDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if strings.HasPrefix(sql, "SELECT id FROM sc_setup.users") || strings.HasPrefix(sql, "SELECT is_active FROM sc_setup.users") {
		d.n++
	}
	return d.database.QueryRow(ctx, sql, args...)
}

// A named assignee is looked up once for the records of a chunk. The next
// chunk, which may follow a change of the user, looks again.
func TestWorkflowTaskAssigneeOnce(t *testing.T) {
	b := ruleFixture(t)
	other := testUserID("005000000000AW5")
	b.leadUser(other)
	task := ownerTask("Call")
	task.AssignedToType, task.AssignedTo = "user", leadUsername(other)
	again := task
	again.Name = "Again"
	installTasks(b, "Account", []workflow.Task{task, again}, tasking("Call", "Call", "Again"))
	ctx := BeginUnit(b.ctx)
	b.do(func(db database) {
		counted := &userQueryDB{database: db}
		save := func() (int, error) {
			counted.n = 0
			_, err := create(ctx, counted, b.p, "Account", map[string]any{"Name": "Ac"})
			return counted.n, err
		}
		for _, want := range []int{2, 0} { // the name, and whether the user is active
			if n, err := save(); err != nil || n != want {
				t.Fatal("queries of users", n, want, err)
			}
		}
		if _, err := db.Exec(ctx, "UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1 AND id=$2", b.p.Tenant, other); err != nil {
			t.Fatal(err)
		}
		unit(ctx).resetChunk()
		_, err := save()
		wantCode(t, err, "INVALID_CROSS_REFERENCE_KEY")
	})
	if n := b.count("SELECT count(*) FROM "+b.object("Task").TableSQL()+" WHERE tenant_id=$1 AND owner_id=$2", other); n < 4 {
		t.Fatal("tasks", n)
	}
}

// A checked assignee is trusted only until a setup write or a rollback: the
// next task for that user is checked again, the engine's own and one its
// automation saves.
func TestWorkflowTaskAssigneeForgotten(t *testing.T) {
	b := ruleFixture(t)
	t.Cleanup(resetSlotsForTest)
	other := testUserID("005000000000AW6")
	b.leadUser(other)
	task := ownerTask("Call")
	task.AssignedToType, task.AssignedTo = "user", leadUsername(other)
	installTasks(b, "Account", []workflow.Task{task}, tasking("Call", "Call"))
	ctx := BeginUnit(b.ctx)
	setActive := func(ctx context.Context, db database, active bool) {
		t.Helper()
		if _, err := setupWrite(ctx, db, b.p, "update", "User", other, map[string]any{"IsActive": active}); err != nil {
			t.Fatal(err)
		}
	}
	account := func(db database) error {
		_, err := create(ctx, db, b.p, "Account", map[string]any{"Name": "Ac"})
		return err
	}
	var nested error
	b.do(func(db database) {
		if err := account(db); err != nil || !unit(ctx).ownsTasks(other) {
			t.Fatal("the assignee isn't kept", err)
		}
		setActive(ctx, db, false)
		wantCode(t, account(db), "INVALID_CROSS_REFERENCE_KEY")
		setActive(ctx, db, true)

		unit(ctx).workflowDefinitions.assignees = map[string]string{leadUsername(other): other}
		sp, err := (&unitTx{Tx: db.(pgx.Tx), u: unit(ctx)}).Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := sp.Rollback(ctx); err != nil || unit(ctx).ownsTasks(other) {
			t.Fatal("the assignee survived a rollback", err)
		}

		done := false
		RegisterSlot(StageAfterTriggers, "Task", func(ctx context.Context, a *Automation, row SlotRow) error {
			if done {
				return nil
			}
			done = true
			setActive(ctx, a.db, false)
			_, nested = a.Save(ctx, ModeSystem, "Task", "", map[string]any{"Subject": "Nested", "OwnerId": other})
			return nil
		})
		if err := account(db); err != nil {
			t.Fatal(err)
		}
	})
	wantCode(t, nested, "INVALID_CROSS_REFERENCE_KEY")
}
