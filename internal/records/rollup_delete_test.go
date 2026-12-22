package records

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

// junction gives e two master-detail fields, field (to a) and B__c (to b),
// and Amount__c, Number(18,0); b gets Count__c and Sum__c of Amount__c over
// e's B__c. Each custom object of a, b and e that the catalog lacks is
// created first; a and b may be standard objects.
func (r *rollupDB) junction(e, field, a, b string) {
	r.t.Helper()
	var objects []string
	for _, name := range []string{a, b, e} {
		if _, err := r.p.Catalog.Object(name); err != nil && strings.HasSuffix(name, "__c") {
			objects = append(objects, name)
		}
	}
	r.customObjects(objects, []metadata.FieldInput{
		{Object: e, Name: field, Label: strings.TrimSuffix(field, "__c"), Type: "MasterDetail", ReferenceTo: a},
		{Object: e, Name: "B__c", Label: "B", Type: "MasterDetail", ReferenceTo: b},
		{Object: e, Name: "Amount__c", Label: "Amount", Type: "Number", Precision: 18, Scale: 0},
	})
	count, sum := rollupInput(b, "Count__c", e, "count", ""), rollupInput(b, "Sum__c", e, "sum", "Amount__c")
	count.Summary.ForeignKey, sum.Summary.ForeignKey = "B__c", "B__c"
	r.rollups(count, sum)
}

// junctionData is a junction row's values: field names a, B__c names b.
func junctionData(field, a, b, amount string) map[string]any {
	return map[string]any{"Name": "j", field: a, "B__c": b, "Amount__c": json.Number(amount)}
}

// expectRollups asserts Count__c and Sum__c of the record id of object.
func (r *rollupDB) expectRollups(object, id, count, sum string) {
	r.t.Helper()
	if got := r.textOf(object, "Count__c", id); got != count {
		r.t.Errorf("%s Count__c = %s, want %s", object, got, count)
	}
	if got := r.textOf(object, "Sum__c", id); got != sum {
		r.t.Errorf("%s Sum__c = %s, want %s", object, got, sum)
	}
}

// lockStatement is one statement lockRollupMasters issued, or, with table
// "hook", the delete hook running.
type lockStatement struct {
	table, strength string
	ids             []string
}

// traceLocks records every roll-up lock statement until the test ends.
func traceLocks(t *testing.T) *[]lockStatement {
	t.Helper()
	var got []lockStatement
	rollupLockTrace = func(table, strength string, ids []string) {
		got = append(got, lockStatement{table, strength, slices.Clone(ids)})
	}
	t.Cleanup(func() { rollupLockTrace = nil })
	return &got
}

// withDeleteHook registers a BeforeDelete hook for object until the test
// ends, then restores what was registered before.
func withDeleteHook(t *testing.T, object string, fn func(context.Context, database, Principal, string) error) {
	t.Helper()
	old, had := hooks[object]
	registerHook(object, Hook{BeforeDelete: fn, Load: LoadKeep})
	t.Cleanup(func() {
		if had {
			hooks[object] = old
		} else {
			delete(hooks, object)
		}
	})
}

func TestRollupDeleteDetail(t *testing.T) {
	r := newRollupDB(t)
	// A tenant without roll-ups: a delete, cascade included, takes no
	// roll-up lock.
	got := traceLocks(t)
	read := onceAfterRead(t, func() {})
	account := r.create("Account", map[string]any{"Name": "plain"})
	r.create("Contact", map[string]any{"LastName": "plain", "AccountId": account})
	r.mustRemove("Account", account)
	if len(*got) != 0 || *read {
		t.Fatalf("a delete without roll-ups ran the roll-up step: locks %v, read %v", *got, *read)
	}
	rollupLockTrace, rollupAfterRead = nil, nil

	r.movable("Rm__c", "Rd__c")
	r.rollups(rollupInput("Rm__c", "Count__c", "Rd__c", "count", ""), rollupInput("Rm__c", "Sum__c", "Rd__c", "sum", "Amount__c"))
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	d := r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("10")})
	r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("5")})
	r.mustRemove("Rd__c", d)
	r.expectValues(m, map[string]string{"Count__c": "1", "Sum__c": "5"})
}

