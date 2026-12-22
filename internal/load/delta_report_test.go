package load

import (
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"salescompel/internal/bundle"
)

func TestDeltaUserChangeReported(t *testing.T) {
	tt := newTestTenant(t)
	id, owner, repeat := tt.newID("005"), tt.newID("005"), tt.newID("005")
	name := tt.tenant + ".user@example.invalid"
	base := tt.loadedBase(map[string]string{"User": userHeader + userRow(id, name, "original@example.invalid", "") +
		userRow(owner, tt.tenant+".owner@example.invalid", "owner@example.invalid", "") +
		userRow(repeat, tt.tenant+".repeat@example.invalid", "same@example.invalid", "")})
	in := deltaInput(t, base, map[string]string{
		"User":    "Id,Email\n" + id + ",changed@example.invalid\n" + repeat + ",same@example.invalid\n",
		"Account": "Id,Name,OwnerId\n" + deleteA + ",Test," + owner + "\n",
	}, nil, nil)
	l := tt.runLoader(in, Options{})
	res := tt.mustRun(l)
	if email := tt.text("SELECT email FROM sc_setup.users WHERE tenant_id=$1 AND id=$2", id); email != "original@example.invalid" {
		t.Fatalf("mapped user's email changed to %q", email)
	}
	c := tt.userCounts(l)
	if c.Already != 3 || c.Codes["delta-user-not-updated"] != 1 || res.Report.Users.Codes["delta-user-not-updated"] != 1 {
		t.Fatalf("want a warning only for the changed User.csv row, got %+v", c)
	}
}

func TestDeltaReportCounts(t *testing.T) {
	tt := newTestTenant(t)
	base := baseInput(t, map[string]string{"Account": deleteAccounts +
		"001000000000Dc3,Three\n001000000000Dc4,Four\n001000000000Dc5,Five\n001000000000Dc6,Six\n001000000000Dc7,Seven\n"})
	baseLoader := tt.runLoader(base, Options{})
	full := tt.mustRun(baseLoader)
	if _, err := os.Stat(filepath.Join(baseLoader.opts.Out, "conflicts")); !os.IsNotExist(err) {
		t.Errorf("unexpected full load conflicts directory: %v", err)
	}
	if full.Report.Delta != nil || strings.Contains(renderMarkdown(full.Report), "## Delta") {
		t.Fatal("full report has a delta section")
	}
	tt.deleteRecord("Account", sfID("001000000000Dc3"))
	tt.deleteRecord("Account", sfID("001000000000Dc4"))
	tt.editAccount(sfID(deleteB), "Local")
	gap := bundle.DeletionGap{Object: "Contact", Reason: "retention", AvailableFrom: "2026-12-01T00:15:00Z"}
	in := deltaInput(t, base, map[string]string{"Account": "Id,Name\n001000000000Dc1,Updated\n001000000000Dc2,Conflict\n" +
		"001000000000Dc3,Restored\n001000000000Dc5,Five\n001000000000Dc8,New\n"},
		map[string]string{"Account": deletedCSV("001000000000Dc4", "001000000000Dc6", "001000000000Dc9")}, func(d *bundle.ManifestDelta) {
			d.DeletionGaps = []bundle.DeletionGap{gap}
			d.FullObjects = []string{"Account"}
		})
	l := tt.runDelta(in, Options{}, 4)
	tree := readTree(t, l.opts.Out)
	var report Report
	if err := json.Unmarshal([]byte(tree["load-report.json"]), &report); err != nil {
		t.Fatal(err)
	}
	countsAddUp(t, report)
	d := report.Delta
	if d == nil || d.Since != in.Manifest.Delta.Since || d.CoveredUntil != in.Manifest.Until() || d.BaseRun != full.Run.ID ||
		!reflect.DeepEqual(d.DeletionGaps, []bundle.DeletionGap{gap}) || d.MaybeDeleted != 1 || d.ConflictsOverwritten != 0 {
		t.Fatalf("wrong delta metadata or warnings: %+v", d)
	}
	// Five data rows and three deletions. A second references pass and the
	// missing full-copy row must not contribute any more input rows.
	for _, n := range []int{d.Updated, d.Inserted, d.Restored, d.Unchanged, d.Deleted, d.DeleteNotLoaded, d.DeleteAlreadyDeleted, d.ConflictsKept} {
		if n != 1 {
			t.Fatalf("expected one of each outcome: %+v", d)
		}
	}
	for _, want := range []string{"## Delta", d.Since, d.CoveredUntil, d.BaseRun, gap.Reason, gap.AvailableFrom, "delta-deletions-incomplete", "delta-maybe-deleted", sfID(deleteB)} {
		if !strings.Contains(tree["load-report.md"], want) {
			t.Errorf("Markdown missing %q", want)
		}
	}
}

