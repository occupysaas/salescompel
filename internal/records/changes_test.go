package records

import (
	"reflect"
	"sort"
	"testing"
	"time"

	"salescompel/internal/metadata"
)

// changeFixture is a tenant created ten days ago whose accounts carry the
// given SystemModstamp offsets from base, set in SQL: no test waits for time.
type changeFixture struct {
	b    *binDB
	base time.Time
	ids  []string
}

func newChangeFixture(t *testing.T, stamps ...time.Duration) changeFixture {
	t.Helper()
	b := newBinDB(t)
	if _, err := b.pool.Exec(b.ctx, "UPDATE sc_catalog.settings SET created_at=now()-interval '10 days' WHERE tenant_id=$1", b.p.Tenant); err != nil {
		t.Fatal(err)
	}
	f := changeFixture{b: b, base: time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Hour)}
	for i, d := range stamps {
		id := b.create("Account", map[string]any{"Name": "Change " + string(rune('A'+i))})
		if _, err := b.pool.Exec(b.ctx, "UPDATE public.accounts SET system_modstamp=$3 WHERE tenant_id=$1 AND id=$2", b.p.Tenant, id, f.base.Add(d)); err != nil {
			t.Fatal(err)
		}
		f.ids = append(f.ids, id)
	}
	return f
}

func (f changeFixture) updated(p Principal, object string, start, end time.Time) (ids []string, latest time.Time, err error) {
	f.b.t.Helper()
	err = f.b.binTx(p, func(t *Tx) (e error) { ids, latest, e = t.Updated(f.b.ctx, object, start, end); return })
	return
}

type deletedResult struct {
	records        []DeletedRecord
	earliest, last time.Time
}

func (f changeFixture) deleted(p Principal, object string, start, end time.Time) (r deletedResult, err error) {
	f.b.t.Helper()
	err = f.b.binTx(p, func(t *Tx) (e error) {
		r.records, r.earliest, r.last, e = t.Deleted(f.b.ctx, object, start, end)
		return
	})
	return
}

func sortedCopy(s []string) []string { c := append([]string(nil), s...); sort.Strings(c); return c }

