package schedule

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/records"
)

func (f *processFixture) contactsWhere(want int, where string) {
	f.t.Helper()
	var n int
	must(f.t, f.pool.QueryRow(f.t.Context(), "SELECT count(*) FROM public.contacts WHERE tenant_id=$1 AND "+where, f.tenant).Scan(&n))
	if n != want {
		f.t.Fatalf("contacts where %s = %d, want %d", where, n, want)
	}
}

func appendDescription(next string) string {
	return updateContact("Later", "Description", "<stringValue>{!current.Description}!</stringValue>", next)
}

func logThenAppend() string {
	return strings.Replace(logRecord, "</recordCreates>", connect("Append")+"</recordCreates>", 1) + updateContact("Append", "Description", "<stringValue>{!current.Description}!</stringValue>", "")
}

func countExecution(next string) string {
	return strings.Replace(logRecord, "<name>Later</name>", "<name>Logged</name>"+connect(next), 1)
}

// Each call opens a user transaction before the worker reads its source, and
// commits it only once the action has reached the existing record lock.
func (f *processFixture) editDuringRun(edit func(*records.Tx) error, repeat bool) *records.Outcomes {
	f.t.Helper()
	log := new(records.Outcomes)
	f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, run func(*records.Tx) error) error {
		return f.Within(records.WithOutcomes(ctx, log), tenant, user, func(tx *records.Tx) error {
			if !repeat && f.units.Load() > 1 {
				return run(tx)
			}
			ready := make(chan int, 1)
			done := make(chan error, 1)
			workerDone := make(chan error, 1)
			go func() {
				done <- f.saveErr(func(writer *records.Tx) error {
					if err := edit(writer); err != nil {
						return err
					}
					_, a := writer.Automation(ctx)
					pid, err := blocking(ctx, a.FlowTx())
					if err != nil {
						return err
					}
					ready <- pid
					return f.waitsFor(pid, workerDone)
				})
			}()
			select {
			case <-ready:
			case err := <-done:
				return fmt.Errorf("edit before action: %v", err)
			}
			err := run(tx)
			workerDone <- err
			if userErr := <-done; userErr != nil {
				return userErr
			}
			return err
		})
	})
	return log
}

func TestProcessEventPreservesCommittedSourceDescription(t *testing.T) {
	f := processProbe(t, processFlow(false, logThenAppend(), "One"))
	id := f.contact("old", "2040-01-01")
	log := f.editDuringRun(func(tx *records.Tx) error {
		return tx.Update(t.Context(), "Contact", id, map[string]any{"Description": "new"})
	}, false)
	f.turn(true)
	f.contactsWhere(1, "description='new!'")
	f.tasks(1, "new")
	f.items(0, "true")
	if f.units.Load() != 2 || len(log.Failures()) != 0 {
		t.Fatalf("transactions=%d, failures=%v", f.units.Load(), log.Failures())
	}
}

// Stop the worker after it reads both records and locks the first item. A
// committed edit to that record must replay the whole batch.
func TestBusyProcessSourcePreservesUserEdit(t *testing.T) {
	f := processProbe(t, processFlow(false, logThenAppend(), "One"))
	f.contact("old", "2040-01-01")
	f.contact("other", "2040-01-01")
	must(t, f.runWhileLocked(func(record string) error {
		return f.saveErr(func(tx *records.Tx) error {
			return tx.Update(t.Context(), "Contact", record, map[string]any{"Description": "new"})
		})
	}))
	f.contactsWhere(1, "description='new!'")
	f.total("Task WHERE Subject='new'", 1)
	f.total("Task", 2)
	f.items(0, "true")
	if f.units.Load() != 2 {
		t.Fatalf("transactions=%d, want two", f.units.Load())
	}
}

