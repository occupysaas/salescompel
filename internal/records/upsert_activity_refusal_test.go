package records

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/metadata"
)

// refusalFixture: a user who owns a Task without a parent, an Opportunity
// the user can't read (its org-wide default is private and an admin owns
// it), and an Account the user reads but can't edit, with an admin's Task.
type refusalFixture struct {
	b *binDB

	user Principal

	task, hiddenOpp, readOnlyTask string
}

func newRefusalFixture(t *testing.T) *refusalFixture {
	t.Helper()
	b := newBinDB(t)
	f := &refusalFixture{b: b}
	f.user = b.standardUser(testUserID("005000000000UR1"), map[string]string{"Opportunity": metadata.AccessNone, "Account": metadata.AccessRead})
	f.task = b.mustCreateAs(f.user, "Task", map[string]any{"Subject": "Mine"})
	f.hiddenOpp = b.create("Opportunity", map[string]any{"Name": "Hidden", "StageName": "Qualify", "CloseDate": "2030-12-31"})
	readOnly := b.create("Account", map[string]any{"Name": "Read only"})
	f.readOnlyTask = b.create("Task", map[string]any{"Subject": "Theirs", "WhatId": readOnly})
	return f
}

// tx begins a request transaction for the fixture's tenant.
func (f *refusalFixture) tx(t *testing.T, ctx context.Context) pgx.Tx {
	t.Helper()
	tx, err := f.b.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", f.b.p.Tenant); err != nil {
		t.Fatal(err)
	}
	return tx
}

// updateAnswer is what a plain update of id with data answers for p.
func (f *refusalFixture) updateAnswer(t *testing.T, p Principal, id string, data map[string]any) error {
	t.Helper()
	err := f.b.attempt(func(db database) error { return update(f.b.ctx, db, p, "Task", id, data) })
	if err == nil {
		t.Fatal("update succeeded")
	}
	return err
}

// sameAnswer asserts got equals want in status, code, message and fields.
func refusalSameAnswer(t *testing.T, name string, got, want error) {
	t.Helper()
	var g, w *APIError
	if !errors.As(got, &g) || !errors.As(want, &w) {
		t.Fatalf("%s: got %v, want %v (API errors)", name, got, want)
	}
	if g.Status != w.Status || g.Code != w.Code || g.Message != w.Message || !slices.Equal(g.Fields, w.Fields) {
		t.Fatalf("%s: got %+v, want %+v", name, g, w)
	}
}

func refusalDeadlock(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "40P01"
}

// An upsert whose parent the caller can't read ends with the update's own
// refusal in the phase before the activity is locked (F48-33). The activity
// is locked by another transaction the whole time; only an upsert that
// waits for that lock reaches the deadline.
func TestUpsertActivityRefusalBeforeLock(t *testing.T) {
	f := newRefusalFixture(t)
	b := f.b
	link := map[string]any{"WhatId": f.hiddenOpp}
	want := f.updateAnswer(t, f.user, f.task, link)
	if api := apiError(t, want); api.Status != 400 || api.Code != "INVALID_CROSS_REFERENCE_KEY" {
		t.Fatalf("update answer %+v", api)
	}
	// The phase that runs before the match is locked returns the refusal.
	b.do(func(db database) {
		_, err := lockUpsertParent(b.ctx, db, f.user, b.object("Task"), true, Field{}, f.task, "", link)
		refusalSameAnswer(t, "parent phase", err, want)
		// No match: the create reports the parent, so the phase lets it pass.
		const unmatched = "00T000000000000AAA"
		if _, err = lockUpsertParent(b.ctx, db, f.user, b.object("Task"), true, Field{}, unmatched, "", link); err != nil {
			t.Fatal("no match:", err)
		}
	})
	holder := f.tx(t, b.ctx)
	if _, err := holder.Exec(b.ctx, "SELECT id FROM "+b.object("Task").TableSQL()+" WHERE tenant_id=$1 AND id=$2 FOR UPDATE", b.p.Tenant, f.task); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
	defer cancel()
	_, _, err := upsertIn(ctx, b.pool, f.user, "Task", "Id", f.task, link)
	refusalSameAnswer(t, "upsert", err, want)
	if err = holder.Rollback(b.ctx); err != nil {
		t.Fatal(err)
	}
	// An upsert that creates still answers as a create does.
	_, createErr := b.createAs(f.user, "Task", map[string]any{"Subject": "New", "WhatId": f.hiddenOpp})
	_, _, err = upsertIn(b.ctx, b.pool, f.user, "Task", "Id", "", map[string]any{"Subject": "New", "WhatId": f.hiddenOpp})
	refusalSameAnswer(t, "creating upsert", err, createErr)
}

// The checks the update makes before its parent check keep their place: an
// activity the caller reads but can't edit answers as the update does.
func TestUpsertActivityRefusalKeepsUpdateOrder(t *testing.T) {
	f := newRefusalFixture(t)
	link := map[string]any{"WhatId": f.hiddenOpp}
	want := f.updateAnswer(t, f.user, f.readOnlyTask, link)
	if api := apiError(t, want); api.Code != "INSUFFICIENT_ACCESS_OR_READONLY" {
		t.Fatalf("update answer %+v", api)
	}
	_, _, err := upsertIn(f.b.ctx, f.b.pool, f.user, "Task", "Id", f.readOnlyTask, link)
	refusalSameAnswer(t, "upsert", err, want)
}

// refusalRaceTx runs fire once, before the first locking query of the transaction
// or of a savepoint begun in it.
type refusalRaceTx struct {
	pgx.Tx
	race *refusalRaceStep
}

type refusalRaceStep struct {
	fired bool
	fire  func(ctx context.Context, tx pgx.Tx) error
}

