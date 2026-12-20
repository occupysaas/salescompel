package records

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// processItem is an item as these tests state it: a process, its version, the
// wait's event and the due time.
func processItem(version, path, due string) ScheduledItem {
	item := ScheduledItem{Kind: "process", DefinitionID: "process", VersionID: version, PathName: path, RecordID: "A"}
	if due != "" {
		item.DueAt, _ = time.Parse(time.DateOnly, due)
	}
	return item
}

func (b *binDB) queueProcess(items ...ScheduledItem) {
	b.t.Helper()
	b.do(func(db database) {
		if err := b.automation(db).QueueProcessItems(b.ctx, queueNow, items); err != nil {
			b.t.Fatal(err)
		}
	})
}

func (b *binDB) automation(db database) *Automation {
	return &Automation{db: db, principal: b.p, unit: unit(BeginUnit(b.ctx))}
}

func (b *binDB) sql(query string, args ...any) {
	b.t.Helper()
	if _, err := b.pool.Exec(b.ctx, query, append([]any{b.p.Tenant}, args...)...); err != nil {
		b.t.Fatal(err)
	}
}

// wantProcessItems compares "version path state due", sorted.
func (b *binDB) wantProcessItems(want ...string) {
	b.t.Helper()
	rows, err := b.pool.Query(b.ctx, `SELECT concat_ws(' ',version_id,path_name,state,coalesce(to_char(due_at AT TIME ZONE 'UTC','YYYY-MM-DD'),'parked'))
 FROM sc_flow.scheduled_items WHERE tenant_id=$1 ORDER BY 1`, b.p.Tenant)
	if err != nil {
		b.t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		b.t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		b.t.Fatalf("items = %q, want %q", got, want)
	}
}

func TestProcessQueueCancels(t *testing.T) {
	b := ruleFixture(t)
	other, record := processItem("v1", "W.One", "2031-01-01"), processItem("v1", "W.One", "2031-01-01")
	other.DefinitionID, record.RecordID = "other", "B"
	b.queueProcess(processItem("v1", "W.One", "2031-01-01"), processItem("v2", "W.Two", ""), processItem("v2", "W2.One", "2031-01-01"), processItem("v2", "X.W", "2031-01-01"), other, record)
	// A lease doesn't protect an item from an edit. A failure stays for Setup to show.
	b.sql("UPDATE sc_flow.scheduled_items SET state='running',lease_owner='w',lease_until=now() WHERE tenant_id=$1 AND path_name='W.One' AND record_id='A' AND definition_id='process'")
	b.queueProcess(processItem("v0", "W.Old", "2031-01-01"))
	b.sql("UPDATE sc_flow.scheduled_items SET state='failed' WHERE tenant_id=$1 AND version_id='v0'")
	b.do(func(db database) {
		a := b.automation(db)
		if err := a.CancelProcessWaits(b.ctx, "process", "A", nil); err != nil {
			t.Fatal(err)
		}
		if err := a.CancelProcessWaits(b.ctx, "process", "A", []string{"W"}); err != nil {
			t.Fatal(err)
		}
	})
	b.wantProcessItems("v0 W.Old failed 2031-01-01", "v1 W.One pending 2031-01-01", "v1 W.One pending 2031-01-01", "v2 W2.One pending 2031-01-01", "v2 X.W pending 2031-01-01")
}

func TestProcessQueueRetimes(t *testing.T) {
	b := ruleFixture(t)
	b.queueProcess(processItem("v1", "W.Lease", "2031-01-01"), processItem("v1", "W.Park", "2031-01-01"), processItem("v1", "W.Failed", "2031-01-01"))
	b.sql("UPDATE sc_flow.scheduled_items SET state='running',lease_owner='w',lease_until=now(),attempts=2,reclaims=1,last_error='x' WHERE tenant_id=$1 AND path_name='W.Lease'")
	b.sql("UPDATE sc_flow.scheduled_items SET state='failed' WHERE tenant_id=$1 AND path_name='W.Failed'")
	b.do(func(db database) {
		a := b.automation(db)
		items, err := a.WaitingProcessItems(b.ctx, "A")
		if err != nil || len(items) != 2 {
			t.Fatal(items, err)
		}
		for _, item := range items {
			if item.DefinitionID != "process" || item.VersionID != "v1" {
				t.Fatal(item)
			}
			due := map[string]time.Time{"W.Lease": queueNow}[item.PathName]
			if err := a.RetimeProcessItem(b.ctx, item, queueNow, due); err != nil {
				t.Fatal(err)
			}
		}
	})
	b.wantProcessItems("v1 W.Failed failed 2031-01-01", "v1 W.Lease pending 2030-01-02", "v1 W.Park pending parked")
	// The worker that leased the item no longer owns it.
	if n := b.count(`SELECT count(*) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND path_name='W.Lease'
 AND lease_owner IS NULL AND lease_until IS NULL AND attempts=0 AND reclaims=0 AND last_error IS NULL`); n != 1 {
		t.Fatal("the lease or its failures survived the new date")
	}
}

