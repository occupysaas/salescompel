package load

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

func (tt *testTenant) loadedBase(data map[string]string) *bundle.Input {
	tt.t.Helper()
	base := baseInput(tt.t, data)
	if res := tt.mustRun(tt.runLoader(base, Options{})); res.Exit != 0 {
		tt.t.Fatalf("base exit %d: %+v", res.Exit, res.Report.Objects)
	}
	return base
}

func (tt *testTenant) runDelta(in *bundle.Input, opts Options, exit int) *Loader {
	tt.t.Helper()
	l := tt.runLoader(in, opts)
	if res := tt.mustRun(l); res.Exit != exit {
		tt.t.Fatalf("delta exit %d, want %d: %+v", res.Exit, exit, res.Report.Objects)
	}
	return l
}

func (tt *testTenant) editAccount(id, name string) {
	tt.t.Helper()
	p := policy.Principal{Tenant: tt.tenant, User: tt.admin, Username: tt.login}
	if err := (testBinder{tt.pool}).Within(tt.ctx, p, func(_ pgx.Tx, ops *records.Tx) error {
		return ops.Update(tt.ctx, "Account", id, map[string]any{"Name": name})
	}); err != nil {
		tt.t.Fatal(err)
	}
}

func TestDeltaRowUpdated(t *testing.T) {
	tt := newTestTenant(t)
	header := "Id,Name,CreatedDate,LastModifiedDate\n001000000000Dc1,"
	base := tt.loadedBase(map[string]string{"Account": header + "Old,2023-01-01T00:00:00Z,2024-01-01T00:00:00Z\n"})
	in := deltaInput(t, base, map[string]string{"Account": header + "New,2024-01-01T00:00:00Z,2025-02-03T04:05:06Z\n"}, nil, nil)
	l := tt.runDelta(in, Options{}, 0)
	if k, _, _ := tt.outcome(l, "Account", 1); k != "updated" || tt.stepCounts(l, "Account").Updated != 1 {
		t.Fatalf("expected update, got %s", k)
	}
	if tt.count(`SELECT count(*) FROM public.accounts a JOIN sc_load.id_map m ON m.tenant_id=a.tenant_id AND m.target_id=a.id
		WHERE a.tenant_id=$1 AND a.name='New' AND a.created_date='2023-01-01T00:00:00Z'
		AND a.last_modified_date='2025-02-03T04:05:06Z' AND a.system_modstamp=m.written_at`) != 1 {
		t.Fatal("wrong updated name, audit dates or load stamp")
	}
	if _, err := os.Stat(filepath.Join(l.opts.Out, "errors", "Account.csv")); !os.IsNotExist(err) {
		t.Errorf("unexpected errors CSV: %v", err)
	}
	tt.inTx(func(tx pgx.Tx) {
		if err := EachOutcome(tt.ctx, tx, []string{l.run.ID}, "Account", func(o RowOutcome) error {
			t.Errorf("successful row in reconciliation exceptions: %+v", o)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
}

const accountStamps = `SELECT a.system_modstamp::text||'/'||m.written_at::text FROM public.accounts a
	JOIN sc_load.id_map m ON m.tenant_id=a.tenant_id AND m.target_id=a.id WHERE a.tenant_id=$1 AND a.id=$2`

func TestDeltaRepeatedRowUnchanged(t *testing.T) {
	tt := newTestTenant(t)
	id := sfID("001000000000Dc1")
	header := "Id,Name,Phone,AnnualRevenue,LastModifiedDate,SystemModstamp\n" + id + ",Same,,"
	base := tt.loadedBase(map[string]string{"Account": header + "1000.00,2025-01-01T00:00:00Z,2025-01-01T00:00:00Z\n"})
	before := tt.text(accountStamps, id)
	in := deltaInput(t, base, map[string]string{"Account": header + "1e3,2025-01-01T01:00:00+0100,2026-01-01T00:00:00Z\n"}, nil, nil)
	l := tt.runDelta(in, Options{}, 0)
	if tt.stepCounts(l, "Account").Unchanged != 1 || tt.text(accountStamps, id) != before {
		t.Fatal("overlap row was not unchanged or moved a stamp")
	}
}

func TestDeltaRepeatedTenantEdit(t *testing.T) {
	tt := newTestTenant(t)
	id := sfID("001000000000Dc1")
	base := tt.loadedBase(chainData("Old"))
	tt.editAccount(id, "Same")
	before := tt.text(accountStamps, id)
	l := tt.runDelta(deltaInput(t, base, chainData("Same"), nil, nil), Options{}, 0)
	if tt.stepCounts(l, "Account").Unchanged != 1 || tt.text(accountStamps, id) != before {
		t.Fatal("matching tenant edit must leave both stamps alone")
	}
}

func TestDeltaEmptyCellNulls(t *testing.T) {
	tt := newTestTenant(t)
	row := "Id,Name,Phone\n001000000000Dc1,Same,"
	base := tt.loadedBase(map[string]string{"Account": row + "555\n"})
	tt.runDelta(deltaInput(t, base, map[string]string{"Account": row + "\n"}, nil, nil), Options{}, 0)
	if tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND phone IS NULL") != 1 {
		t.Fatal("empty cell did not clear Phone")
	}
}

func (tt *testTenant) conflictingDelta() *bundle.Input {
	tt.t.Helper()
	row := "Id,Name,Phone\n001000000000Dc1,Original,"
	base := tt.loadedBase(map[string]string{"Account": row + "111\n001000000000Dc2,Second,111\n"})
	tt.editAccount(sfID("001000000000Dc1"), "Local")
	return deltaInput(tt.t, base, map[string]string{"Account": row + "222\n001000000000Dc2,Second,222\n"}, nil, nil)
}

func TestDeltaConflictKept(t *testing.T) {
	tt := newTestTenant(t)
	in := tt.conflictingDelta()
	id := sfID("001000000000Dc1")
	before := tt.text(accountStamps, id)
	l := tt.runDelta(in, Options{}, 4)
	if k, c, f := tt.outcome(l, "Account", 1); k != "skipped" || c != "delta-conflict-kept" || f != "Name,Phone" {
		t.Fatal(k, c, f)
	}
	if tt.text(accountStamps, id) != before || tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND name='Local' AND phone='111'") != 1 {
		t.Fatal("kept row or stamp changed")
	}
}

func TestDeltaConflictOverwritten(t *testing.T) {
	tt := newTestTenant(t)
	l := tt.runDelta(tt.conflictingDelta(), Options{OnConflict: "overwrite"}, 0)
	if k, c, f := tt.outcome(l, "Account", 1); k != "updated" || c != "delta-conflict-overwritten" || f != "Name,Phone" {
		t.Fatal(k, c, f)
	}
	if tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND name='Original' AND phone='222'") != 1 {
		t.Fatal("overwrite did not apply the whole row")
	}
}

func TestDeltaConflictRerun(t *testing.T) {
	tt := newTestTenant(t)
	in := tt.conflictingDelta()
	tt.runDelta(in, Options{}, 4)
	second := sfID("001000000000Dc2")
	tt.editAccount(second, "Later")
	before := tt.text(accountStamps, second)
	l := tt.runDelta(in, Options{OnConflict: "overwrite"}, 0)
	if tt.stepCounts(l, "Account").Unchanged != 1 || tt.stepCounts(l, "Account").Updated != 1 || tt.text(accountStamps, second) != before ||
		tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND phone='222' AND name IN ('Original','Later')") != 2 {
		t.Fatal("rerun must apply only the kept row")
	}
}

