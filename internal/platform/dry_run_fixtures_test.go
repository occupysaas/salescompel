package platform

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"salescompel/internal/dryrun"
)

const dryFixtureRoot = "../../compat/fixtures/plan-44"

// checkDryFixture compares a report with the fixture's expected.json: the
// verdict and exit code, every listed code present, no blocker or invalid
// code outside the list, and the row totals it names. The loader and this
// check are duplicated in internal/dryrun/fixtures_test.go.
func checkDryFixture(t *testing.T, name string, f dryFixture, r dryrun.Report) {
	t.Helper()
	if r.Verdict != f.Expected.Verdict || r.ExitCode() != f.Expected.Exit {
		t.Errorf("%s: verdict %s exit %d, want %s %d", name, r.Verdict, r.ExitCode(), f.Expected.Verdict, f.Expected.Exit)
	}
	got := map[string]bool{}
	for _, it := range r.Items {
		if it.Code == "" {
			continue
		}
		got[it.Code] = true
		if (it.Severity == dryrun.Blocker || it.Classification == dryrun.Invalid) && !slices.Contains(f.Expected.Codes, it.Code) {
			t.Errorf("%s: unexpected %s %s item %s %q", name, it.Severity, it.Classification, it.Code, it.Name)
		}
	}
	for _, c := range f.Expected.Codes {
		if !got[c] {
			t.Errorf("%s: missing code %s; got %v", name, c, got)
		}
	}
	for object, want := range f.Expected.Rows {
		rows := -1
		for _, it := range r.Items {
			if it.Area == "data" && it.Type == "Object" && it.Name == object && it.Rows != nil {
				rows = *it.Rows
			}
		}
		if rows != want {
			t.Errorf("%s: %s rows = %d, want %d", name, object, rows, want)
		}
	}
}

func TestDryRunFixturesDatabase(t *testing.T) {
	dirs, err := os.ReadDir(dryFixtureRoot)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(dryFixtureRoot, d.Name(), "args.json")); err == nil {
			names = append(names, d.Name())
		}
	}
	if len(names) < 28 {
		t.Fatalf("found %d fixtures: %v", len(names), names)
	}
	s := testStore(t)
	p := dryTenant(t, s)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			f := loadDryFixture(t, name)
			r, err := s.DryRun(context.Background(), DryRunOptions{Tenant: p.Tenant, Inputs: f.Inputs, Metadata: f.Metadata, Namespace: f.Args.Namespace, Now: time.Unix(0, 0)})
			if err != nil {
				t.Fatal(err)
			}
			checkDryFixture(t, name, f, r)
		})
	}
}