func TestRollupDeleteMasterJunction(t *testing.T) {
	r := newRollupDB(t)
	r.junction("Je__c", "A__c", "Ja__c", "Jb__c")
	a := r.create("Ja__c", map[string]any{"Name": "a"})
	a2 := r.create("Ja__c", map[string]any{"Name": "a2"})
	b := r.create("Jb__c", map[string]any{"Name": "b"})
	e1 := r.create("Je__c", junctionData("A__c", a, b, "10"))
	e2 := r.create("Je__c", junctionData("A__c", a, b, "5"))
	r.create("Je__c", junctionData("A__c", a2, b, "1"))
	r.expectRollups("Jb__c", b, "3", "16")
	r.mustRemove("Ja__c", a)
	if r.live("Je__c", e1) || r.live("Je__c", e2) {
		t.Fatal("the junction rows under the deleted master remain")
	}
	r.expectRollups("Jb__c", b, "1", "1")
}

// A → detail D (Master__c to A) → junction E (D__c to D, B__c to B):
// deleting A reaches E through D, and B is calculated.
func TestRollupDeleteNestedCascade(t *testing.T) {
	r := newRollupDB(t)
	r.masterDetail("Na__c", "Nd__c")
	r.junction("Ne__c", "D__c", "Nd__c", "Nb__c")
	a := r.create("Na__c", map[string]any{"Name": "a"})
	a2 := r.create("Na__c", map[string]any{"Name": "a2"})
	d := r.detailRow("Nd__c", a, nil)
	d2 := r.detailRow("Nd__c", a2, nil)
	b := r.create("Nb__c", map[string]any{"Name": "b"})
	e := r.create("Ne__c", junctionData("D__c", d, b, "10"))
	r.create("Ne__c", junctionData("D__c", d, b, "4"))
	r.create("Ne__c", junctionData("D__c", d2, b, "1"))
	r.expectRollups("Nb__c", b, "3", "15")
	r.mustRemove("Na__c", a)
	if r.live("Nd__c", d) || r.live("Ne__c", e) {
		t.Fatal("the cascade left rows behind")
	}
	r.expectRollups("Nb__c", b, "1", "1")
}

// TestRollupDeleteJunctionChanged (Review Focus 2): a junction row under the
// root and another master C arrives between the delete's unlocked read and
// its locks. C was never locked, so the delete fails and nothing is deleted.
func TestRollupDeleteJunctionChanged(t *testing.T) {
	r := newRollupDB(t)
	r.junction("Je__c", "A__c", "Ja__c", "Jb__c")
	a := r.create("Ja__c", map[string]any{"Name": "a"})
	b := r.create("Jb__c", map[string]any{"Name": "b"})
	c := r.create("Jb__c", map[string]any{"Name": "c"})
	e1 := r.create("Je__c", junctionData("A__c", a, b, "10"))
	var e2 string
	fired := onceAfterRead(t, func() { e2 = r.create("Je__c", junctionData("A__c", a, c, "5")) })
	err := r.remove("Ja__c", a)
	if !*fired {
		t.Fatal("the delete never reached the seam")
	}
	expectMasterMoved(t, err)
	if !r.live("Ja__c", a) || !r.live("Je__c", e1) || !r.live("Je__c", e2) {
		t.Fatal("the failed delete removed rows")
	}
	r.expectRollups("Jb__c", b, "1", "10")
	r.expectRollups("Jb__c", c, "1", "5")

	// A root with no junction row at the preview: the delete has no master to
	// lock, yet a row that arrives under it and c still fails the delete.
	a3 := r.create("Ja__c", map[string]any{"Name": "a3"})
	var e3 string
	fired = onceAfterRead(t, func() { e3 = r.create("Je__c", junctionData("A__c", a3, c, "7")) })
	err = r.remove("Ja__c", a3)
	if !*fired {
		t.Fatal("the delete of a3 never reached the seam")
	}
	expectMasterMoved(t, err)
	if !r.live("Ja__c", a3) || !r.live("Je__c", e3) {
		t.Fatal("the failed delete of a3 removed rows")
	}
	r.expectRollups("Jb__c", c, "2", "12")
}