func TestDeltaRowRestored(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(chainData("Old"))
	tt.deleteAsLoad("Account", sfID("001000000000Dc1"))
	l := tt.runDelta(deltaInput(t, base, chainData("New"), nil, nil), Options{}, 0)
	if k, _, _ := tt.outcome(l, "Account", 1); k != "restored" || tt.stepCounts(l, "Account").Restored != 1 ||
		tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND name='New'") != 1 {
		t.Fatalf("expected restored and updated account, got %s", k)
	}
}

func TestDeltaRowInserted(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(chainData("Old"))
	data := map[string]string{"Account": "Id,Name\n001000000000Dc2,New\n"}
	l := tt.runDelta(deltaInput(t, base, data, nil, nil), Options{}, 0)
	if tt.stepCounts(l, "Account").Loaded != 1 || tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND id=$2 AND name='New'", sfID("001000000000Dc2")) != 1 {
		t.Fatal("new account did not load under source ID")
	}
}

func TestDeltaRowPurged(t *testing.T) {
	tt := newTestTenant(t)
	row := "Id,Name\n003000000000Dc1,"
	base := tt.loadedBase(map[string]string{"Account": row + "Old\n"})
	target := tt.text("SELECT id FROM public.accounts WHERE tenant_id=$1")
	tt.deleteRecord("Account", target)
	tt.exec("DELETE FROM sc_bin.accounts WHERE tenant_id=$1 AND id=$2", tt.tenant, target)
	l := tt.runDelta(deltaInput(t, base, map[string]string{"Account": row + "New\n"}, nil, nil), Options{}, 0)
	if tt.stepCounts(l, "Account").Loaded != 1 || tt.count(`SELECT count(*) FROM public.accounts a JOIN sc_load.id_map m ON m.tenant_id=a.tenant_id AND m.target_id=a.id
		WHERE a.tenant_id=$1 AND a.id=$2 AND a.name='New' AND a.system_modstamp=m.written_at`, target) != 1 {
		t.Fatal("purged row did not reuse its remapped target")
	}
}