func TestProcessSourceEditCancelsWaitingAction(t *testing.T) {
	f := processProbe(t, processFlow(false, logThenAppend(), "One"))
	id := f.contact("old", "2040-01-01")
	g := f.claimed("w")[0]
	done := make(chan error, 1)
	f.save(func(tx *records.Tx) error {
		_, a := tx.Automation(t.Context())
		o, err := a.Object("Contact")
		if err != nil {
			return err
		}
		if _, err = a.FlowTx().Exec(t.Context(), "SELECT FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", f.tenant, id); err != nil {
			return err
		}
		pid, err := blocking(t.Context(), a.FlowTx())
		if err != nil {
			return err
		}
		go func() { done <- f.w.processGuarded(t.Context(), f.tenant, "w", g.key, g.items) }()
		if err := f.waitsFor(pid, done); err != nil {
			return err
		}
		return tx.Update(t.Context(), "Contact", id, map[string]any{"LastName": "left"})
	})
	must(t, <-done)
	f.contactsWhere(1, "last_name='left' AND description='old'")
	f.tasks(0, "")
	f.items(0, "true")
}

func TestProcessSourceTwoUpdatesInSameTransaction(t *testing.T) {
	later := appendDescription("Again") + updateContact("Again", "Phone", "<stringValue>twice</stringValue>", "Logged") + countExecution("")
	f := processProbe(t, processFlow(false, later, "One"))
	f.contact("old", "2040-01-01")
	f.turn(true)
	f.contactsWhere(1, "description='old!' AND phone='twice'")
	f.tasks(1, "old")
	f.items(0, "true")
	if f.units.Load() != 1 {
		t.Fatalf("transactions=%d, want one", f.units.Load())
	}
}

func TestProcessSourceVersionBypassesFaultConnector(t *testing.T) {
	later := strings.Replace(appendDescription("Logged"), "</recordUpdates>", "<faultConnector><targetReference>Caught</targetReference></faultConnector></recordUpdates>", 1)
	later += countExecution("") + strings.Replace(createLater("Task", "Subject", "<stringValue>caught</stringValue>"), "<name>Later</name>", "<name>Caught</name>", 1)
	f := processProbe(t, processFlow(false, later, "One"))
	id := f.contact("old", "2040-01-01")
	log := f.editDuringRun(func(tx *records.Tx) error {
		return tx.Update(t.Context(), "Contact", id, map[string]any{"Description": "new"})
	}, false)
	f.turn(true)
	f.contactsWhere(1, "description='new!'")
	f.tasks(1, "new")
	f.items(0, "true")
	if len(log.Failures()) != 0 {
		t.Fatal(log.Failures())
	}
}

func TestProcessSourceVersionRerunLimit(t *testing.T) {
	f := processProbe(t, processFlow(false, logThenAppend(), "One"))
	id := f.contact("old", "2040-01-01")
	f.sql("UPDATE sc_flow.scheduled_items SET attempts=2,reclaims=1 WHERE tenant_id=$1 AND kind='process'")
	n := 0
	log := f.editDuringRun(func(tx *records.Tx) error {
		n++
		return tx.Update(t.Context(), "Contact", id, map[string]any{"Description": fmt.Sprint(n)})
	}, true)
	f.turn(true)
	f.tasks(0, "")
	f.items(1, "state='pending' AND attempts=2 AND reclaims=1 AND lease_owner IS NULL AND lease_until IS NULL AND due_at>$2 AND due_at<=$3", f.now, f.now.Add(10*time.Second))
	if f.units.Load() != 4 || len(log.Failures()) != 0 {
		t.Fatalf("transactions=%d, failures=%v", f.units.Load(), log.Failures())
	}
	f.w.Records = f
	f.now = f.now.Add(10 * time.Second)
	f.turn(true)
	f.contactsWhere(1, "description='4!'")
	f.tasks(1, "4")
	f.items(0, "true")
}

