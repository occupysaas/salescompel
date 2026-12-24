package load

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/records"
)

const (
	deleteA        = "001000000000Dc1"
	deleteB        = "001000000000Dc2"
	deleteContact  = "003000000000Dc1"
	deleteAccounts = "Id,Name\n001000000000Dc1,First\n001000000000Dc2,Second\n"
	deleteChild    = "Id,LastName,AccountId\n003000000000Dc1,Child,"
)

func deletedCSV(ids ...string) string {
	var b strings.Builder
	b.WriteString("Id,DeletedDate\n")
	for _, id := range ids {
		fmt.Fprintf(&b, "%s,2026-12-01T00:30:00Z\n", id)
	}
	return b.String()
}

func TestDeltaDeleteToBin(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deleteAccounts})
	in := deltaInput(t, base, map[string]string{"Account": "Id,Name\n" + deleteB + ",Updated\n"}, map[string]string{"Account": deletedCSV(deleteA)}, nil)
	l := tt.runDelta(in, Options{}, 0)
	if err := (testBinder{tt.pool}).Within(tt.ctx, l.principal(), func(_ pgx.Tx, ops *records.Tx) error {
		roots, _, err := ops.BinRoots(tt.ctx, 10, "")
		if err == nil && (len(roots) != 1 || roots[0].ID != sfID(deleteA) || roots[0].Object != "Account") {
			t.Errorf("bin roots %+v", roots)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if tt.count(`SELECT count(*) FROM sc_bin.accounts b JOIN sc_load.id_map m ON m.tenant_id=b.tenant_id AND m.target_id=b.id
		WHERE b.tenant_id=$1 AND b.system_modstamp=m.written_at`) != 1 {
		t.Error("delete did not advance the map stamp")
	}
	if kind, _, _ := tt.outcome(l, "Account", -1); kind != "deleted" {
		t.Error(kind)
	}
	if kind, _, _ := tt.outcome(l, "Account", 1); kind != "updated" {
		t.Error(kind)
	}
}

func TestDeltaDeleteCascadeListed(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deleteAccounts, "Contact": deleteChild + deleteA + "\n"})
	in := deltaInput(t, base, nil, map[string]string{"Account": deletedCSV(deleteA), "Contact": deletedCSV(deleteContact)}, nil)
	var progress strings.Builder
	l := tt.runDelta(in, Options{Progress: &progress}, 0)
	if tt.count("SELECT count(*) FROM sc_bin.contacts WHERE tenant_id=$1 AND delete_root=$2", sfID(deleteA)) != 1 {
		t.Error("Contact did not cascade with its Account")
	}
	if c, a := strings.Index(progress.String(), "deletions Contact"), strings.Index(progress.String(), "deletions Account"); c < 0 || a < c {
		t.Error(progress.String())
	}
	if _, code, _ := tt.outcome(l, "Contact", -1); code != "delete-already-deleted" {
		t.Error(code)
	}
}

func TestDeltaReparentedChildSurvivesDelete(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deleteAccounts, "Contact": deleteChild + deleteA + "\n"})
	in := deltaInput(t, base, map[string]string{"Contact": deleteChild + deleteB + "\n"}, map[string]string{"Account": deletedCSV(deleteA)}, nil)
	tt.runDelta(in, Options{}, 0)
	if tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND id=$2", sfID(deleteA)) != 0 || tt.count("SELECT count(*) FROM public.contacts WHERE tenant_id=$1 AND account_id=$2", sfID(deleteB)) != 1 {
		t.Fatal("old Account must be gone and Contact live under the new one")
	}
}

func TestDeltaDeleteNotLoaded(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(chainData("First"))
	tt.deleteRecord("Account", sfID(deleteA))
	in := deltaInput(t, base, nil, map[string]string{"Account": deletedCSV(deleteB, deleteA)}, nil)
	l := tt.runDelta(in, Options{}, 0)
	for i, want := range []string{"delete-not-loaded", "delete-already-deleted"} {
		if _, code, _ := tt.outcome(l, "Account", -i-1); code != want {
			t.Errorf("got %s, want %s", code, want)
		}
	}
}