// TestRollupDeleteJunctionConcurrent (Review Focus 2): one transaction writes
// a junction row under B and a surviving A2 and stays open; the delete of A
// waits for B, then both end and B is right.
//
// The lock order sorts objects of one level by the table. Custom tables are
// "sc_records"."o_<random id>", so two custom objects sort at random; a
// standard Account ("public"."accounts") sorts before every custom table. So
// A as Account puts the root's FOR UPDATE before B's lock, and B as Account
// puts it after. The test checks that order before it runs.
func TestRollupDeleteJunctionConcurrent(t *testing.T) {
	for _, tc := range []struct {
		name      string
		a, b      string
		rootFirst bool
	}{
		{"root sorts before B", "Account", "Jb__c", true},
		{"root sorts after B", "Ja__c", "Account", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRollupDB(t)
			r.junction("Je__c", "A__c", tc.a, tc.b)
			a := r.create(tc.a, map[string]any{"Name": "a"})
			a2 := r.create(tc.a, map[string]any{"Name": "a2"})
			b := r.create(tc.b, map[string]any{"Name": "b"})
			if got := lockBefore(masterRef{Object: r.object(tc.a), ID: a}, masterRef{Object: r.object(tc.b), ID: b}); got != tc.rootFirst {
				t.Fatalf("the root sorts before B: %v, want %v", got, tc.rootFirst)
			}
			e1 := r.create("Je__c", junctionData("A__c", a, b, "10"))
			writer := r.openTx()
			if _, err := create(r.ctx, writer, r.p, "Je__c", junctionData("A__c", a2, b, "5")); err != nil {
				t.Fatal(err)
			}
			pid, done := r.goTx(func(ctx context.Context, db database) error {
				return deleteRecord(ctx, db, r.p, tc.a, a)
			})
			r.waitBlocked(pid, done)
			if err := writer.Commit(r.ctx); err != nil {
				t.Fatal(err)
			}
			if err := r.awaitDone(done); err != nil {
				t.Fatal("delete:", err)
			}
			if r.live(tc.a, a) || r.live("Je__c", e1) {
				t.Fatal("the delete left rows behind")
			}
			r.expectRollups(tc.b, b, "1", "5")
		})
	}
}

// TestRollupDeleteUpdateSameRow (Review Focus 8): an update and a delete of
// one detail row end without deadlock, in either order, and the master's
// value leaves the deleted row out.
func TestRollupDeleteUpdateSameRow(t *testing.T) {
	r := rollupWriteFixture(t)
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	d1 := r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("10")})
	d2 := r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("5")})
	r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("1")})

	// The update first: the delete waits for the master, then counts.
	upd := r.openTx()
	if err := update(r.ctx, upd, r.p, "Rd__c", d1, map[string]any{"Amount__c": json.Number("30")}); err != nil {
		t.Fatal(err)
	}
	pid, done := r.goTx(func(ctx context.Context, db database) error {
		return deleteRecord(ctx, db, r.p, "Rd__c", d1)
	})
	r.waitBlocked(pid, done)
	if err := upd.Commit(r.ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.awaitDone(done); err != nil {
		t.Fatal("delete after the update:", err)
	}
	r.expectValues(m, map[string]string{"Count__c": "2", "Sum__c": "6"})

	// The delete first: the update waits for the master, then finds the row
	// gone. Its re-read of the row's masters sees no row, so it locks nothing
	// more; its UPDATE changes no row and update() answers as for any PATCH
	// of a record in the bin: 404 ENTITY_IS_DELETED (D30-13).
	del := r.openTx()
	if err := deleteRecord(r.ctx, del, r.p, "Rd__c", d2); err != nil {
		t.Fatal(err)
	}
	pid, done = r.goTx(func(ctx context.Context, db database) error {
		return update(ctx, db, r.p, "Rd__c", d2, map[string]any{"Amount__c": json.Number("50")})
	})
	r.waitBlocked(pid, done)
	if err := del.Commit(r.ctx); err != nil {
		t.Fatal(err)
	}
	err := r.awaitDone(done)
	var api *APIError
	if !errors.As(err, &api) || api.Status != 404 || api.Code != "ENTITY_IS_DELETED" {
		t.Fatalf("update after the delete: %v, want 404 ENTITY_IS_DELETED", err)
	}
	r.expectValues(m, map[string]string{"Count__c": "1", "Sum__c": "1"})
}

