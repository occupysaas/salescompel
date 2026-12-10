package load

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestIDMap15And18(t *testing.T) {
	tt := newTestTenant(t)
	run, unlock, err := OpenRun(tt.ctx, tt.pool, tt.tenant, "hash", sfID("00D000000000001"), tt.login, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	source := sfID("001000000000Abc")
	target, other := sfID("001000000000Xyz"), sfID("001000000000Qrs")
	tt.inTx(func(tx pgx.Tx) {
		if err := NewIDMap(run).Put(tt.ctx, tx, source, "Account", target); err != nil {
			t.Fatal(err)
		}
	})
	m := NewIDMap(run) // no cache: the lookup reads the table
	tt.inTx(func(tx pgx.Tx) {
		got, object, ok, err := m.Lookup(tt.ctx, tx, source[:15])
		if err != nil || !ok || got != target || object != "Account" {
			t.Fatalf("15-char lookup: %s %s %v %v", got, object, ok, err)
		}
		if _, _, ok, err = m.Lookup(tt.ctx, tx, sfID("001000000000abc")); err != nil || ok {
			t.Fatalf("case-different ID found: %v %v", ok, err)
		}
		if _, _, ok, err = m.Lookup(tt.ctx, tx, "not-an-id"); err != nil || ok {
			t.Fatalf("malformed ID: %v %v", ok, err)
		}
	})
	tx, err := tt.pool.Begin(tt.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(tt.ctx)
	if _, err = tx.Exec(tt.ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tt.tenant); err != nil {
		t.Fatal(err)
	}
	err = NewIDMap(run).Put(tt.ctx, tx, source[:15], "Account", other)
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "23505" {
		t.Fatalf("second target for one source: %v, want unique violation", err)
	}
}

// Many sources can name one target (queues, skipped users) without a second
// ID map row: Bind records them as tenant-wide aliases.
func TestIDMapBindAliases(t *testing.T) {
	tt := newTestTenant(t)
	run, unlock, err := OpenRun(tt.ctx, tt.pool, tt.tenant, "hash", sfID("00D000000000001"), tt.login, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	a, b := sfID("005000000000Aaa"), sfID("00G000000000Bbb")
	tt.inTx(func(tx pgx.Tx) {
		m := NewIDMap(run)
		if err := m.Bind(tt.ctx, tx, a, "User", tt.admin); err != nil {
			t.Fatal(err)
		}
		if err := m.Bind(tt.ctx, tx, b, "Group", tt.admin); err != nil {
			t.Fatal(err)
		}
	})
	if n := tt.count("SELECT count(*) FROM sc_load.id_map WHERE tenant_id=$1 AND target_id=$2", tt.admin); n != 1 {
		t.Fatalf("id map rows for one target: %d", n)
	}
	if n := tt.count("SELECT count(*) FROM sc_load.id_alias WHERE tenant_id=$1 AND target_id=$2", tt.admin); n != 1 {
		t.Fatalf("aliases for the shared target: %d", n)
	}
	tt.inTx(func(tx pgx.Tx) {
		got, object, ok, err := NewIDMap(run).Lookup(tt.ctx, tx, b[:15])
		if err != nil || !ok || got != tt.admin || object != "Group" {
			t.Fatalf("aliased lookup: %s %s %v %v", got, object, ok, err)
		}
	})
}

// A source in both the map and the aliases resolves to the map's target.
func TestIDMapLookupPrefersMap(t *testing.T) {
	tt := newTestTenant(t)
	run, unlock, err := OpenRun(tt.ctx, tt.pool, tt.tenant, "hash", sfID("00D000000000001"), tt.login, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	a, b, other := sfID("005000000000Aaa"), sfID("00G000000000Bbb"), sfID("001000000000Ccc")
	tt.inTx(func(tx pgx.Tx) {
		m := NewIDMap(run)
		if err := m.Bind(tt.ctx, tx, a, "User", tt.admin); err != nil {
			t.Fatal(err)
		}
		if err := m.Bind(tt.ctx, tx, b, "Group", tt.admin); err != nil { // alias
			t.Fatal(err)
		}
		if err := NewIDMap(run).Put(tt.ctx, tx, b, "Account", other); err != nil {
			t.Fatal(err)
		}
	})
	for i := 0; i < 5; i++ {
		tt.inTx(func(tx pgx.Tx) {
			got, object, ok, err := NewIDMap(run).Lookup(tt.ctx, tx, b)
			if err != nil || !ok || got != other || object != "Account" {
				t.Fatalf("lookup: %s %s %v %v", got, object, ok, err)
			}
		})
	}
}