func (r refusalRaceTx) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := r.Tx.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return refusalRaceTx{tx, r.race}, nil
}

func (r refusalRaceTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if !r.race.fired && strings.Contains(sql, "FOR UPDATE") {
		r.race.fired = true
		if err := r.race.fire(ctx, r.Tx); err != nil {
			return nil, err
		}
	}
	return r.Tx.Query(ctx, sql, args...)
}

// The race of #102 with a refused parent: had the upsert gone on to lock
// the activity, the parent becomes readable (here: the caller now owns it)
// and a parent-side transaction locks the parent, then asks for the
// activity. The update's hook would then lock the parent while holding the
// activity, and one of the two would fail with a deadlock. The upsert must
// end with the refusal instead, before any activity lock.
func TestUpsertActivityRefusalNoDeadlock(t *testing.T) {
	f := newRefusalFixture(t)
	b := f.b
	ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
	defer cancel()
	tasks, opps := b.object("Task").TableSQL(), b.object("Opportunity").TableSQL()
	parentSide := make(chan error, 1)
	step := &refusalRaceStep{fire: func(ctx context.Context, tx pgx.Tx) error {
		if _, err := b.pool.Exec(ctx, "UPDATE "+opps+" SET owner_id=$3 WHERE tenant_id=$1 AND id=$2", b.p.Tenant, f.hiddenOpp, f.user.User); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT id FROM "+tasks+" WHERE tenant_id=$1 AND id=$2 FOR UPDATE", b.p.Tenant, f.task); err != nil {
			return err
		}
		locked := make(chan struct{})
		go func() {
			parentSide <- func() error {
				other, err := b.pool.Begin(ctx)
				if err != nil {
					close(locked)
					return err
				}
				defer other.Rollback(context.Background())
				_, err = other.Exec(ctx, "SELECT id FROM "+opps+" WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", b.p.Tenant, f.hiddenOpp)
				close(locked)
				if err != nil {
					return err
				}
				_, err = other.Exec(ctx, "SELECT id FROM "+tasks+" WHERE tenant_id=$1 AND id=$2 FOR UPDATE", b.p.Tenant, f.task)
				return err
			}()
		}()
		select {
		case <-locked:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	want := f.updateAnswer(t, f.user, f.task, map[string]any{"WhatId": f.hiddenOpp})
	tx := f.tx(t, ctx)
	_, _, err := (&Tx{db: refusalRaceTx{tx, step}, principal: f.user, catalog: *f.user.Catalog}).UpsertBy(ctx, "Task", "Id", f.task, map[string]any{"WhatId": f.hiddenOpp}, nil)
	_ = tx.Rollback(context.Background())
	if step.fired {
		// fire may have stopped before it started the parent side.
		select {
		case other := <-parentSide:
			if refusalDeadlock(other) {
				t.Error("parent side deadlocked:", other)
			}
		case <-ctx.Done():
			t.Error("parent side never answered:", ctx.Err())
		}
	}
	if refusalDeadlock(err) {
		t.Fatal("upsert deadlocked:", err)
	}
	refusalSameAnswer(t, "upsert", err, want)
	if step.fired {
		t.Error("the upsert locked the activity of a refused parent")
	}
}

// Rounds of upserts that move an activity between parents, each racing a
// transaction that locks the parent, then the activity, as a parent move
// does. One parent is hidden. Neither side may ever fail with a deadlock.
func TestUpsertActivityParentRaceRounds(t *testing.T) {
	f := newRefusalFixture(t)
	b := f.b
	parents := []string{
		b.mustCreateAs(f.user, "Opportunity", map[string]any{"Name": "One", "StageName": "Qualify", "CloseDate": "2030-12-31"}),
		b.mustCreateAs(f.user, "Opportunity", map[string]any{"Name": "Two", "StageName": "Qualify", "CloseDate": "2030-12-31"}),
		f.hiddenOpp,
	}
	tasks, opps := b.object("Task").TableSQL(), b.object("Opportunity").TableSQL()
	ctx, cancel := context.WithTimeout(b.ctx, 2*time.Minute)
	defer cancel()
	for round := range 12 {
		parent := parents[round%len(parents)]
		start := make(chan struct{})
		var wg sync.WaitGroup
		var upsertErr, sideErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, _, upsertErr = upsertIn(ctx, b.pool, f.user, "Task", "Id", f.task, map[string]any{"WhatId": parent})
		}()
		go func() {
			defer wg.Done()
			<-start
			sideErr = func() error {
				other, err := b.pool.Begin(ctx)
				if err != nil {
					return err
				}
				defer other.Rollback(context.Background())
				if _, err = other.Exec(ctx, "SELECT id FROM "+opps+" WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", b.p.Tenant, parent); err != nil {
					return err
				}
				if _, err = other.Exec(ctx, "SELECT id FROM "+tasks+" WHERE tenant_id=$1 AND id=$2 FOR UPDATE", b.p.Tenant, f.task); err != nil {
					return err
				}
				return other.Commit(ctx)
			}()
		}()
		close(start)
		wg.Wait()
		if refusalDeadlock(upsertErr) || refusalDeadlock(sideErr) {
			t.Fatalf("round %d: deadlock: upsert %v, parent side %v", round, upsertErr, sideErr)
		}
		if sideErr != nil {
			t.Fatalf("round %d: parent side: %v", round, sideErr)
		}
		switch {
		case parent == f.hiddenOpp:
			if api := apiError(t, upsertErr); api.Code != "INVALID_CROSS_REFERENCE_KEY" {
				t.Fatalf("round %d: hidden parent: %+v", round, api)
			}
		case upsertErr != nil:
			t.Fatalf("round %d: %v", round, upsertErr)
		}
	}
}
