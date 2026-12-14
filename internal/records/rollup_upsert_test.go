package records

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// upsertDetail runs UpsertBy on Rd__c by Ext__c inside db, as a request's
// transaction would.
func (r *rollupDB) upsertDetail(ctx context.Context, db database, key string, data map[string]any) (string, bool, error) {
	return (&Tx{db: db.(pgx.Tx), principal: r.p, catalog: *r.p.Catalog}).UpsertBy(ctx, "Rd__c", "Ext__c", key, data, nil)
}

// TestRollupWriteUpsertConcurrent (Review Focus 7): an upsert locks the
// matched row's masters before matchKey locks the row. Another transaction
// holds the master and then updates the same row; had the upsert locked the
// row first, the two would deadlock.
func TestRollupWriteUpsertConcurrent(t *testing.T) {
	r := rollupWriteFixture(t)
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	d := r.detailRow("Rd__c", m, map[string]any{"Ext__c": "E1", "Amount__c": json.Number("10")})

	holder := r.holdRow("Rm__c", m, false)
	pid, done := r.goTx(func(ctx context.Context, db database) error {
		id, created, err := r.upsertDetail(ctx, db, "E1", map[string]any{"Amount__c": json.Number("5")})
		if err == nil && (created || id != d) {
			err = fmt.Errorf("upsert gave %s created %v, want an update of %s", id, created, d)
		}
		return err
	})
	r.waitBlocked(pid, done)
	if err := update(r.ctx, holder, r.p, "Rd__c", d, map[string]any{"Amount__c": json.Number("7")}); err != nil {
		t.Fatal("the holder's update:", err)
	}
	if err := holder.Commit(r.ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.awaitDone(done); err != nil {
		t.Fatal("upsert:", err)
	}
	r.expectValues(m, map[string]string{"Count__c": "1", "Sum__c": "5"})

	// An upsert that creates waits for the master the same way.
	holder = r.holdRow("Rm__c", m, false)
	var created bool
	pid, done = r.goTx(func(ctx context.Context, db database) error {
		var err error
		_, created, err = r.upsertDetail(ctx, db, "E2", map[string]any{"Name": "two", "Master__c": m, "Amount__c": json.Number("3")})
		return err
	})
	r.waitBlocked(pid, done)
	if err := holder.Commit(r.ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.awaitDone(done); err != nil || !created {
		t.Fatal("creating upsert:", created, err)
	}
	r.expectValues(m, map[string]string{"Count__c": "2", "Sum__c": "8"})
}

// TestRollupWriteUpsertMoved (Review Focus 7): the matched row moves to
// another master between lockUpsertRollup's read and matchKey. The new master
// was never locked, so the upsert fails and changes nothing.
func TestRollupWriteUpsertMoved(t *testing.T) {
	r := rollupWriteFixture(t)
	m1 := r.create("Rm__c", map[string]any{"Name": "one"})
	m2 := r.create("Rm__c", map[string]any{"Name": "two"})
	d := r.detailRow("Rd__c", m1, map[string]any{"Ext__c": "E1", "Amount__c": json.Number("10")})
	fired := onceAfterRead(t, func() { r.update("Rd__c", d, map[string]any{"Master__c": m2}) })
	_, _, err := r.upsert("Rd__c", "Ext__c", "E1", map[string]any{"Amount__c": json.Number("5")})
	if !*fired {
		t.Fatal("the upsert never reached the seam")
	}
	expectMasterMoved(t, err)
	if got := r.textOf("Rd__c", "Amount__c", d); got != "10" {
		t.Fatalf("amount %s, want 10", got)
	}
	if got := r.textOf("Rd__c", "Master__c", d); got != m2 {
		t.Fatalf("master %s, want %s", got, m2)
	}
	r.expectValues(m1, map[string]string{"Count__c": "0", "Sum__c": "0"})
	r.expectValues(m2, map[string]string{"Count__c": "1", "Sum__c": "10"})
}

// TestRollupWriteUpsertHiddenMaster: an upsert that sends a master the caller
// can't use is never held up by that master's lock (waiting would tell that
// it exists) and gets the same answer as for a missing id, as a create and as
// an update. The matched row's own master is still locked before matchKey.
func TestRollupWriteUpsertHiddenMaster(t *testing.T) {
	r := rollupWriteFixture(t)
	user := r.standardUser(testUserID("005000000000RW2"), map[string]string{"Rm__c": metadata.AccessNone})
	// Private sharing: the user owns m (so E1 is a readable match) and not hidden.
	var m string
	if err := r.attempt(func(db database) (err error) {
		m, err = create(r.ctx, db, user, "Rm__c", map[string]any{"Name": "m"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	r.detailRow("Rd__c", m, map[string]any{"Ext__c": "E1"})
	hidden := r.create("Rm__c", map[string]any{"Name": "hidden"})
	missing, err := recordid.New(hidden[:3])
	if err != nil {
		t.Fatal(err)
	}
	upsertAs := func(ctx context.Context, db database, key, master string) error {
		_, _, err := (&Tx{db: db.(pgx.Tx), principal: user, catalog: *user.Catalog}).UpsertBy(ctx, "Rd__c", "Ext__c", key, map[string]any{"Name": "d", "Master__c": master}, nil)
		return err
	}
	holder := r.holdRow("Rm__c", hidden, true)
	ctx, cancel := context.WithTimeout(r.ctx, rollupRaceDeadline)
	defer cancel()
	var refusal error // the answer for E1, the update case
	for _, key := range []string{"E1", "NEW"} {
		try := func(master string) error {
			return r.attempt(func(db database) error { return upsertAs(ctx, db, key, master) })
		}
		atHidden, atMissing := try(hidden), try(missing)
		if atHidden == nil || !reflect.DeepEqual(atHidden, atMissing) {
			t.Fatalf("upsert %s: hidden master %v, missing master %v", key, atHidden, atMissing)
		}
		if key == "E1" {
			refusal = atHidden
		}
	}
	if err := holder.Rollback(r.ctx); err != nil {
		t.Fatal(err)
	}

	// The refusal still locks the matched row's master first.
	holder = r.holdRow("Rm__c", m, false)
	pid, done := r.goTx(func(ctx context.Context, db database) error { return upsertAs(ctx, db, "E1", hidden) })
	r.waitBlocked(pid, done)
	if err := holder.Commit(r.ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.awaitDone(done); !reflect.DeepEqual(err, refusal) {
		t.Fatalf("upsert with a hidden master after the wait: %v, want %v", err, refusal)
	}
	r.expectValues(m, map[string]string{"Count__c": "1"})
	r.expectValues(hidden, map[string]string{"Count__c": "0"})
}