func TestDeltaDeleteConflictKept(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deleteAccounts})
	tt.editAccount(sfID(deleteA), "Local")
	before := tt.text(accountStamps, sfID(deleteA))
	in := deltaInput(t, base, nil, map[string]string{"Account": deletedCSV(deleteA, deleteB)}, nil)
	l := tt.runDelta(in, Options{}, 4)
	if _, code, _ := tt.outcome(l, "Account", -1); code != "delta-conflict-kept" || before != tt.text(accountStamps, sfID(deleteA)) {
		t.Fatal("lost local edit or stamp", code)
	}
	l = tt.runDelta(in, Options{OnConflict: "overwrite"}, 0)
	if kind, code, _ := tt.outcome(l, "Account", -1); kind != "deleted" || code != "delta-conflict-overwritten" || tt.count("SELECT count(*) FROM sc_bin.accounts WHERE tenant_id=$1") != 2 {
		t.Fatal(kind, code)
	}
	if tt.count("SELECT count(*) FROM sc_load.row_outcomes WHERE tenant_id=$1 AND run_id=$2", l.run.ID) != 1 {
		t.Fatal("overwrite retried a non-conflict")
	}
}

func TestDeltaDeleteRecomputesTotals(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{
		"Pricebook2":          "Id,Name,IsStandard\n01s000000000Dv1,Standard,true\n",
		"Product2":            "Id,Name,IsActive\n01t000000000Dv1,Widget,true\n",
		"PricebookEntry":      "Id,Pricebook2Id,Product2Id,UnitPrice,IsActive\n01u000000000Dv1,01s000000000Dv1,01t000000000Dv1,100,true\n",
		"Opportunity":         "Id,Name,StageName,CloseDate\n006000000000Dv1,Deal,Qualify,2030-12-31\n",
		"OpportunityLineItem": "Id,OpportunityId,PricebookEntryId,Quantity,UnitPrice\n00k000000000Dv1,006000000000Dv1,01u000000000Dv1,2,50\n00k000000000Dv2,006000000000Dv1,01u000000000Dv1,1,50\n",
	})
	if tt.count("SELECT count(*) FROM public.opportunities WHERE tenant_id=$1 AND amount=150") != 1 {
		t.Fatal("wrong starting total")
	}
	in := deltaInput(t, base, nil, map[string]string{"OpportunityLineItem": deletedCSV("00k000000000Dv1")}, nil)
	res := tt.mustRun(tt.runLoader(in, Options{}))
	if res.Exit != 0 || res.Report.Derived.Deferred != 1 || res.Report.Derived.Recomputed != 1 || tt.count("SELECT count(*) FROM public.opportunities WHERE tenant_id=$1 AND amount=50") != 1 {
		t.Fatalf("expected Amount 50 after recompute, got %+v", res.Report.Derived)
	}
}

func TestDeltaMaybeDeleted(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deleteAccounts})
	in := deltaInput(t, base, chainData("First"), nil, func(d *bundle.ManifestDelta) { d.FullObjects = []string{"Account"} })
	l := tt.runDelta(in, Options{}, 4)
	_, counts, _, _, err := l.readStepAt(tt.ctx, "deletions", 1, "Account")
	if err != nil || counts.Warnings["delta-maybe-deleted"] != 1 || counts.InputRows != 0 || len(counts.Skipped) != 0 {
		t.Fatalf("expected a warning without a deletion input row: %+v, %v", counts, err)
	}
	if tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1") != 2 || tt.count(`SELECT count(*) FROM sc_load.row_outcomes WHERE tenant_id=$1 AND run_id=$2 AND code='delta-maybe-deleted' AND source_id=$3`, l.run.ID, sfID(deleteB)) != 1 {
		t.Fatal("expected only a warning for the missing Account")
	}
}

func TestDeltaMaybeDeletedOnlyLiveRecords(t *testing.T) {
	full := func(d *bundle.ManifestDelta) { d.FullObjects = []string{"Account"} }
	t.Run("deleted in the tenant", func(t *testing.T) {
		tt := newTestTenant(t)
		base := tt.loadedBase(map[string]string{"Account": deleteAccounts})
		tt.exec("DELETE FROM public.accounts WHERE tenant_id=$1 AND id=$2", tt.tenant, sfID(deleteB))
		in := deltaInput(t, base, chainData("First"), nil, full)
		tt.runDelta(in, Options{}, 0)
	})
	t.Run("deleted by this delta", func(t *testing.T) {
		tt := newTestTenant(t)
		base := tt.loadedBase(map[string]string{"Account": deleteAccounts})
		in := deltaInput(t, base, chainData("First"), map[string]string{"Account": deletedCSV(deleteB)}, full)
		l := tt.runDelta(in, Options{}, 0)
		if tt.count("SELECT count(*) FROM sc_load.row_outcomes WHERE tenant_id=$1 AND run_id=$2 AND code='delta-maybe-deleted'", l.run.ID) != 0 {
			t.Error("a record deleted in this run was listed as maybe deleted")
		}
	})
}

