package dryrun

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// fixtureRoot holds the Plan 44 fixtures. A folder is a fixture when it has
// an args.json; the "types" folder is the per-type table and is skipped.
const fixtureRoot = "../../compat/fixtures/plan-44"

type fixtureCase struct {
	Inputs   []string
	Metadata string
	Args     struct {
		Namespace string `json:"namespace"`
		ZipInputs bool   `json:"zipInputs"`
	}
	Expected struct {
		Verdict string         `json:"verdict"`
		Codes   []string       `json:"codes"`
		Exit    int            `json:"exit"`
		Rows    map[string]int `json:"rows"`
	}
}

func zipTree(t *testing.T, root, dest string) {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		f, err := w.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	})
	if err == nil {
		err = w.Close()
	}
	if err == nil {
		err = os.WriteFile(dest, b.Bytes(), 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func readJSON(t *testing.T, path string, into any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, into)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// loadFixture reads a fixture folder. With zipInputs, inputs/ is zipped at
// run time: one ZIP, or one per sub-folder when inputs/ holds only
// folders (a multi-part export). Without it, every file in inputs/ is passed
// as it is (the archives that must stay malformed). The same loader is
// duplicated in internal/platform/dry_run_fixtures_test.go.
func loadFixture(t *testing.T, name string) fixtureCase {
	t.Helper()
	dir := filepath.Join(fixtureRoot, name)
	var f fixtureCase
	readJSON(t, filepath.Join(dir, "args.json"), &f.Args)
	readJSON(t, filepath.Join(dir, "expected.json"), &f.Expected)
	tmp := t.TempDir()
	entries, err := os.ReadDir(filepath.Join(dir, "inputs"))
	if err != nil {
		t.Fatal(err)
	}
	switch {
	case !f.Args.ZipInputs:
		for _, e := range entries {
			f.Inputs = append(f.Inputs, filepath.Join(dir, "inputs", e.Name()))
		}
	case slices.ContainsFunc(entries, func(e os.DirEntry) bool { return !e.IsDir() }):
		f.Inputs = []string{filepath.Join(tmp, "inputs.zip")}
		zipTree(t, filepath.Join(dir, "inputs"), f.Inputs[0])
	default:
		for _, e := range entries {
			dest := filepath.Join(tmp, e.Name()+".zip")
			zipTree(t, filepath.Join(dir, "inputs", e.Name()), dest)
			f.Inputs = append(f.Inputs, dest)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "metadata")); err == nil {
		f.Metadata = filepath.Join(tmp, "metadata.zip")
		zipTree(t, filepath.Join(dir, "metadata"), f.Metadata)
	}
	return f
}

func fixtureNames(t *testing.T) []string {
	t.Helper()
	dirs, err := os.ReadDir(fixtureRoot)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(fixtureRoot, d.Name(), "args.json")); err == nil {
			names = append(names, d.Name())
		}
	}
	return names
}

func TestDryRunFixtures(t *testing.T) {
	names := fixtureNames(t)
	if len(names) < 28 {
		t.Fatalf("found %d fixtures: %v", len(names), names)
	}
	snap := loadSnapshot(t)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			f := loadFixture(t, name)
			r := runInputs(t, f.Inputs, f.Metadata, f.Args.Namespace, snap)
			if r.Verdict != f.Expected.Verdict || r.ExitCode() != f.Expected.Exit {
				t.Errorf("verdict %s exit %d, want %s %d", r.Verdict, r.ExitCode(), f.Expected.Verdict, f.Expected.Exit)
			}
			got := map[string]bool{}
			for _, it := range r.Items {
				if it.Code == "" {
					continue
				}
				got[it.Code] = true
				if (it.Severity == Blocker || it.Classification == Invalid) && !slices.Contains(f.Expected.Codes, it.Code) {
					t.Errorf("unexpected %s %s item %s %q", it.Severity, it.Classification, it.Code, it.Name)
				}
			}
			for _, c := range f.Expected.Codes {
				if !got[c] {
					t.Errorf("missing code %s; got %v", c, got)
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
					t.Errorf("%s rows = %d, want %d", object, rows, want)
				}
			}
			var j, m bytes.Buffer
			if err := r.WriteJSON(&j); err != nil {
				t.Fatal(err)
			}
			if err := r.WriteMarkdown(&m, ""); err != nil {
				t.Fatal(err)
			}
		})
	}
}