// Use the actual worker with the user holding B first. Once the worker waits
// for B, the user writes the worker's source A in the same transaction.
func TestProcessSourceVersionUserCrossRecordSaves(t *testing.T) {
	action := `<recordUpdates><name>Later</name><object>Contact</object><filters><field>LastName</field><operator>EqualTo</operator><value><stringValue>target</stringValue></value></filters><inputAssignments><field>Description</field><value><stringValue>action</stringValue></value></inputAssignments></recordUpdates>`
	f := processProbe(t, processFlow(false, action, "One"))
	source := f.contact("source", "2040-01-01")
	var target string
	f.save(func(tx *records.Tx) (err error) {
		target, err = tx.Create(t.Context(), "Contact", map[string]any{"LastName": "target"})
		return err
	})
	g := f.claimed("w")[0]
	done := make(chan error, 1)
	f.save(func(tx *records.Tx) error {
		if err := tx.Update(t.Context(), "Contact", target, map[string]any{"Description": "user"}); err != nil {
			return err
		}
		_, a := tx.Automation(t.Context())
		pid, err := blocking(t.Context(), a.FlowTx())
		if err != nil {
			return err
		}
		go func() { done <- f.w.processGuarded(t.Context(), f.tenant, "w", g.key, g.items) }()
		if err := f.waitsFor(pid, done); err != nil {
			return err
		}
		return tx.Update(t.Context(), "Contact", source, map[string]any{"Description": "user"})
	})
	must(t, <-done)
	f.contactsWhere(1, "last_name='go' AND description='user'")
	f.contactsWhere(1, "last_name='target' AND description='action'")
	f.items(0, "true")
}

// Two actions with distinct sources write only each other's source.
func TestProcessSourceVersionCrossRecordWorkers(t *testing.T) {
	action := `<recordUpdates><name>Later</name><object>Contact</object><filters><field>LastName</field><operator>EqualTo</operator><value><elementReference>current.Description</elementReference></value></filters><inputAssignments><field>Phone</field><value><stringValue>acted</stringValue></value></inputAssignments></recordUpdates>`
	f := processProbe(t, processFlow(false, action, "One"))
	first := f.contact("go B", "2040-01-01")
	f.edit(first, map[string]any{"LastName": "go A"})
	a := f.claimed("a")[0]
	second := f.contact("go A", "2040-01-01")
	f.edit(second, map[string]any{"LastName": "go B"})
	b := f.claimed("b")[0]
	// Hold each item's lock before the workers start, so both have read
	// their source before either can execute an action.
	ctx := t.Context()
	done := make(chan error, 2)
	must(t, pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND id=ANY($2) FOR UPDATE", f.tenant, []string{a.items[0].id, b.items[0].id}); err != nil {
			return err
		}
		pid, err := blocking(ctx, tx)
		if err != nil {
			return err
		}
		w1, w2 := f.w, f.w
		go func() { done <- w1.processGuarded(ctx, f.tenant, "a", a.key, a.items) }()
		go func() { done <- w2.processGuarded(ctx, f.tenant, "b", b.key, b.items) }()
		deadline, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		for {
			var n int
			if err := f.pool.QueryRow(deadline, "SELECT count(*) FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid))", pid).Scan(&n); err != nil {
				return err
			}
			if n == 2 {
				return nil
			}
			select {
			case err := <-done:
				return fmt.Errorf("worker finished before both read: %v", err)
			case <-deadline.Done():
				return deadline.Err()
			case <-time.After(10 * time.Millisecond):
			}
		}
	}))
	must(t, <-done)
	must(t, <-done)
	f.contactsWhere(2, "phone='acted'")
	f.items(0, "true")
}

// RetryChunk replays healthy rows after undoing their first saves. The
// original source stamp must still be valid when the savepoint rolls back.
func TestProcessSourceVersionSurvivesPartialSavepointRollback(t *testing.T) {
	logged := strings.Replace(needsDescription, "<name>Later</name>", "<name>Account</name>", 1)
	later := updateContact("Later", "Phone", "<stringValue>acted</stringValue>", "Account") + logged
	f := processProbe(t, processFlow(false, later, "One"))
	f.contact(nil, "2040-01-01")
	f.contact("good", "2040-01-01")
	f.turn(true)
	f.contactsWhere(1, "phone='acted'")
	f.total("Account", 1)
	f.items(1, "state='pending' AND attempts=1 AND reclaims=0")
	if f.units.Load() != 1 {
		t.Fatalf("transactions=%d, want one", f.units.Load())
	}
}