func TestDeltaConflictsFile(t *testing.T) {
	tt := newTestTenant(t)
	source := sfID("003000000000Dc1") // Force an Account ID remap.
	row := "Id,Name,Phone\n" + source + ",Source,"
	base := tt.loadedBase(map[string]string{"Account": row + "111\n"})
	target := tt.text("SELECT id FROM public.accounts WHERE tenant_id=$1")
	const edited = "2099-01-02T03:04:05.123456Z"
	tt.exec("UPDATE public.accounts SET name='Local', system_modstamp=$2::text::timestamptz WHERE tenant_id=$1", tt.tenant, edited)
	in := deltaInput(t, base, map[string]string{"Account": row + "222\n"}, nil, nil)
	l := tt.runDelta(in, Options{}, 4)
	tt.editAccount(target, "Later")
	if _, err := l.writeReports(tt.ctx); err != nil {
		t.Fatal(err)
	}
	tree := readTree(t, l.opts.Out)
	rows, err := csv.NewReader(strings.NewReader(tree["conflicts/Account.csv"])).ReadAll()
	want := [][]string{{"SourceId", "TargetId", "EditedAt", "Fields"}, {source, target, edited, "Name;Phone"}}
	if err != nil || !reflect.DeepEqual(rows, want) {
		t.Fatalf("conflicts: %v, %v, want %v", rows, err, want)
	}
	for _, name := range []string{"load-report.json", "load-report.md"} {
		for _, value := range []string{source, target, edited, "Phone", "conflicts/Account.csv"} {
			if !strings.Contains(tree[name], value) {
				t.Errorf("%s missing %q", name, value)
			}
		}
	}
	l = tt.runDelta(in, Options{Out: l.opts.Out, OnConflict: "overwrite"}, 0)
	tree = readTree(t, l.opts.Out)
	if _, ok := tree["conflicts/Account.csv"]; ok {
		t.Error("stale conflicts file after overwrite")
	}
	if !strings.Contains(tree["load-report.json"], `"conflictsOverwritten": 1`) || !strings.Contains(tree["load-report.json"], `"updated": 1`) ||
		!strings.Contains(tree["load-report.md"], source) {
		t.Error("overwrite must name the record and count as both updated and overwritten")
	}
}

func TestDeltaReportDeletionConflict(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(chainData("Original"))
	tt.editAccount(sfID(deleteA), "Local")
	in := deltaInput(t, base, nil, map[string]string{"Account": deletedCSV(deleteA)}, nil)
	l := tt.runDelta(in, Options{}, 4)
	rows, err := csv.NewReader(strings.NewReader(readTree(t, l.opts.Out)["conflicts/Account.csv"])).ReadAll()
	if err != nil || len(rows) != 2 || len(rows[1]) != 4 || rows[1][0] != sfID(deleteA) || rows[1][1] != sfID(deleteA) || rows[1][2] == "" || rows[1][3] != "IsDeleted" {
		t.Fatalf("missing deletion conflict: %v, %v", rows, err)
	}
	res := tt.mustRun(tt.runLoader(in, Options{OnConflict: "overwrite"}))
	if d := res.Report.Delta; res.Exit != 0 || d == nil || d.Deleted != 1 || d.Updated != 0 || d.ConflictsOverwritten != 1 || d.ConflictsKept != 0 {
		t.Fatalf("wrong deletion counts: %+v, exit %d", d, res.Exit)
	}
}

func TestDeltaReportNoValues(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(chainData("Original"))
	tt.editAccount(sfID(deleteA), "Local"+sentinel)
	l := tt.runDelta(deltaInput(t, base, chainData("Source"+sentinel), nil, nil), Options{}, 4)
	tree := readTree(t, l.opts.Out)
	for _, name := range []string{"load-report.json", "load-report.md", "conflicts/Account.csv"} {
		if tree[name] == "" {
			t.Errorf("missing %s", name)
		}
	}
	for name, body := range tree {
		if strings.Contains(body, sentinel) {
			t.Errorf("%s contains a record value", name)
		}
	}
}

func TestDeltaReportExit(t *testing.T) {
	for _, tc := range []struct {
		delta string
		want  int
	}{
		{`{"conflictsKept":1}`, 4}, {`{"maybeDeleted":1}`, 4}, {`{"deletionGaps":[{"object":"Account"}]}`, 4},
		{`{"conflictsOverwritten":1,"deleteNotLoaded":1,"deleteAlreadyDeleted":1}`, 0},
	} {
		var r Report
		if err := json.Unmarshal([]byte(`{"delta":`+tc.delta+`}`), &r); err != nil {
			t.Fatal(err)
		}
		if got := r.ExitCode(); got != tc.want {
			t.Errorf("%s: exit %d, want %d", tc.delta, got, tc.want)
		}
	}
}

func TestDeltaReportPendingCascade(t *testing.T) {
	o := objectCounts("deletions", 1, "Contact", StepCounts{InputRows: 1, PendingCascades: 1})
	raw, err := json.Marshal(o)
	if err != nil || !strings.Contains(string(raw), `"pendingCascades":1`) {
		t.Fatalf("missing pending row: %s, %v", raw, err)
	}
}

func TestDeltaReportInvalidDeletion(t *testing.T) {
	tt := newTestTenant(t)
	base := tt.loadedBase(chainData("First"))
	in := deltaInput(t, base, nil, map[string]string{"Contact": deletedCSV(deleteA)}, nil)
	l := tt.runDelta(in, Options{}, 4)
	if kind, code, _ := tt.outcome(l, "Contact", -1); kind != "failed" || code != "delta-delete-invalid-target" {
		t.Fatal(kind, code)
	}
}

func TestCodesDocumented(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "migration", "load.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"updated", "unchanged", "restored", "deleted", "delta-conflict-kept", "delta-conflict-overwritten",
		"delete-not-loaded", "delete-already-deleted", "delta-maybe-deleted", "delta-deletions-incomplete", "delta-user-not-updated", "delta-delete-invalid-target"} {
		if !strings.Contains(string(raw), "`"+code+"`") {
			t.Errorf("missing %s in load.md", code)
		}
	}
}