// D30-16: live rows in [start, end], ascending; the range compares on whole
// seconds (D30-08), so a stamp 999 ms after the end second is still in.
func TestUpdatedRange(t *testing.T) {
	f := newChangeFixture(t, 0, 999*time.Millisecond, time.Second, 90*time.Second, -time.Hour)
	// ids[0] and ids[1] are in the second of base, ids[2] a second later.
	got, latest, err := f.updated(f.b.p, "Account", f.base, f.base)
	if err != nil || len(got) != 0 {
		t.Fatalf("start == end: %v %v, want none", got, err)
	}
	got, _, err = f.updated(f.b.p, "Account", f.base, f.base.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if want := sortedCopy(f.ids[:3]); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	got, _, _ = f.updated(f.b.p, "Account", f.base.Add(-2*time.Hour), f.base.Add(-time.Hour))
	if !reflect.DeepEqual(got, []string{f.ids[4]}) {
		t.Fatalf("got %v, want the stamp at -1h", got)
	}
	// End in the past: latestDateCovered is end cut to the minute (D30-19).
	_, latest, _ = f.updated(f.b.p, "Account", f.base, f.base.Add(4*time.Minute+30*time.Second))
	if want := f.base.Add(4 * time.Minute); !latest.Equal(want) {
		t.Fatalf("latestDateCovered %v, want %v", latest, want)
	}
	// End in the future: capped at now, cut to the minute.
	_, latest, _ = f.updated(f.b.p, "Account", f.base, time.Now().Add(48*time.Hour))
	if latest.Second() != 0 || latest.After(time.Now()) || time.Since(latest) > 10*time.Minute {
		t.Fatalf("latestDateCovered %v for an end in the future", latest)
	}
}

func TestUpdatedLeavesOutDeletedAndSetupObjects(t *testing.T) {
	f := newChangeFixture(t, 0, time.Second)
	f.b.mustRemove("Account", f.ids[1])
	got, _, err := f.updated(f.b.p, "Account", f.base.Add(-time.Minute), f.base.Add(time.Hour))
	if err != nil || !reflect.DeepEqual(got, []string{f.ids[0]}) {
		t.Fatalf("got %v %v, want the live account only", got, err)
	}
	// D30-18: an object that is not replicable answers an empty list.
	got, _, err = f.updated(f.b.p, "Profile", f.base, f.base.Add(time.Hour))
	if err != nil || len(got) != 0 {
		t.Fatalf("Profile: %v %v", got, err)
	}
	if _, _, err = f.updated(f.b.p, "Nope__c", f.base, f.base.Add(time.Hour)); !isAPIError(err, 404, "NOT_FOUND") {
		t.Fatalf("unknown object: %v", err)
	}
}

// D30-18: the 30-day rule is checked first, then the replication date.
func TestChangeRangeErrors(t *testing.T) {
	f := newChangeFixture(t)
	now := time.Now()
	cases := []struct {
		start time.Time
		msg   string
	}{
		{now.Add(-31 * 24 * time.Hour), "startDate cannot be more than 30 days ago"},
		{now.Add(-11 * 24 * time.Hour), "startDate before org replication enabled date"},
	}
	for _, c := range cases {
		_, _, err := f.updated(f.b.p, "Account", c.start, now)
		if !isAPIError(err, 400, "INVALID_REPLICATION_DATE") || err.(*APIError).Message != c.msg {
			t.Fatalf("start %v: %v, want %q", c.start, err, c.msg)
		}
		if _, err = f.deleted(f.b.p, "Account", c.start, now); !isAPIError(err, 400, "INVALID_REPLICATION_DATE") {
			t.Fatalf("deleted start %v: %v", c.start, err)
		}
	}
	// Both before the creation time: the 30-day rule wins.
	if _, err := f.b.pool.Exec(f.b.ctx, "UPDATE sc_catalog.settings SET created_at=now()-interval '40 days' WHERE tenant_id=$1", f.b.p.Tenant); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.updated(f.b.p, "Account", now.Add(-35*24*time.Hour), now); err == nil || err.(*APIError).Message != cases[0].msg {
		t.Fatalf("got %v", err)
	}
	if _, _, err := f.updated(f.b.p, "Account", now.Add(-29*24*time.Hour), now); err != nil {
		t.Fatal("a start within 30 days and after creation is accepted", err)
	}
}

// D30-17: roots and cascaded rows, in range and within 15 days, ascending.
func TestDeletedListsRootsAndCascadedRows(t *testing.T) {
	f := newChangeFixture(t)
	b := f.b
	account := b.create("Account", map[string]any{"Name": "Root"})
	contact := b.create("Contact", map[string]any{"LastName": "Child", "AccountId": account})
	old := b.create("Account", map[string]any{"Name": "Old"})
	live := b.create("Account", map[string]any{"Name": "Live"})
	b.mustRemove("Account", account)
	b.mustRemove("Account", old)
	stamp := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Second)
	if _, err := b.pool.Exec(b.ctx, "UPDATE sc_bin.accounts SET deleted_date=$3 WHERE tenant_id=$1 AND delete_root=$2", b.p.Tenant, account, stamp.Add(250*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, err := b.pool.Exec(b.ctx, "UPDATE sc_bin.contacts SET deleted_date=$3 WHERE tenant_id=$1 AND delete_root=$2", b.p.Tenant, account, stamp.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	b.age(old, 16, "Account")
	if _, err := b.pool.Exec(b.ctx, "UPDATE sc_catalog.settings SET created_at=now()-interval '25 days' WHERE tenant_id=$1", b.p.Tenant); err != nil {
		t.Fatal(err)
	}
	// The range reaches back past the aged-out delete: only the retention
	// keeps it out.
	start, end := time.Now().Add(-20*24*time.Hour), stamp.Add(time.Hour)

	r, err := f.deleted(b.p, "Account", start, end)
	if err != nil {
		t.Fatal(err)
	}
	if want := []DeletedRecord{{account, stamp.Add(250 * time.Millisecond)}}; !equalDeleted(r.records, want) {
		t.Fatalf("accounts %+v, want %+v (not %s, aged out; not %s, live)", r.records, want, old, live)
	}
	if want := time.Now().UTC().Add(-25 * 24 * time.Hour).Truncate(time.Minute); r.earliest.Sub(want).Abs() > 2*time.Minute || r.earliest.Second() != 0 {
		t.Fatalf("earliestDateAvailable %v, want about %v", r.earliest, want)
	}
	if want := end.Truncate(time.Minute); !r.last.Equal(want) {
		t.Fatalf("latestDateCovered %v, want %v", r.last, want)
	}
	r, err = f.deleted(b.p, "Contact", start, end)
	if err != nil || len(r.records) != 1 || r.records[0].ID != contact {
		t.Fatalf("the cascaded contact is listed: %+v %v", r.records, err)
	}
	// A range that misses the delete time lists nothing.
	if r, _ = f.deleted(b.p, "Account", stamp.Add(10*time.Minute), end); len(r.records) != 0 {
		t.Fatalf("out of range: %+v", r.records)
	}
	if r, _ = f.deleted(b.p, "Profile", start, end); len(r.records) != 0 {
		t.Fatalf("Profile: %+v", r.records)
	}
}

func equalDeleted(a, b []DeletedRecord) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || !a[i].DeletedDate.Equal(b[i].DeletedDate) {
			return false
		}
	}
	return true
}

// Only records the caller could see are listed, live or deleted.
func TestChangesRespectSharing(t *testing.T) {
	f := newChangeFixture(t, 0)
	b := f.b
	gone := b.create("Account", map[string]any{"Name": "Gone"})
	b.mustRemove("Account", gone)
	private := b.standardUser("005000000000031AAA", map[string]string{"Account": metadata.AccessNone})
	start, end := f.base.Add(-time.Hour), time.Now().Add(time.Hour)
	if got, _, err := f.updated(private, "Account", start, end); err != nil || len(got) != 0 {
		t.Fatalf("updated for a user without access: %v %v", got, err)
	}
	r, err := f.deleted(private, "Account", time.Now().Add(-time.Hour), end)
	if err != nil || len(r.records) != 0 {
		t.Fatalf("deleted for a user without access: %+v %v", r.records, err)
	}
	if got, _, _ := f.updated(b.p, "Account", start, end); len(got) != 1 {
		t.Fatalf("admin: %v", got)
	}
	r, _ = f.deleted(b.p, "Account", time.Now().Add(-time.Hour), end)
	if len(r.records) != 1 || r.records[0].ID != gone {
		t.Fatalf("admin deleted: %+v", r.records)
	}
}
