package bundle

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type sample struct{ path, data string }

func folder(t *testing.T, files ...sample) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range files {
		p := filepath.Join(dir, f.path)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(f.data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func archive(t *testing.T, files ...sample) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "input.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for _, s := range files {
		e, err := w.Create(s.path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(e, s.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func opened(t *testing.T, lim Limits, paths ...string) *Input {
	t.Helper()
	in, err := Open(paths, lim)
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func TestOpenDetectsKinds(t *testing.T) {
	for _, tc := range []struct {
		p string
		k Kind
	}{
		{folder(t, sample{"manifest.json", `{"format":"salescompel-bundle","version":1}`}), KindBundle},
		{archive(t, sample{"Account.csv", "Id"}), KindExport},
		{folder(t, sample{"Account.csv", "Id"}), KindCSV},
	} {
		in := opened(t, Limits{}, tc.p)
		defer in.Close()
		if in.Kind != tc.k || len(in.Problems) != 0 || len(in.Sources) != 1 {
			t.Fatalf("%+v", in)
		}
		src := in.Sources[0]
		if src.Path != tc.p || src.Kind != tc.k {
			t.Fatal(src)
		}
		if tc.k == KindExport {
			data, err := os.ReadFile(tc.p)
			if err != nil {
				t.Fatal(err)
			}
			if src.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) || src.Size != int64(len(data)) {
				t.Fatal(src)
			}
		} else if src.SHA256 != "" || src.Size != 0 {
			t.Fatal(src)
		}
	}
}

func TestOpenBundleLayout(t *testing.T) {
	key := strings.Repeat("a", 64)
	for _, makeInput := range []func(*testing.T, ...sample) string{archive, folder} {
		p := makeInput(t, sample{"manifest.json", "{}"}, sample{"data/Account.csv", "Id"}, sample{"metadata/package.xml", "<Package/>"}, sample{"files/" + key, "blob"}, sample{"Other.csv", "Id"})
		// The manifest is checked in manifest_test.go; here only layout matters.
		in := opened(t, Limits{}, p)
		defer in.Close()
		if in.Kind != KindBundle || in.Objects["Account"] == nil || in.Binaries[key].Path != "files/"+key || len(in.Extra) != 1 || in.Extra[0].Path != "Other.csv" {
			t.Fatalf("%+v", in)
		}
		z, err := zip.NewReader(bytes.NewReader(in.Metadata), int64(len(in.Metadata)))
		if err != nil {
			t.Fatal(err)
		}
		data, err := z.Open("package.xml")
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(data)
		data.Close()
		if err != nil || string(b) != "<Package/>" {
			t.Fatalf("%q %v", b, err)
		}
	}
}

func TestOpenRefusesBundleMix(t *testing.T) {
	_, err := Open([]string{folder(t, sample{"manifest.json", "{}"}), folder(t, sample{"Account.csv", "Id"})}, Limits{})
	if err == nil || err.Error() != "a bundle can't be combined with other inputs" {
		t.Fatal(err)
	}
}

func TestOpenMissing(t *testing.T) {
	_, err := Open([]string{filepath.Join(t.TempDir(), "absent")}, Limits{})
	if !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestMultiPartMerge(t *testing.T) {
	paths := []string{archive(t, sample{"Account.csv", "first"}), archive(t, sample{"Account.csv", "second"})}
	in := opened(t, Limits{}, paths...)
	defer in.Close()
	o := in.Objects["Account"]
	if len(in.Problems) != 0 || o == nil || o.Name != "Account" || len(o.Parts) != 2 {
		t.Fatalf("%+v", in)
	}
	for i, e := range o.Parts {
		r, err := e.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil || e.Input != paths[i] || string(b) != []string{"first", "second"}[i] {
			t.Fatalf("%+v %q %v", e, b, err)
		}
	}
}

func TestBinariesByFolder(t *testing.T) {
	keys := []string{"Attachments/00P000000000001", "ContentVersion/068000000000001"}
	in := opened(t, Limits{}, archive(t, sample{"Account.csv", "Id"}, sample{keys[0], "a"}, sample{keys[1], "b"}))
	defer in.Close()
	for _, k := range keys {
		if in.Binaries[k].Path != k {
			t.Fatal(in.Binaries)
		}
	}
}

func TestSharedZIPEntries(t *testing.T) {
	files := make([]sample, 2000)
	for i := range files {
		name := fmt.Sprintf("Attachments/%d", i)
		files[i] = sample{name, name}
	}
	in := opened(t, Limits{}, archive(t, files...))
	defer in.Close()
	for _, f := range files {
		e, ok := in.Binaries[f.path]
		if !ok {
			t.Fatalf("missing %s", f.path)
		}
		r, err := e.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		closeErr := r.Close()
		if err != nil || closeErr != nil || string(b) != f.data {
			t.Fatalf("%s: read %q, read error %v, close error %v", f.path, b, err, closeErr)
		}
	}
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := in.Binaries[files[0].path].Open()
	if err == nil {
		defer r.Close()
		_, err = io.ReadAll(r)
	}
	if !errors.Is(err, os.ErrClosed) {
		t.Fatalf("reading after Close: got %v, want os.ErrClosed", err)
	}
}

func TestOpenFollowsSymlinkedInput(t *testing.T) {
	link := filepath.Join(t.TempDir(), "export.zip")
	if err := os.Symlink(archive(t, sample{"Account.csv", "Id"}), link); err != nil {
		t.Fatal(err)
	}
	in := opened(t, Limits{}, link)
	defer in.Close()
	if len(in.Problems) != 0 || in.Kind != KindExport || in.Objects["Account"] == nil {
		t.Fatalf("%+v", in)
	}
}

func TestMultiPartMergeIgnoresCase(t *testing.T) {
	paths := []string{archive(t, sample{"Account.csv", "first"}), archive(t, sample{"account.csv", "second"})}
	in := opened(t, Limits{}, paths...)
	defer in.Close()
	o := in.Objects["Account"]
	if len(in.Problems) != 0 || len(in.Objects) != 1 || o == nil || o.Name != "Account" || len(o.Parts) != 2 {
		t.Fatalf("%+v", in.Objects)
	}
}

func TestOpenFollowsSymlinkedFolder(t *testing.T) {
	link := filepath.Join(t.TempDir(), "export")
	if err := os.Symlink(folder(t, sample{"Account.csv", "Id"}), link); err != nil {
		t.Fatal(err)
	}
	in := opened(t, Limits{}, link)
	defer in.Close()
	if len(in.Problems) != 0 || in.Kind != KindCSV || in.Objects["Account"] == nil {
		t.Fatalf("%+v", in)
	}
	r, err := in.Objects["Account"].Parts[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
}
