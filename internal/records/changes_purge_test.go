package records

import (
	"context"
	"testing"
	"time"
)

func invalidReplication(t *testing.T, what string, err error) {
	t.Helper()
	if !isAPIError(err, 400, "INVALID_REPLICATION_DATE") {
		t.Fatalf("%s: %v, want INVALID_REPLICATION_DATE", what, err)
	}
}

// D30-19: what Empty Recycle Bin removes cannot be listed any more, so
// earliestDateAvailable moves past its deleted_date and an earlier start is
// refused, not answered with a silent gap.
func TestDeletedEarliestMovesPastEmptiedRecords(t *testing.T) {
	f := newChangeFixture(t)
	b := f.b
	gone, kept := b.create("Account", map[string]any{"Name": "Emptied"}), b.create("Account", map[string]any{"Name": "Kept"})
	b.mustRemove("Account", gone)
	b.mustRemove("Account", kept)
	stamp := time.Now().UTC().Add(-5 * time.Hour).Truncate(time.Second).Add(30 * time.Second)
	if _, err := b.pool.Exec(b.ctx, "UPDATE sc_bin.accounts SET deleted_date=$2 WHERE tenant_id=$1 AND id=$3", b.p.Tenant, stamp, gone); err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(time.Hour)
	before := stamp.Add(-3 * time.Hour)
	if _, err := f.deleted(b.p, "Account", before, end); err != nil {
		t.Fatal("nothing emptied yet:", err)
	}
	if got := b.empty(gone); !got[0].Success {
		t.Fatalf("empty: %+v", got)
	}
	_, err := f.deleted(b.p, "Account", before, end)
	invalidReplication(t, "start before the emptied record's delete time", err)
	// The reported value is the first start that misses nothing that was removed.
	r, err := f.deleted(b.p, "Account", stamp.Add(time.Hour), end)
	if err != nil {
		t.Fatal(err)
	}
	if want := stamp.Add(time.Second); !r.earliest.Equal(want) {
		t.Fatalf("earliestDateAvailable %v, want the second after %v", r.earliest, stamp)
	}
	if _, err = f.deleted(b.p, "Account", r.earliest, end); err != nil {
		t.Fatal("a start equal to earliestDateAvailable is accepted:", err)
	}
	// A record deleted and emptied just now pushes the date at most a second ahead.
	fresh := b.create("Account", map[string]any{"Name": "Fresh"})
	b.mustRemove("Account", fresh)
	if got := b.empty(fresh); !got[0].Success {
		t.Fatalf("empty: %+v", got)
	}
	r, err = f.deleted(b.p, "Account", time.Now().Add(time.Minute), end)
	if err != nil {
		t.Fatal(err)
	}
	if r.earliest.After(time.Now().Add(time.Second)) {
		t.Fatalf("earliestDateAvailable %v is more than a second ahead", r.earliest)
	}
	// Other objects are unaffected, and so is getUpdated.
	if _, err = f.deleted(b.p, "Contact", before, end); err != nil {
		t.Fatal("Contact:", err)
	}
	if _, _, err = f.updated(b.p, "Account", before, end); err != nil {
		t.Fatal("getUpdated:", err)
	}
}

// A purge raises the mark of every object it removed rows of, cascaded rows
// included, to the newest deleted_date it took out.
func TestPurgeRaisesEarliestDateAvailable(t *testing.T) {
	f := newChangeFixture(t)
	b := f.b
	account := b.create("Account", map[string]any{"Name": "Old root"})
	b.create("Contact", map[string]any{"LastName": "Old child", "AccountId": account})
	b.mustRemove("Account", account)
	b.age(account, 16, "Account", "Contact")
	if _, err := b.pool.Exec(b.ctx, "UPDATE sc_catalog.settings SET created_at=now()-interval '25 days' WHERE tenant_id=$1", b.p.Tenant); err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(time.Hour)
	start := time.Now().Add(-24 * 24 * time.Hour)
	if _, err := f.deleted(b.p, "Contact", start, end); err != nil {
		t.Fatal("before the purge:", err)
	}
	b.do(func(db database) {
		if err := purgeBin(b.ctx, db, b.p, 100); err != nil {
			t.Fatal(err)
		}
	})
	for _, object := range []string{"Account", "Contact"} {
		_, err := f.deleted(b.p, object, start, end)
		invalidReplication(t, object+" after the purge", err)
		if _, err = f.deleted(b.p, object, time.Now().Add(-15*24*time.Hour+time.Hour), end); err != nil {
			t.Fatal(object, "start after the purged rows:", err)
		}
	}
}

