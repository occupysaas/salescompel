package schedule

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/records"
	"salescompel/internal/soql"
)

// Review Focus 1: an edit between the claim and the run, or during the run. A
// save holds the record and passes over a locked item; it never waits for one.

func TestProcessCancelWhileLeased(t *testing.T) {
	leave := map[string]any{"LastName": "left"}
	for _, tc := range []struct {
		name, left string
		edit       map[string]any
	}{
		{"cancel", "false", leave},
		{"move", "state='pending' AND lease_owner IS NULL AND due_at='2040-03-01 00:00:00+00'", map[string]any{"Birthdate": "2040-03-01"}},
		{"park", "state='pending' AND lease_owner IS NULL AND due_at IS NULL", map[string]any{"Birthdate": nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := processProbe(t, processFlow(false, logRecord, "One"))
			id := f.contact("edited", "2040-01-01")
			kept := f.contact("kept", "2040-01-01")
			groups := f.claimed("w")
			f.edit(id, tc.edit)
			f.runGroups("w", groups)
			f.tasks(1, "kept")
			f.items(0, "record_id=$2", kept)
			want := 1
			if tc.left == "false" {
				want = 0
			}
			f.items(want, "true")
			f.items(want, tc.left)
		})
	}
}

// The save has the item when the worker comes for it. The worker waits for the
// save and then finds the item gone or moved.
func TestProcessCancelBeforeItemLock(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit map[string]any
		want int
	}{{"cancel", map[string]any{"LastName": "left"}, 0}, {"move", map[string]any{"Birthdate": "2040-03-01"}, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			f := processProbe(t, processFlow(false, logRecord, "One"))
			id := f.contact("edited", "2040-01-01")
			done := make(chan error, 1)
			g := f.claimed("w")[0]
			var began atomic.Bool
			f.save(func(tx *records.Tx) error {
				if err := tx.Update(t.Context(), "Contact", id, tc.edit); err != nil {
					return err
				}
				_, a := tx.Automation(t.Context())
				pid, err := blocking(t.Context(), a.FlowTx())
				if err != nil {
					return err
				}
				f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, run func(*records.Tx) error) error {
					began.Store(true)
					return f.Within(ctx, tenant, user, run)
				})
				go func() { done <- f.w.processGuarded(t.Context(), f.tenant, "w", g.key, g.items) }()
				if err := f.waitsFor(pid, done); err != nil {
					return err
				}
				// Waiting there would keep the batch's other items locked.
				if !began.Load() {
					return errors.New("renewing the lease waits for the save")
				}
				return nil
			})
			must(t, <-done)
			f.tasks(0, "")
			f.items(tc.want, "true")
			f.items(tc.want, "state='pending' AND due_at='2040-03-01 00:00:00+00'")
		})
	}
}

// The actions are done but not committed. The save finishes first, as if it
// came after the run.
func TestProcessEditWhileItemLocked(t *testing.T) {
	for name, edit := range map[string]map[string]any{"cancel": {"LastName": "left"}, "move": {"Birthdate": "2040-03-01"}} {
		t.Run(name, func(t *testing.T) {
			f := processProbe(t, processFlow(false, logRecord, "One"))
			id := f.contact("before", "2040-01-01")
			f.afterRun(func(context.Context) error {
				return f.saveErr(func(tx *records.Tx) error { return tx.Update(t.Context(), "Contact", id, edit) })
			})
			f.turn(true)
			f.tasks(1, "before")
			f.items(0, "true")
		})
	}
}