func TestDeltaReparentedChild(t *testing.T) {
	tt := newTestTenant(t)
	row := "Id,LastName,AccountId\n003000000000Dc1,Child,"
	base := tt.loadedBase(map[string]string{"Account": "Id,Name\n001000000000Dc1,First\n001000000000Dc2,Second\n", "Contact": row + "001000000000Dc1\n"})
	tt.runDelta(deltaInput(t, base, map[string]string{"Contact": row + "001000000000Dc2\n"}, nil, nil), Options{}, 0)
	if tt.text("SELECT account_id FROM public.contacts WHERE tenant_id=$1") != sfID("001000000000Dc2") {
		t.Fatal("contact was not reparented")
	}
}

func newDeltaPersonTenant(t *testing.T) *testTenant {
	t.Helper()
	tt := newTestTenant(t)
	tt.inTx(func(tx pgx.Tx) {
		if _, err := metadata.AddRecordTypeFieldTx(tt.ctx, tx, tt.tenant, "Account"); err != nil {
			t.Fatal(err)
		}
	})
	if err := metadata.EnablePersonAccounts(tt.ctx, tt.pool, tt.tenant); err != nil {
		t.Fatal(err)
	}
	return tt
}

func TestDeltaRowPersonAccount(t *testing.T) {
	tt := newDeltaPersonTenant(t)
	data := map[string]string{"Account": personAccountsCSV, "Contact": personContactsCSV + "a@example.org\n"}
	base := tt.loadedBase(data)
	repeat := deltaInput(t, base, data, nil, nil)
	same := tt.runDelta(repeat, Options{}, 0)
	if tt.stepCounts(same, "Account").Unchanged != 1 || tt.stepCounts(same, "Contact").Unchanged != 1 {
		t.Error("repeat must leave the account and its generated contact unchanged")
	}
	for obj, csv := range data {
		data[obj] = strings.ReplaceAll(csv, "a@example.org", "new@example.org")
	}
	l := tt.runDelta(deltaInput(t, repeat, data, nil, nil), Options{}, 0)
	contacts := tt.query("SELECT Email FROM Contact")
	if tt.stepCounts(l, "Account").Updated != 1 || len(contacts) != 1 || contacts[0]["Email"] != "new@example.org" {
		t.Fatal("expected one mirrored Contact", contacts)
	}
	if tt.count(`SELECT count(*) FROM public.contacts c JOIN sc_load.id_map m ON m.tenant_id=c.tenant_id AND m.target_id=c.id
		WHERE c.tenant_id=$1 AND c.system_modstamp=m.written_at`) != 1 {
		t.Error("generated Contact stamp did not follow the account hook")
	}
	// Recreating a purged person account generates a new companion ID.
	tt.deleteRecord("Account", sfID("001000000000Ac1"))
	tt.exec("DELETE FROM sc_bin.contacts WHERE tenant_id=$1", tt.tenant)
	tt.exec("DELETE FROM sc_bin.accounts WHERE tenant_id=$1", tt.tenant)
	l = tt.runDelta(deltaInput(t, l.in, map[string]string{"Account": data["Account"]}, nil, nil), Options{}, 0)
	if tt.count(`SELECT count(*) FROM public.contacts c JOIN sc_load.id_map m ON m.tenant_id=c.tenant_id AND m.target_id=c.id
		WHERE c.tenant_id=$1 AND m.source_id=$2 AND c.system_modstamp=m.written_at`, sfID("003000000000Co1")) != 1 {
		t.Error("source Contact did not follow the regenerated person contact")
	}
}

func TestDeltaRowFailedRestore(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(chainData("Old"))
	tt.deleteAsLoad("Account", sfID("001000000000Dc1"))
	data := chainData(strings.Repeat("x", 300))
	data["Account.csv"] += "001000000000Dc2,Valid\n"
	l := tt.runDelta(deltaInput(t, base, data, nil, nil), Options{}, 4)
	if k, c, _ := tt.outcome(l, "Account", 1); k != "failed" || c != "STRING_TOO_LONG" {
		t.Fatal(k, c)
	}
	if tt.count("SELECT count(*) FROM sc_bin.accounts WHERE tenant_id=$1 AND name='Old'") != 1 ||
		tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND name='Valid'") != 1 {
		t.Fatal("failed restore must leave the target in the bin and allow the next row")
	}
}

func TestDeltaRowDeferredOnly(t *testing.T) {
	tt := newTestTenant(t)
	header := "Id,Name,ParentId\n001000000000Dc1,Child,"
	base := tt.loadedBase(map[string]string{"Account": header + "001000000000Dc2\n001000000000Dc2,Parent,\n"})
	repeat := deltaInput(t, base, map[string]string{"Account": header + "001000000000Dc2\n"}, nil, nil)
	l := tt.runDelta(repeat, Options{}, 0)
	if tt.stepCounts(l, "Account").Unchanged != 1 {
		t.Fatal("matching parent changed the row")
	}
	l = tt.runDelta(deltaInput(t, repeat, map[string]string{"Account": header + "\n"}, nil, nil), Options{}, 0)
	if k, _, _ := tt.outcome(l, "Account", 1); k != "updated" {
		t.Fatal("references phase cannot find the parent-only change", k)
	}
}