// D30-19: latestDateCovered stays behind now by the longest a write can be in
// flight, so a change committed later with an earlier stamp is never skipped.
func TestLatestDateCoveredLagsOpenTransactions(t *testing.T) {
	f := newChangeFixture(t)
	id := f.b.create("Account", map[string]any{"Name": "In flight"})
	// A stamp as old as an open transaction may be (SQL-set, no clock wait).
	stamp := time.Now().UTC().Add(-maxTransactionLag / 2)
	if _, err := f.b.pool.Exec(f.b.ctx, "UPDATE public.accounts SET system_modstamp=$3 WHERE tenant_id=$1 AND id=$2", f.b.p.Tenant, id, stamp); err != nil {
		t.Fatal(err)
	}
	_, latest, err := f.updated(f.b.p, "Account", stamp.Add(-time.Hour), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if latest.Second() != 0 || latest.After(time.Now().Add(-maxTransactionLag)) || !latest.Before(stamp) {
		t.Fatalf("latestDateCovered %v: want a minute at or before now-%v and before the stamp %v", latest, maxTransactionLag, stamp)
	}
	r, err := f.deleted(f.b.p, "Account", stamp.Add(-time.Hour), time.Now().Add(time.Hour))
	if err != nil || r.last.After(time.Now().Add(-maxTransactionLag)) {
		t.Fatalf("deleted latestDateCovered %v: %v", r.last, err)
	}
}

// Two Empty Recycle Bin calls on different records that reach the same
// objects in opposite order must not deadlock on the purge marks: the calls
// interleave by channels, so each holds its first object's mark while the
// other asks for it.
func TestEmptyInOppositeObjectOrder(t *testing.T) {
	f := newChangeFixture(t)
	b := f.b
	var accounts, opportunities []string
	for _, n := range []string{"A1", "A2"} {
		id := b.create("Account", map[string]any{"Name": "Order " + n})
		b.mustRemove("Account", id)
		accounts = append(accounts, id)
	}
	for _, n := range []string{"O1", "O2"} {
		id := b.create("Opportunity", map[string]any{"Name": "Order " + n, "StageName": "Qualify", "CloseDate": "2030-12-31"})
		b.mustRemove("Opportunity", id)
		opportunities = append(opportunities, id)
	}
	first, second := make(chan struct{}), make(chan struct{})
	deadline := time.After(30 * time.Second)
	wait := func(c chan struct{}) error {
		select {
		case <-c:
			return nil
		case <-deadline:
			return context.DeadlineExceeded
		}
	}
	empty := func(t *Tx, id string) error {
		out, err := t.EmptyRecycleBin(b.ctx, []string{id})
		if err == nil && !out[0].Success {
			err = out[0].Err
		}
		return err
	}
	errs := make(chan error, 2)
	go func() { // Account, then Opportunity
		errs <- b.binTx(b.p, func(t *Tx) error {
			if err := empty(t, accounts[0]); err != nil {
				return err
			}
			close(first)
			if err := wait(second); err != nil {
				return err
			}
			return empty(t, opportunities[0])
		})
	}()
	go func() { // Opportunity, then Account
		errs <- b.binTx(b.p, func(t *Tx) error {
			if err := wait(first); err != nil {
				return err
			}
			if err := empty(t, opportunities[1]); err != nil {
				return err
			}
			close(second)
			return empty(t, accounts[1])
		})
	}()
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
}