// The save holds the record before the worker locks the item, and the action
// updates that record. The save records the cancellation without waiting and
// the worker's source check rolls back the action.
func TestProcessEditAgainstAction(t *testing.T) {
	f := processProbe(t, processFlow(false, updateContact("Later", "Description", "<stringValue>acted</stringValue>", ""), "One"))
	id := f.contact("edited", "2040-01-01")
	done := make(chan error, 1)
	g := f.claimed("w")[0]
	f.save(func(tx *records.Tx) error {
		_, a := tx.Automation(t.Context())
		o, err := a.Object("Contact")
		if err != nil {
			return err
		}
		// As far as a save that has not reached its processes yet.
		if _, err := a.FlowTx().Exec(t.Context(), "SELECT FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", f.tenant, id); err != nil {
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
	f.use(func(tx *records.Tx) error {
		rs, err := tx.Query(t.Context(), "SELECT LastName,Description FROM Contact", soql.Options{})
		if err == nil && (rs.TotalSize != 1 || rs.Records[0]["LastName"] != "left" || rs.Records[0]["Description"] != "edited") {
			return fmt.Errorf("contacts = %v", rs.Records)
		}
		return err
	})
	f.items(0, "true")
}

// runWhileLocked runs two claimed items and calls edit with the first one's
// record once the worker has locked that item but not begun its actions.
func (f *processFixture) runWhileLocked(edit func(record string) error) (err error) {
	f.t.Helper()
	ctx := f.t.Context()
	g := f.claimed("w")[0]
	if len(g.items) != 2 {
		f.t.Fatal(g)
	}
	done := make(chan error, 1)
	// The worker locks in the order of the ids, so holding the second item
	// stops it right after it locks the first.
	must(f.t, pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND id=(SELECT max(id) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND kind='process') FOR UPDATE", f.tenant); err != nil {
			return err
		}
		var record string
		if err := tx.QueryRow(ctx, "SELECT record_id FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND kind='process' ORDER BY id LIMIT 1", f.tenant).Scan(&record); err != nil {
			return err
		}
		pid, err := blocking(ctx, tx)
		if err != nil {
			return err
		}
		go func() { done <- f.w.processGuarded(ctx, f.tenant, "w", g.key, g.items) }()
		if err := f.waitsFor(pid, done); err != nil {
			return err
		}
		return edit(record)
	}))
	if err = <-done; err != nil {
		// As RunOnce does.
		must(f.t, f.w.scoped(ctx, f.tenant, func(tx pgx.Tx) error { return releaseItems(ctx, tx, f.tenant, "w", g.items, err, f.now) }))
	}
	return err
}

// A save that finds the item locked can't cancel it, so the run must not act on
// what that save stored. The worker reads the record before it locks the item.
func TestProcessPassedOverEditUnseen(t *testing.T) {
	f := processProbe(t, processFlow(false, logRecord, "One"))
	f.contact("before", "2040-01-01")
	f.contact("before", "2040-01-01")
	must(t, f.runWhileLocked(func(record string) error {
		return f.saveErr(func(tx *records.Tx) error {
			return tx.Update(t.Context(), "Contact", record, map[string]any{"LastName": "left", "Description": "after"})
		})
	}))
	f.total("Task WHERE Subject='before'", 2)
	f.items(0, "true")
}

// twin queues a replacement of the one item, as a save does that passed over
// it: the save cancels nothing and queues the event again.
func (f *processFixture) twin(due time.Time) {
	f.t.Helper()
	f.sql(`INSERT INTO sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at,pending_slot,created_at)
 SELECT tenant_id,'0SI00000000FRESHAA',kind,definition_id,$3,path_name,record_id,run_as,$2,'0SI00000000FRESHAA',clock_timestamp() FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND kind='process'`, due, f.version)
}