// A worker locks the item and then the record, and a save the other way round.
// The save must pass over the locked item, not wait for it.
func TestProcessQueuePassesLockedItem(t *testing.T) {
	b := ruleFixture(t)
	b.queueProcess(processItem("v1", "W.One", "2031-01-01"), processItem("v1", "W.Two", "2031-01-01"))
	worker, err := b.pool.Begin(b.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Rollback(b.ctx)
	// The state a failed run leaves before it commits: a pending retry.
	if _, err := worker.Exec(b.ctx, "UPDATE sc_flow.scheduled_items SET attempts=1 WHERE tenant_id=$1 AND path_name='W.One'", b.p.Tenant); err != nil {
		t.Fatal(err)
	}
	b.do(func(db database) {
		// Reached only by a save that waits for the worker.
		if _, err := db.Exec(b.ctx, "SET LOCAL lock_timeout='20s'"); err != nil {
			t.Fatal(err)
		}
		a := b.automation(db)
		items, err := a.WaitingProcessItems(b.ctx, "A")
		if err != nil || len(items) != 1 || items[0].PathName != "W.Two" {
			t.Fatal(items, err)
		}
		if err := a.CancelProcessWaits(b.ctx, "process", "A", []string{"W"}); err != nil {
			t.Fatal(err)
		}
		if err := a.QueueProcessItems(b.ctx, queueNow, []ScheduledItem{processItem("v2", "W.One", "2032-01-01")}); err != nil {
			t.Fatal(err)
		}
	})
	if err := worker.Commit(b.ctx); err != nil {
		t.Fatal(err)
	}
	b.wantProcessItems("v1 W.One pending 2031-01-01", "v2 W.One pending 2032-01-01")
	// Only the newest of the two follows later edits, so that one date never
	// makes both due. The next wait or cancellation removes both.
	b.do(func(db database) {
		a := b.automation(db)
		items, err := a.WaitingProcessItems(b.ctx, "A")
		if err != nil || len(items) != 1 || items[0].VersionID != "v2" {
			t.Fatal(items, err)
		}
		if err := a.CancelProcessWaits(b.ctx, "process", "A", []string{"W"}); err != nil {
			t.Fatal(err)
		}
	})
	b.wantProcessItems()
}

func TestProcessQueueRunningItem(t *testing.T) {
	b := ruleFixture(t)
	b.queueProcess(processItem("v1", "W.One", "2030-01-01"), processItem("v1", "W.Two", "2031-01-01"))
	b.sql("UPDATE sc_flow.scheduled_items SET state='running',lease_owner='w' WHERE tenant_id=$1 AND path_name='W.One'")
	ctx := WithRunningProcess(b.ctx, "process", "W.One", map[string]bool{"A": true})
	b.do(func(db database) {
		a := b.automation(db)
		items, err := a.WaitingProcessItems(ctx, "A")
		if err != nil || len(items) != 1 || items[0].PathName != "W.Two" {
			t.Fatal("the running item is the worker's:", items, err)
		}
		if err := a.CancelProcessWaits(ctx, "process", "A", []string{"W"}); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			item ScheduledItem
			now  time.Time
			ok   bool
		}{
			{processItem("v1", "W.One", "2030-01-03"), time.Date(2030, 1, 3, 0, 0, 0, 0, time.UTC), false},
			{processItem("v1", "W.One", "2030-01-01"), queueNow, false},
			{processItem("v1", "W.One", "2030-01-03"), queueNow, true},
			{processItem("v1", "W.One", ""), queueNow, true},
			{processItem("v1", "W.Two", "2030-01-01"), queueNow, true},
			{ScheduledItem{Kind: "process", DefinitionID: "process", VersionID: "v1", PathName: "W.One", RecordID: "B", DueAt: queueNow}, queueNow, true},
			{ScheduledItem{Kind: "process", DefinitionID: "other", VersionID: "v1", PathName: "W.One", RecordID: "A", DueAt: queueNow}, queueNow, true},
		} {
			err := a.QueueProcessItems(ctx, tc.now, []ScheduledItem{tc.item})
			var api *APIError
			if tc.ok != (err == nil) || !tc.ok && (!errors.As(err, &api) || api.Code != "SELF_RESCHEDULING_ASYNC_PATH") {
				t.Fatal(fmt.Sprint(tc.item), err)
			}
		}
	})
	if n := b.count("SELECT count(*) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND path_name='W.One' AND state='running'"); n != 1 {
		t.Fatal("a save took the running item from its worker")
	}
}

// A stage numbers its runs before the first one starts, and runs that begin
// meanwhile can use up the limit.
func TestProcessRunNumberedBeforeLimit(t *testing.T) {
	a := &Automation{unit: unit(BeginUnit(t.Context()))}
	outer := startTestProcess(t, a, "process", "A")
	for range 6 {
		if !outer.Admitted() {
			t.Fatal("refused a run below the limit")
		}
		startTestProcess(t, a, "process", "A").Count()
	}
	if outer.Admitted() {
		t.Fatal("a run numbered earlier went past the limit")
	}
}