// TestRollupDeleteLockOrder (Review Focus 8): the lock step locks the root's
// masters and the surviving masters, then the root, whose object is a level
// below them, all before the delete hook runs. The hook is a BeforeDelete registered for the
// root's object for this test only.
func TestRollupDeleteLockOrder(t *testing.T) {
	r := newRollupDB(t)
	r.masterDetail("Lm__c", "Ld__c")
	r.junction("Le__c", "D__c", "Ld__c", "Lb__c")
	r.rollups(rollupInput("Lm__c", "Count__c", "Ld__c", "count", ""))
	m := r.create("Lm__c", map[string]any{"Name": "m"})
	d := r.detailRow("Ld__c", m, nil)
	b := r.create("Lb__c", map[string]any{"Name": "b"})
	r.create("Le__c", junctionData("D__c", d, b, "3"))

	got := traceLocks(t)
	withDeleteHook(t, "Ld__c", func(context.Context, database, Principal, string) error {
		*got = append(*got, lockStatement{table: "hook"})
		return nil
	})
	r.mustRemove("Ld__c", d)

	want := []lockStatement{
		{r.object("Lm__c").TableSQL(), "FOR NO KEY UPDATE", []string{m}},
		{r.object("Lb__c").TableSQL(), "FOR NO KEY UPDATE", []string{b}},
	}
	sort.Slice(want, func(i, j int) bool { return want[i].table < want[j].table })
	want = append(want, lockStatement{r.object("Ld__c").TableSQL(), "FOR UPDATE", []string{d}}, lockStatement{table: "hook"})
	if len(*got) < len(want) || !reflect.DeepEqual((*got)[:len(want)], want) {
		t.Fatalf("lock statements and hook\n got %v\nwant %v, then fx.run's", *got, want)
	}
	if count := r.textOf("Lm__c", "Count__c", m); count != "0" {
		t.Errorf("Lm__c Count__c = %s, want 0", count)
	}
	r.expectRollups("Lb__c", b, "0", "0")
}

// TestRollupDeleteRootMoved: the root detail row moves to another master
// between the delete's unlocked read and its locks; the delete fails and
// nothing is deleted.
func TestRollupDeleteRootMoved(t *testing.T) {
	r := rollupWriteFixture(t)
	m1 := r.create("Rm__c", map[string]any{"Name": "one"})
	m2 := r.create("Rm__c", map[string]any{"Name": "two"})
	d := r.detailRow("Rd__c", m1, map[string]any{"Amount__c": json.Number("10")})
	fired := onceAfterRead(t, func() { r.update("Rd__c", d, map[string]any{"Master__c": m2}) })
	err := r.remove("Rd__c", d)
	if !*fired {
		t.Fatal("the delete never reached the seam")
	}
	expectMasterMoved(t, err)
	if !r.live("Rd__c", d) {
		t.Fatal("the failed delete removed the row")
	}
	if got := r.textOf("Rd__c", "Master__c", d); got != m2 {
		t.Fatalf("master %s, want %s", got, m2)
	}
	r.expectValues(m1, map[string]string{"Count__c": "0", "Sum__c": "0"})
	r.expectValues(m2, map[string]string{"Count__c": "1", "Sum__c": "10"})
}

// TestRollupDeleteTwiceAtOnce: two deletes of one detail row. The second
// waits for the master, then finds the row gone and answers as before the
// roll-up step: 404 ENTITY_IS_DELETED (D30-13), not 409.
func TestRollupDeleteTwiceAtOnce(t *testing.T) {
	r := rollupWriteFixture(t)
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	d := r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("10")})
	r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("5")})
	first := r.openTx()
	if err := deleteRecord(r.ctx, first, r.p, "Rd__c", d); err != nil {
		t.Fatal(err)
	}
	pid, done := r.goTx(func(ctx context.Context, db database) error {
		return deleteRecord(ctx, db, r.p, "Rd__c", d)
	})
	r.waitBlocked(pid, done)
	if err := first.Commit(r.ctx); err != nil {
		t.Fatal(err)
	}
	err := r.awaitDone(done)
	var api *APIError
	if !errors.As(err, &api) || api.Status != 404 || api.Code != "ENTITY_IS_DELETED" {
		t.Fatalf("second delete: %v, want 404 ENTITY_IS_DELETED", err)
	}
	r.expectValues(m, map[string]string{"Count__c": "1", "Sum__c": "5"})
}

// TestRollupDeletePlanMissingRoot: a root missing at the unlocked read (a
// restore not yet committed) still gets a plan, so a root that is live by
// the time cascadeSet locks it fails the delete in collect instead of
// leaving its master stale.
func TestRollupDeletePlanMissingRoot(t *testing.T) {
	r := rollupWriteFixture(t)
	m := r.create("Rm__c", map[string]any{"Name": "m"})
	gone := r.detailRow("Rd__c", m, nil)
	live := r.detailRow("Rd__c", m, nil)
	r.mustRemove("Rd__c", gone)
	tx := r.openTx()
	rd, err := beginRollupDelete(r.ctx, tx, r.p, r.object("Rd__c"), gone, nil)
	if err != nil || rd == nil {
		t.Fatalf("plan for a missing root: %v, %v; want a plan", rd, err)
	}
	// The locked set as cascadeSet would return it had the root come back:
	// a live row under m, which the plan never locked.
	expectMasterMoved(t, rd.collect(r.ctx, tx, r.p, binSet{"Rd__c": {live}}, &cascadeEffects{}))
}