func TestProcessItemReplaced(t *testing.T) {
	probe := func(t *testing.T, newVersion bool) *processFixture {
		f := processProbe(t, processFlow(false, logRecord, "One"))
		f.contact("once", "2040-01-01")
		if newVersion {
			f.deploy(processFlow(false, createLater("Task", "Subject", "<stringValue>newer</stringValue>"), "One"))
		}
		return f
	}
	t.Run("one batch", func(t *testing.T) {
		f := probe(t, false)
		f.twin(f.now)
		f.turn(true)
		f.tasks(1, "once")
		f.items(0, "true")
	})
	for _, reversed := range []bool{false, true} {
		t.Run(fmt.Sprintf("two versions, reversed=%t", reversed), func(t *testing.T) {
			f := probe(t, true)
			f.twin(f.now)
			groups := f.claimed("w")
			if len(groups) != 2 {
				t.Fatal(groups)
			}
			if reversed {
				groups[0], groups[1] = groups[1], groups[0]
			}
			f.runGroups("w", groups)
			f.tasks(1, "newer")
			f.items(0, "true")
		})
	}
	t.Run("claimed before the newer is due", func(t *testing.T) {
		f := probe(t, true)
		f.twin(f.now.Add(time.Hour))
		f.turn(true)
		f.tasks(0, "")
		f.items(1, "id='0SI00000000FRESHAA'")
	})
	t.Run("waiting for its retry", func(t *testing.T) {
		f := probe(t, true)
		f.twin(f.now)
		f.sql("UPDATE sc_flow.scheduled_items SET due_at=$2,attempts=1 WHERE tenant_id=$1 AND kind='process' AND id<>'0SI00000000FRESHAA'", f.now.Add(time.Hour))
		f.turn(true)
		f.tasks(1, "newer")
		// The newer one is gone, but it took the old one with it.
		f.items(0, "true")
	})
	t.Run("out of reclaims", func(t *testing.T) {
		f := probe(t, false)
		f.sql("UPDATE sc_flow.scheduled_items SET state='running',lease_owner='gone',lease_until=$2,reclaims=$3 WHERE tenant_id=$1 AND kind='process'", f.now, MaxReclaims)
		f.twin(f.now.Add(time.Hour))
		f.turn(true)
		f.items(1, "true")
		f.items(1, "state='pending'")
	})
}

// A save leaves the criteria and another meets them again while the worker has
// the old item. When that run fails, only the new item may be left.
func TestProcessItemReplacedWhileRunning(t *testing.T) {
	for _, crash := range []bool{false, true} {
		t.Run(fmt.Sprintf("crash=%t", crash), func(t *testing.T) {
			f := processProbe(t, processFlow(false, needsDescription, "One"))
			f.contact(nil, "2040-01-01")
			f.contact(nil, "2040-01-01")
			if crash {
				f.afterRun(func(context.Context) error { return errors.New("storage failed") })
			}
			var edited string
			err := f.runWhileLocked(func(record string) error {
				edited = record
				for _, name := range []string{"left", "go"} {
					if err := f.saveErr(func(tx *records.Tx) error {
						return tx.Update(t.Context(), "Contact", record, map[string]any{"LastName": name, "Birthdate": "2040-02-01"})
					}); err != nil {
						return err
					}
				}
				return nil
			})
			if crash != (err != nil) {
				t.Fatal(err)
			}
			f.items(2, "true") // the other record's item waits for its retry
			f.items(1, "record_id=$2 AND state='pending' AND attempts=0 AND reclaims=0 AND due_at='2040-02-01 00:00:00+00'", edited)
		})
	}
}

// One worker is at the old item when another comes to run its replacement. The
// second waits, so that nothing the first leaves outlives the replacement.
func TestProcessItemReplacedAcrossWorkers(t *testing.T) {
	f := processProbe(t, processFlow(false, logRecord, "One"))
	f.contact("once", "2040-01-01")
	old := f.claimed("a")
	f.twin(f.now)
	fresh := f.claimed("b")
	done := make(chan error, 1)
	other := f.w
	started := false
	f.w.Records = withinFunc(func(ctx context.Context, tenant, user string, run func(*records.Tx) error) error {
		return f.Within(ctx, tenant, user, func(tx *records.Tx) error {
			_, a := tx.Automation(ctx)
			pid, err := blocking(ctx, a.FlowTx())
			if err != nil {
				return err
			}
			if _, err := a.FlowTx().Exec(ctx, "SELECT FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND id=$2 FOR UPDATE", tenant, old[0].items[0].id); err != nil {
				return err
			}
			started = true
			go func() { done <- other.processGuarded(ctx, tenant, "b", fresh[0].key, fresh[0].items) }()
			if err := f.waitsFor(pid, done); err != nil {
				return err
			}
			return run(tx) // it sees that it was replaced
		})
	})
	f.runGroups("a", old)
	if !started {
		t.Fatal("the old item's run never began")
	}
	must(t, <-done)
	f.tasks(1, "once")
	f.items(0, "true")
}