func TestDeltaDeletionGapsReported(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(chainData("First"))
	gap := bundle.DeletionGap{Object: "Account", Reason: "retention", AvailableFrom: "2026-12-01T00:15:00Z"}
	in := deltaInput(t, base, nil, map[string]string{"Account": deletedCSV(deleteA)}, func(d *bundle.ManifestDelta) { d.DeletionGaps = []bundle.DeletionGap{gap} })
	res := tt.mustRun(tt.runLoader(in, Options{}))
	step := res.Report.object("deletions", 1, "Account")
	raw, err := json.Marshal(step)
	if err != nil || res.Exit != 4 || step == nil || step.InputRows != 1 || step.Warnings["delta-deletions-incomplete"] != 1 || !strings.Contains(string(raw), gap.Reason) || !strings.Contains(string(raw), gap.AvailableFrom) {
		t.Fatalf("exit %d, step %s, error %v", res.Exit, raw, err)
	}
}

type stopAfterDelete struct {
	object string
	cancel context.CancelFunc
}

func (s stopAfterDelete) Write(p []byte) (int, error) {
	if strings.HasPrefix(string(p), "deletions "+s.object+":") {
		s.cancel()
	}
	return len(p), nil
}

// stopAfterRecords cancels at the boundary, after references and before deletions.
type stopAfterRecords struct{ cancel context.CancelFunc }

func (s stopAfterRecords) Write(p []byte) (int, error) {
	if strings.HasPrefix(string(p), "phase references done") {
		s.cancel()
	}
	return len(p), nil
}

func TestDeltaResumeAcrossDeletions(t *testing.T) {
	run := func(stop bool) []ObjectCounts {
		tt := newTestTenant(t)
		base := tt.loadedBase(map[string]string{"Account": deleteAccounts})
		in := deltaInput(t, base, nil, map[string]string{"Account": deletedCSV(deleteA, deleteB)}, nil)
		var id string
		if stop {
			ctx, cancel := context.WithCancel(tt.ctx)
			defer cancel()
			res, err := tt.runLoader(in, Options{Chunk: 1, Progress: stopAfterDelete{"Account", cancel}}).Run(ctx, readyDry, noDeploy)
			if !errors.Is(err, context.Canceled) || tt.count("SELECT count(*) FROM sc_bin.accounts WHERE tenant_id=$1") != 1 {
				t.Fatalf("wanted cancellation after one committed delete, got %v", err)
			}
			id = res.Run.ID
		}
		res := tt.mustRun(tt.runLoader(in, Options{Chunk: 1}))
		if res.Exit != 0 || stop && res.Run.ID != id || tt.count("SELECT count(*) FROM sc_bin.accounts WHERE tenant_id=$1") != 2 || tt.count("SELECT count(*) FROM sc_load.row_outcomes WHERE tenant_id=$1 AND run_id=$2 AND outcome='deleted'", res.Run.ID) != 2 {
			t.Fatalf("incomplete run %+v", res.Report.Objects)
		}
		return res.Report.Objects
	}
	if got, want := run(true), run(false); !reflect.DeepEqual(got, want) {
		t.Fatalf("resumed %+v, uninterrupted %+v", got, want)
	}
}

func TestDeltaResumeAtDeletionsBoundary(t *testing.T) {
	run := func(stop bool) []ObjectCounts {
		tt := newTestTenant(t)
		base := tt.loadedBase(map[string]string{"Account": deleteAccounts})
		in := deltaInput(t, base, nil, map[string]string{"Account": deletedCSV(deleteA, deleteB)}, nil)
		var id string
		if stop {
			ctx, cancel := context.WithCancel(tt.ctx)
			defer cancel()
			res, err := tt.runLoader(in, Options{Progress: stopAfterRecords{cancel}}).Run(ctx, readyDry, noDeploy)
			if !errors.Is(err, context.Canceled) || tt.count("SELECT count(*) FROM sc_bin.accounts WHERE tenant_id=$1") != 0 {
				t.Fatalf("wanted cancellation before any delete, got %v", err)
			}
			id = res.Run.ID
		}
		res := tt.mustRun(tt.runLoader(in, Options{}))
		if res.Exit != 0 || stop && res.Run.ID != id || tt.count("SELECT count(*) FROM sc_bin.accounts WHERE tenant_id=$1") != 2 || tt.count("SELECT count(*) FROM sc_load.row_outcomes WHERE tenant_id=$1 AND run_id=$2 AND outcome='deleted'", res.Run.ID) != 2 {
			t.Fatalf("incomplete run %+v", res.Report.Objects)
		}
		return res.Report.Objects
	}
	if got, want := run(true), run(false); !reflect.DeepEqual(got, want) {
		t.Fatalf("resumed %+v, uninterrupted %+v", got, want)
	}
}

