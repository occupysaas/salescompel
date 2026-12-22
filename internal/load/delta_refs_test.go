package load

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

const (
	deltaChildRow = "Id,Name,ParentId\n001000000000Dc1,Child,"
	deltaFamily   = deltaChildRow + "001000000000Dc2\n001000000000Dc2,Parent,\n"
)

func TestDeltaReferenceSet(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(chainData("Child"))
	// The existing child and the new parent both refer to a later chunk.
	data := map[string]string{"Account": deltaChildRow + "001000000000Dc2\n001000000000Dc2,Parent,001000000000Dc3\n001000000000Dc3,Root,\n"}
	tt.runDelta(deltaInput(t, base, data, nil, nil), Options{Chunk: 1}, 0)
	for child, parent := range map[string]string{"001000000000Dc1": "001000000000Dc2", "001000000000Dc2": "001000000000Dc3"} {
		if tt.count(`SELECT count(*) FROM public.accounts a JOIN sc_load.id_map m ON m.tenant_id=a.tenant_id AND m.target_id=a.id
			WHERE a.tenant_id=$1 AND a.id=$2 AND a.parent_id=$3 AND a.system_modstamp=m.written_at`, sfID(child), sfID(parent)) != 1 {
			t.Errorf("account %s missing parent %s or load stamp", child, parent)
		}
	}
}

func TestDeltaReferenceCleared(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deltaFamily})
	id := sfID("001000000000Dc1")
	if tt.text("SELECT parent_id FROM public.accounts WHERE tenant_id=$1 AND id=$2", id) != sfID("001000000000Dc2") {
		t.Fatal("base did not set ParentId")
	}
	tt.runDelta(deltaInput(t, base, map[string]string{"Account": deltaChildRow + "\n"}, nil, nil), Options{}, 0)
	if tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND id=$2 AND parent_id IS NULL", id) != 1 {
		t.Fatal("empty deferred cell did not clear ParentId")
	}
}

func TestDeltaReferenceKeptConflict(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deltaFamily})
	id := sfID("001000000000Dc1")
	tt.editAccount(id, "Local")
	before := tt.text(accountStamps, id)
	in := deltaInput(t, base, map[string]string{"Account": deltaChildRow + "\n"}, nil, nil)
	l := tt.runDelta(in, Options{}, 4)
	if _, code, _ := tt.outcome(l, "Account", 1); code != "delta-conflict-kept" {
		t.Fatalf("unexpected conflict outcome %q", code)
	}
	if tt.text(accountStamps, id) != before || tt.text("SELECT parent_id FROM public.accounts WHERE tenant_id=$1 AND id=$2", id) != sfID("001000000000Dc2") {
		t.Fatal("references changed the kept row or its load stamp")
	}
	tt.runDelta(in, Options{OnConflict: "overwrite"}, 0)
	if tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND id=$2 AND parent_id IS NULL", id) != 1 {
		t.Fatal("overwrite retry did not clear ParentId")
	}
}

func TestDeltaReferenceRestored(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deltaChildRow + "\n001000000000Dc2,Parent,\n"})
	id := sfID("001000000000Dc1")
	tt.deleteRecord("Account", id)
	in := deltaInput(t, base, map[string]string{"Account": deltaChildRow + "001000000000Dc2\n"}, nil, nil)
	l := tt.runDelta(in, Options{}, 0)
	if tt.stepCounts(l, "Account").Restored != 1 ||
		tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND id=$2 AND parent_id=$3", id, sfID("001000000000Dc2")) != 1 {
		t.Fatal("restored child did not link to its parent from the base")
	}
}

func TestDeltaReferenceUnresolved(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deltaFamily})
	in := deltaInput(t, base, map[string]string{"Account": deltaChildRow + "001000000000Dc3\n"}, nil, nil)
	l := tt.runDelta(in, Options{}, 0)
	if tt.refCounts(l, "Account").Unresolved["ParentId"] != 1 ||
		tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND id=$2 AND parent_id IS NULL", sfID("001000000000Dc1")) != 1 {
		t.Fatal("unresolved ParentId must warn and clear the old parent")
	}
}

// A delta row updated in pass 1 whose deferred update the records service
// rejects (an account cannot be its own parent) stays visible as failed, as
// a full load's pass-2 failure is; its update still counts in the step.
func TestDeltaReferencePassTwoFailure(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deltaFamily})
	self := "001000000000Dc1"
	in := deltaInput(t, base, map[string]string{"Account": "Id,Name,ParentId\n" + self + ",Renamed," + self + "\n"}, nil, nil)
	l := tt.runDelta(in, Options{}, 4)
	outcome, code, _ := tt.outcome(l, "Account", 1)
	if outcome != "failed" || code == "" {
		t.Fatalf("outcome %q code %q, want failed with a code", outcome, code)
	}
	if got := tt.stepCounts(l, "Account").Updated; got != 1 {
		t.Fatalf("records step updated %d, want 1", got)
	}
	if tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND id=$2 AND name='Renamed' AND parent_id=$3", sfID(self), sfID("001000000000Dc2")) != 1 {
		t.Fatal("pass 1 update lost or parent changed by the rejected update")
	}
}

// A mapping inserted by an abandoned run the current run takes over is
// touched; one from a completed earlier run is not.
func TestDeltaLookupTouchedTakenOverRun(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deltaFamily})
	in := deltaInput(t, base, map[string]string{"Account": "Id,Name,ParentId\n001000000000Dc4,Kid,\n"}, nil, nil)
	tt.loadThrough(tt.loader(in, "h-delta", Options{}))
	tt.unlockAll()
	if err := Abandon(tt.ctx, tt.pool, tt.tenant); err != nil {
		t.Fatal(err)
	}
	run, unlock, err := OpenRun(tt.ctx, tt.pool, tt.tenant, "h-next", sfID("00D000000000001"), tt.login, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	tt.inTx(func(tx pgx.Tx) {
		m := NewIDMap(run)
		if _, ok, err := m.LookupTouched(tt.ctx, tx, "001000000000Dc4", "Account"); err != nil || !ok {
			t.Errorf("row inserted by the abandoned run: found %v, err %v", ok, err)
		}
		if _, ok, err := m.LookupTouched(tt.ctx, tx, "001000000000Dc1", "Account"); err != nil || ok {
			t.Errorf("row of a completed run: found %v, err %v", ok, err)
		}
	})
}
