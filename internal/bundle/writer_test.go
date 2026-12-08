package bundle

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func newTestWriter(t *testing.T) (*Writer, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "out")
	w, err := NewWriter(dir, ManifestSource{Kind: "salesforce", APIVersion: "65.0"}, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	return w, dir
}

func writeFile(t *testing.T, w *Writer, rel, body string) {
	t.Helper()
	f, err := w.Create(rel)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWriterRoundTrip(t *testing.T) {
	w, dir := newTestWriter(t)
	writeFile(t, w, "data/Account.csv", "Id,Name\n001,A\n")
	writeFile(t, w, "metadata/package.xml", "<Package/>")
	s1, n1, err := w.AddFile(strings.NewReader("blob"))
	if err != nil {
		t.Fatal(err)
	}
	s2, _, err := w.AddFile(strings.NewReader("blob"))
	if err != nil || s1 != s2 || n1 != 4 {
		t.Fatalf("AddFile: %v %s %s %d", err, s1, s2, n1)
	}
	w.Inaccessible(InaccessibleEntry{Area: "metadata", Type: "ApexClass", Name: "X", Reason: "r"})
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	in, err := Open([]string{dir}, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if in.Kind != "bundle" || len(in.Problems) != 0 {
		t.Fatalf("kind %q problems %v", in.Kind, in.Problems)
	}
	if in.Manifest.Format != "salescompel-bundle" || in.Manifest.Version != 1 || len(in.Manifest.Inaccessible) != 1 {
		t.Fatalf("manifest %+v", in.Manifest)
	}
	n := 0
	for _, f := range in.Manifest.Files {
		if strings.HasPrefix(f.Path, "files/") {
			n++
		}
	}
	if n != 1 || len(in.Manifest.Files) != 3 {
		t.Fatalf("files %+v", in.Manifest.Files)
	}
}

func TestWriterRejectsBadPaths(t *testing.T) {
	w, _ := newTestWriter(t)
	for _, p := range []string{"../x", "/abs", "other/x", "data/../x", "data/", "", `data\x`} {
		if _, err := w.Create(p); err == nil {
			t.Errorf("Create(%q) succeeded", p)
		}
	}
}

func TestWriterRemove(t *testing.T) {
	w, dir := newTestWriter(t)
	writeFile(t, w, "data/A.csv", "x")
	writeFile(t, w, "data/B.csv", "y")
	if err := w.Remove("data/A.csv"); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "data/A.csv")); !os.IsNotExist(err) {
		t.Fatalf("file still there: %v", err)
	}
	in, err := Open([]string{dir}, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if len(in.Manifest.Files) != 1 || len(in.Problems) != 0 {
		t.Fatalf("files %+v problems %v", in.Manifest.Files, in.Problems)
	}
}

func TestWriterModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes are not meaningful on Windows")
	}
	w, dir := newTestWriter(t)
	writeFile(t, w, "data/A.csv", "x")
	if _, _, err := w.AddFile(strings.NewReader("b")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	check := func(p string, want os.FileMode) {
		st, err := os.Stat(filepath.Join(dir, p))
		if err != nil || st.Mode().Perm() != want {
			t.Errorf("%s mode %v err %v, want %v", p, st.Mode().Perm(), err, want)
		}
	}
	check(".", 0o700)
	check("data", 0o700)
	check("data/A.csv", 0o600)
	check("manifest.json", 0o600)
	ents, _ := os.ReadDir(filepath.Join(dir, "files"))
	if len(ents) != 1 {
		t.Fatalf("files/ has %d entries", len(ents))
	}
	check("files/"+ents[0].Name(), 0o600)
}

func TestWriterNonEmptyDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewWriter(dir, ManifestSource{}, time.Now()); err == nil {
		t.Fatal("expected error")
	}
}
