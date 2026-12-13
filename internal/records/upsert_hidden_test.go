package records

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/recordid"
)

// hiddenKeyFixture gives a standard user who can't read other users'
// Keyed__c records, one such record with the keys H and (second record) S,
// and the user's own record with the key S.
func hiddenKeyFixture(t *testing.T) (b *binDB, user Principal, hidden, hiddenShared, own string) {
	b = externalKeyFixture(t)
	user = b.standardUser(testUserID("005000000000UP1"), map[string]string{"Keyed__c": metadata.AccessNone})
	hidden = b.create("Keyed__c", map[string]any{"Name": "Hidden", "Key__c": "H"})
	hiddenShared = b.create("Keyed__c", map[string]any{"Name": "Hidden too", "Key__c": "S"})
	if err := b.attempt(func(db database) (err error) {
		own, err = create(b.ctx, db, user, "Keyed__c", map[string]any{"Name": "Own", "Key__c": "S"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return b, user, hidden, hiddenShared, own
}

// F48-14: an upsert neither waits for nor locks a match the caller can't read.
func TestUpsertIgnoresLocksOnHiddenMatches(t *testing.T) {
	b, user, hidden, hiddenShared, own := hiddenKeyFixture(t)
	table := b.object("Keyed__c").TableSQL()
	missing, err := recordid.New(hidden[:3])
	if err != nil {
		t.Fatal(err)
	}
	// Someone else is editing both hidden records for the whole test.
	b.do(func(db database) {
		if _, err := db.Exec(b.ctx, "SELECT id FROM "+table+" WHERE tenant_id=$1 AND id=ANY($2) FOR UPDATE", b.p.Tenant, []string{hidden, hiddenShared}); err != nil {
			t.Fatal(err)
		}
		// Only an upsert that waits for those locks reaches the deadline.
		ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
		defer cancel()
		try := func(field, value string) error {
			_, _, err := upsertIn(ctx, b.pool, user, "Keyed__c", field, value, map[string]any{"Name": "Taken"})
			return err
		}
		var api *APIError
		if err := try("Key__c", "h"); !errors.As(err, &api) || api.Code != "DUPLICATE_VALUE" {
			t.Fatal("hidden match:", err)
		}
		// The one readable match is updated beside the locked hidden one
		// (G48-07); the same Name keeps the check below on every row.
		if id, created, err := upsertIn(ctx, b.pool, user, "Keyed__c", "Key__c", "s", map[string]any{"Name": "Own"}); err != nil || created || id != own {
			t.Fatal("hidden and own match:", id, created, err)
		}
		// The Id of a hidden record answers as an unknown Id does.
		atHidden, atMissing := try("Id", hidden), try("Id", missing)
		if !errors.As(atHidden, &api) || api.Status != 404 || !reflect.DeepEqual(atHidden, atMissing) {
			t.Fatalf("hidden Id: %v, missing Id: %v", atHidden, atMissing)
		}
	})
	for id, name := range map[string]string{hidden: "Hidden", hiddenShared: "Hidden too", own: "Own"} {
		if got := b.fieldValue("Keyed__c", id, "Name"); got != name {
			t.Fatal("changed", got, name)
		}
	}
	if n := b.rowCount("Keyed__c"); n != 3 {
		t.Fatal("rows", n)
	}

	key, err := field(user, "Keyed__c", "Key__c")
	if err != nil {
		t.Fatal(err)
	}
	b.do(func(db database) {
		readable, matches, err := matchKey(b.ctx, db, user, b.object("Keyed__c"), false, key, "S", "s")
		if err != nil || matches != 2 || !reflect.DeepEqual(readable, []string{own}) {
			t.Fatal(readable, matches, err)
		}
		rows, err := b.pool.Query(b.ctx, "SELECT id FROM "+table+" WHERE tenant_id=$1 FOR UPDATE SKIP LOCKED", b.p.Tenant)
		if err != nil {
			t.Fatal(err)
		}
		free, err := pgx.CollectRows(rows, pgx.RowTo[string])
		want := []string{hidden, hiddenShared}
		sort.Strings(free)
		sort.Strings(want)
		if err != nil || !reflect.DeepEqual(free, want) {
			t.Fatal("rows left unlocked", free, want, err)
		}
	})
}

// ownKeyed creates a Keyed__c record the user owns, with the key.
func ownKeyed(t *testing.T, b *binDB, user Principal, name, key string) (id string) {
	t.Helper()
	if err := b.attempt(func(db database) (err error) {
		id, err = create(b.ctx, db, user, "Keyed__c", map[string]any{"Name": name, "Key__c": key})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

// G48-07: a match the caller can't read beside one they can read changes
// nothing: the readable record is updated, with the answer a key without the
// hidden match gets, and the hidden record stays as it was.
func TestUpsertUpdatesReadableMatchBesideHidden(t *testing.T) {
	b, user, _, hiddenShared, own := hiddenKeyFixture(t)
	alone := ownKeyed(t, b, user, "Alone", "T")
	type answer struct {
		id      string
		created bool
		err     error
	}
	try := func(value, name string) answer {
		id, created, err := upsertIn(b.ctx, b.pool, user, "Keyed__c", "Key__c", value, map[string]any{"Name": name})
		return answer{id, created, err}
	}
	plain, mixed := try("t", "Plain"), try("s", "Taken")
	if plain != (answer{alone, false, nil}) {
		t.Fatalf("readable match only: %+v", plain)
	}
	if mixed != (answer{own, false, nil}) {
		t.Fatalf("readable and hidden match: %+v, want as %+v", mixed, plain)
	}
	if got := b.fieldValue("Keyed__c", own, "Name"); got != "Taken" {
		t.Fatal("readable match not updated:", got)
	}
	for id, want := range map[string]string{own: "S", hiddenShared: "S"} {
		if got := b.fieldValue("Keyed__c", id, "Key__c"); got != want {
			t.Fatal("key changed", id, got)
		}
	}
	if got := b.fieldValue("Keyed__c", hiddenShared, "Name"); got != "Hidden too" {
		t.Fatal("hidden match changed:", got)
	}
	if n := b.rowCount("Keyed__c"); n != 4 {
		t.Fatal("rows", n)
	}
}

// G48-07: several readable matches are ambiguous whatever else matches, and
// the answer lists only the readable ones.
func TestUpsertMultipleReadableMatchesBesideHidden(t *testing.T) {
	b, user, _, hiddenShared, own := hiddenKeyFixture(t)
	other := ownKeyed(t, b, user, "Own too", "s")
	_, _, err := upsertIn(b.ctx, b.pool, user, "Keyed__c", "Key__c", "S", map[string]any{"Name": "Taken"})
	want := []string{own, other}
	sort.Strings(want)
	var multi *MultipleMatchError
	if !errors.As(err, &multi) || !reflect.DeepEqual(multi.IDs, want) {
		t.Fatal(err, want)
	}
	for id, name := range map[string]string{own: "Own", other: "Own too", hiddenShared: "Hidden too"} {
		if got := b.fieldValue("Keyed__c", id, "Name"); got != name {
			t.Fatal("changed", id, got)
		}
	}
}

// A share that ends while the upsert waits for the row's lock no longer
// counts: access is judged after the wait.
func TestUpsertChecksAccessAfterLockWait(t *testing.T) {
	b, user, hidden, _, _ := hiddenKeyFixture(t)
	o := b.object("Keyed__c")
	if _, err := b.pool.Exec(b.ctx, `INSERT INTO sc_sharing.shares(tenant_id,id,object_id,record_id,user_or_group_id,access_level)
 VALUES($1,$2,$3,$4,$5,'Edit')`, b.p.Tenant, "02c"+hidden[3:], o.ID, hidden, user.User); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
	defer cancel()
	tx, err := b.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(b.ctx)
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", b.p.Tenant); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	b.do(func(db database) {
		if _, err := db.Exec(ctx, "SELECT id FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=$2 FOR UPDATE", b.p.Tenant, hidden); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, "DELETE FROM sc_sharing.shares WHERE tenant_id=$1 AND record_id=$2", b.p.Tenant, hidden); err != nil {
			t.Fatal(err)
		}
		pid := int32(tx.Conn().PgConn().PID())
		go func() {
			_, _, err := (&Tx{db: tx, principal: user, catalog: *user.Catalog}).UpsertBy(ctx, "Keyed__c", "Key__c", "H", map[string]any{"Name": "Taken"}, nil)
			done <- err
		}()
		for blocked := false; !blocked; time.Sleep(5 * time.Millisecond) {
			select {
			case err := <-done:
				t.Fatal("the upsert did not wait for a readable row:", err)
			default:
			}
			if err := b.pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_locks WHERE pid=$1 AND NOT granted)", pid).Scan(&blocked); err != nil {
				t.Fatal(err)
			}
		}
	})
	var api *APIError
	if err := <-done; !errors.As(err, &api) || api.Code != "DUPLICATE_VALUE" {
		t.Fatal(err)
	}
}

// F48-14: the batch key locks are taken only for a caller whose upserts can
// go on to use them.
func TestLockExternalKeysNeedsAccess(t *testing.T) {
	b := externalKeyFixture(t)
	with := func(a policy.ObjectAccess, key policy.FieldAccess) Principal {
		p := b.p
		p.Perms = policy.Union(policy.PermissionSet{System: policy.SystemPerms{APIEnabled: true},
			Objects: map[string]policy.ObjectAccess{"Keyed__c": a},
			Fields:  map[string]policy.FieldAccess{"Keyed__c.Key__c": key, "Keyed__c.Note__c": {Read: true, Edit: true}}})
		return p
	}
	visible := policy.FieldAccess{Read: true, Edit: true}
	for _, c := range []struct {
		name, object, field string
		p                   Principal
		locks               int
	}{
		{"create", "Keyed__c", "key__c", with(policy.ObjectAccess{Read: true, Create: true}, visible), 2},
		{"edit", "keyed__c", "Key__c", with(policy.ObjectAccess{Read: true, Edit: true}, visible), 2},
		{"read only", "Keyed__c", "Key__c", with(policy.ObjectAccess{Read: true}, visible), 0},
		{"hidden object", "Keyed__c", "Key__c", with(policy.ObjectAccess{}, visible), 0},
		{"hidden key field", "Keyed__c", "Key__c", with(policy.ObjectAccess{Read: true, Create: true, Edit: true}, policy.FieldAccess{}), 0},
		{"no key field", "Keyed__c", "Note__c", with(policy.ObjectAccess{Read: true, Create: true, Edit: true}, visible), 0},
	} {
		if err := b.binTx(c.p, func(tx *Tx) error {
			if err := tx.LockExternalKeys(b.ctx, c.object, c.field, []string{"one", "two", "ONE"}); err != nil {
				return err
			}
			var n int
			if err := tx.db.QueryRow(b.ctx, "SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND pid=pg_backend_pid()").Scan(&n); err != nil {
				return err
			}
			if n != c.locks {
				t.Errorf("%s: %d key locks, want %d", c.name, n, c.locks)
			}
			return nil
		}); err != nil {
			t.Fatal(c.name, err)
		}
	}
}
