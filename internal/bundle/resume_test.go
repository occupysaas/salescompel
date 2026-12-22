package bundle

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestResumeWriter(t *testing.T) {
	w, dir := newTestWriter(t)
	writeFile(t, w, "data/Account.csv", "Id\n1\n")
	kept, _, err := w.AddFile(strings.NewReader("kept body"))
	if err != nil {
		t.Fatal(err)
	}
	w.Inaccessible(InaccessibleEntry{Object: "Lead", Reason: "r"})
	st := w.State()
	// What follows was cut off: a half-written object, a body no state lists
	// and a temporary file.
	writeFile(t, w, "data/Contact.csv", "Id\n2\n")
	later, _, err := w.AddFile(strings.NewReader("later body"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "files", ".tmp-9"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "files", "unknown"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	r, err := ResumeWriter(dir, ManifestSource{Kind: "salesforce"}, st)
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"data/Contact.csv", "files/.tmp-9"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Errorf("%s was kept: %v", gone, err)
		}
	}
	writeFile(t, r, "data/Contact.csv", "Id\n3\n")
	if _, err := r.Create("data/Account.csv"); err == nil {
		t.Error("a finished file was created again")
	}
	if ok, err := r.Adopt(later); !ok || err != nil {
		t.Fatal(ok, err)
	}
	for _, bad := range []string{"unknown", "missing", "../data/Account.csv", kept + "x"} {
		if ok, err := r.Adopt(bad); ok || err != nil {
			t.Errorf("Adopt(%q) = %v, %v", bad, ok, err)
		}
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	in, err := Open([]string{dir}, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	var paths []string
	for _, f := range in.Manifest.Files {
		paths = append(paths, f.Path)
	}
	slices.Sort(paths)
	want := []string{"data/Account.csv", "data/Contact.csv", "files/" + kept, "files/" + later}
	slices.Sort(want)
	if len(in.Problems) != 0 || !slices.Equal(paths, want) || len(in.Manifest.Inaccessible) != 1 || in.Manifest.CreatedAt != "1970-01-01T00:00:00Z" {
		t.Fatal(in.Problems, paths, in.Manifest)
	}
	// An empty deleted/ folder is not part of a bundle.
	if _, err := os.Stat(filepath.Join(dir, "deleted")); !os.IsNotExist(err) {
		t.Fatal("deleted/ was kept", err)
	}

	// A finished file that changed since the state was saved is refused.
	if err := os.WriteFile(filepath.Join(dir, "data", "Account.csv"), []byte("Id\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ResumeWriter(dir, ManifestSource{}, st); err == nil || !strings.Contains(err.Error(), "data/Account.csv is missing or has another size") {
		t.Fatal(err)
	}
}

func TestDeltaManifest(t *testing.T) {
	w, dir := newTestWriter(t)
	writeFile(t, w, "data/Account.csv", "Id\n1\n")
	writeFile(t, w, "deleted/Account.csv", "Id,DeletedDate\n2,2026-12-19T08:00:00.000Z\n")
	w.Update(func(m *Manifest) {
		m.CoveredUntil = "2026-12-19T10:00:00Z"
		m.Delta = &ManifestDelta{Since: "2026-12-18T09:00:00Z", Base: &ManifestBase{CreatedAt: "2026-12-18T09:00:10Z", ManifestSHA256: "abc"},
			DeletionGaps: []DeletionGap{{Object: "Lead", Reason: "retention", AvailableFrom: "2026-12-05T00:00:00Z"}}}
	})
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	in, err := Open([]string{dir}, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if len(in.Problems) != 0 || in.Deleted["Account"] == nil || len(in.Objects) != 1 || in.Manifest.Delta.Base.ManifestSHA256 != "abc" || in.Manifest.Until() != "2026-12-19T10:00:00Z" {
		t.Fatal(in.Problems, in.Deleted, in.Manifest)
	}
	m, sum, err := ReadManifest(dir)
	if err != nil || sum != in.ManifestSHA256 || len(sum) != 64 || m.Delta.DeletionGaps[0].Object != "Lead" {
		t.Fatal(m, sum, err)
	}
	// A file under deleted/ is checked against the manifest like any other.
	if err := os.WriteFile(filepath.Join(dir, "deleted", "Lead.csv"), []byte("Id\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := Open([]string{dir}, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if len(again.Problems) != 1 || again.Problems[0].Code != "file-unlisted" {
		t.Fatal(again.Problems)
	}

	// A bundle from before format 1.1 is covered up to its creation time.
	old := Manifest{CreatedAt: "2026-01-01T00:00:00Z"}
	if old.Until() != "2026-01-01T00:00:00Z" {
		t.Fatal(old.Until())
	}
	bad := filepath.Join(t.TempDir(), "bad")
	os.MkdirAll(bad, 0o700)
	os.WriteFile(filepath.Join(bad, "manifest.json"), []byte(`{"format":"salescompel-bundle","version":1,"delta":{"since":"soon"}}`), 0o600)
	if _, _, err := ReadManifest(bad); err == nil || !strings.Contains(err.Error(), "delta.since is not a time") {
		t.Fatal(err)
	}
	if _, _, err := ReadManifest(t.TempDir()); err == nil || !strings.Contains(err.Error(), "no manifest.json") {
		t.Fatal(err)
	}
}