func TestDeltaDeleteInputIdentity(t *testing.T) {
	base := baseInput(t, chainData("First"))
	in := deltaInput(t, base, nil, map[string]string{"Account": deletedCSV(deleteA)}, nil)
	hash := func() string {
		sum, err := InputHash(in, "")
		if err != nil {
			t.Fatal(err)
		}
		return sum
	}
	before := hash()
	in.ManifestSHA256 = strings.Repeat("a", 64)
	if hash() == before {
		t.Error("manifest change left the checkpoint valid")
	}
	before = hash()
	delete(in.Deleted, "Account")
	if hash() == before {
		t.Error("deletion list change left the checkpoint valid")
	}
}

func TestDeltaDeleteKeptChild(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deleteAccounts, "Contact": deleteChild + deleteA + "\n"})
	tt.exec("UPDATE public.contacts SET last_name='Local',system_modstamp=now() WHERE tenant_id=$1", tt.tenant)
	in := deltaInput(t, base, nil, map[string]string{"Account": deletedCSV(deleteA), "Contact": deletedCSV(deleteContact)}, nil)
	l := tt.runDelta(in, Options{}, 4)
	if _, code, _ := tt.outcome(l, "Contact", -1); code != "delta-conflict-kept" || tt.count("SELECT count(*) FROM public.contacts WHERE tenant_id=$1 AND last_name='Local'") != 1 {
		t.Fatal("parent delete took the kept child")
	}
}

func TestDeltaDeleteParentKept(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deleteAccounts, "Contact": deleteChild + deleteA + "\n"})
	tt.editAccount(sfID(deleteA), "Local")
	in := deltaInput(t, base, nil, map[string]string{"Account": deletedCSV(deleteA), "Contact": deletedCSV(deleteContact)}, nil)
	l := tt.runDelta(in, Options{}, 4)
	if kind, _, _ := tt.outcome(l, "Contact", -1); kind != "deleted" || tt.count("SELECT count(*) FROM sc_bin.contacts WHERE tenant_id=$1 AND delete_root=$2", sfID(deleteContact)) != 1 {
		t.Fatal("missing independent Contact deletion")
	}
}

func TestDeltaDeletePendingCascadeResume(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(map[string]string{"Account": deleteAccounts, "Contact": deleteChild + deleteA + "\n"})
	in := deltaInput(t, base, nil, map[string]string{"Account": deletedCSV(deleteA), "Contact": deletedCSV(deleteContact)}, nil)
	ctx, cancel := context.WithCancel(tt.ctx)
	defer cancel()
	l := tt.runLoader(in, Options{Progress: stopAfterDelete{"Contact", cancel}})
	if _, err := l.Run(ctx, readyDry, noDeploy); !errors.Is(err, context.Canceled) {
		t.Fatalf("wanted cancellation after child checkpoint, got %v", err)
	}
	cp, _, done, _, err := l.readStepAt(tt.ctx, "deletions", 1, "Contact")
	if err != nil || cp != 1 || done {
		t.Errorf("unresolved child checkpoint %d done %v, err %v", cp, done, err)
	}
	res := tt.mustRun(tt.runLoader(in, Options{}))
	child := res.Report.object("deletions", 1, "Contact")
	if res.Exit != 0 || child == nil || child.InputRows != 1 || child.Skipped["delete-already-deleted"] != 1 || tt.count(`SELECT count(*) FROM sc_bin.contacts b JOIN sc_load.id_map m ON m.tenant_id=b.tenant_id AND m.target_id=b.id
 WHERE b.tenant_id=$1 AND b.system_modstamp=m.written_at AND b.delete_root=$2`, sfID(deleteA)) != 1 {
		t.Fatalf("resumed child %+v", child)
	}
}
