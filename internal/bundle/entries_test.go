package bundle

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func wantProblem(t *testing.T, in *Input, code, path string) {
	t.Helper()
	for _, p := range in.Problems {
		if p.Code == code && p.Path == path && strings.Contains(p.Message, path) {
			return
		}
	}
	t.Fatalf("missing %s for %q in %+v", code, path, in.Problems)
}

func TestUnsafePaths(t *testing.T) {
	names := []string{"../x.csv", "/abs.csv", `a\b.csv`, "C:x.csv", "bad\x00.csv"}
	var files []sample
	for _, n := range names {
		files = append(files, sample{n, "Id"})
	}
	in := opened(t, Limits{}, archive(t, files...))
	defer in.Close()
	for _, n := range names {
		wantProblem(t, in, "path-unsafe", n)
	}
	if len(in.Objects)+len(in.Extra) != 0 {
		t.Fatal(in)
	}
	dir := folder(t)
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "link.csv")); err != nil {
		t.Fatal(err)
	}
	folderInput := opened(t, Limits{}, dir)
	defer folderInput.Close()
	wantProblem(t, folderInput, "path-unsafe", "link.csv")
}

func TestCaseCollision(t *testing.T) {
	for _, makeInput := range []func(*testing.T, ...sample) string{archive, folder} {
		in := opened(t, Limits{}, makeInput(t, sample{"Account.csv", "Id"}, sample{"account.csv", "Id"}))
		defer in.Close()
		wantProblem(t, in, "path-duplicate", "account.csv")
		if len(in.Objects) != 1 {
			t.Fatal(in.Objects)
		}
	}
}

func TestRatioAndSize(t *testing.T) {
	ratioInput := opened(t, Limits{}, archive(t, sample{"Account.csv", strings.Repeat("\x00", 2<<20)}))
	defer ratioInput.Close()
	wantProblem(t, ratioInput, "size-limit", "Account.csv")
	sizeInput := opened(t, Limits{MaxEntry: 10}, archive(t, sample{"Account.csv", "0123456789X"}))
	defer sizeInput.Close()
	wantProblem(t, sizeInput, "size-limit", "Account.csv")
	dir := folder(t, sample{"Account.csv", "0123456789"})
	in := opened(t, Limits{MaxEntry: 10}, dir)
	defer in.Close()
	if err := os.WriteFile(filepath.Join(dir, "Account.csv"), []byte("0123456789X"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := in.Objects["Account"].Parts[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	if err == nil || len(b) > 10 {
		t.Fatalf("read %d, err %v", len(b), err)
	}
}

func TestCorruptZip(t *testing.T) {
	p := archive(t, sample{"Account.csv", "Id"})
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(p, st.Size()-10); err != nil {
		t.Fatal(err)
	}
	in := opened(t, Limits{}, p)
	defer in.Close()
	wantProblem(t, in, "archive-corrupt", filepath.Base(p))
}

func TestInputEmpty(t *testing.T) {
	for _, tc := range []struct {
		p string
		k Kind
	}{{archive(t, sample{"readme.txt", "text"}), KindExport}, {folder(t, sample{"readme.txt", "text"}), KindCSV}} {
		in := opened(t, Limits{}, tc.p)
		defer in.Close()
		wantProblem(t, in, "input-empty", filepath.Base(tc.p))
		if in.Kind != tc.k || len(in.Extra) != 1 || in.Extra[0].Path != "readme.txt" {
			t.Fatal(in)
		}
	}
}
