package bundle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func goodBundle(t *testing.T, mutate func(*Manifest, map[string]string)) []sample {
	t.Helper()
	files := map[string]string{"data/Account.csv": "Id\n001\n", "metadata/package.xml": "<Package/>", "files/blob": "bytes"}
	m := Manifest{Format: "salescompel-bundle", Version: 1, Source: ManifestSource{Kind: "salesforce", Namespace: "acme"}}
	for _, p := range []string{"data/Account.csv", "metadata/package.xml", "files/blob"} {
		sum := sha256.Sum256([]byte(files[p]))
		m.Files = append(m.Files, ManifestFile{Path: p, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(files[p]))})
	}
	if mutate != nil {
		mutate(&m, files)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	out := []sample{{"manifest.json", string(b)}}
	for p, d := range files {
		out = append(out, sample{p, d})
	}
	return out
}

func openBundle(t *testing.T, files []sample) *Input {
	t.Helper()
	in := opened(t, Limits{}, archive(t, files...))
	t.Cleanup(func() { in.Close() })
	return in
}

func TestManifestGood(t *testing.T) {
	in := openBundle(t, goodBundle(t, nil))
	if len(in.Problems) != 0 || in.Manifest == nil || in.Manifest.Source.Namespace != "acme" || in.Objects["Account"] == nil {
		t.Fatalf("%+v %+v", in.Problems, in.Manifest)
	}
}

func TestManifestProblems(t *testing.T) {
	raw := func(s string) []sample {
		files := goodBundle(t, nil)
		files[0].data = s
		return files
	}
	for _, tc := range []struct {
		name, code, path, msg string
		files                 []sample
	}{
		{"invalid json", "manifest-invalid", "manifest.json", "", raw("{nope")},
		{"wrong format", "manifest-invalid", "manifest.json", "", raw(`{"format":"other","version":1}`)},
		{"version 2", "manifest-invalid", "manifest.json", "reads bundle version 1", raw(`{"format":"salescompel-bundle","version":2}`)},
		{"flipped byte", "hash-mismatch", "files/blob", "", goodBundle(t, func(_ *Manifest, f map[string]string) { f["files/blob"] = "byteZ" })},
		{"wrong size", "hash-mismatch", "files/blob", "", goodBundle(t, func(m *Manifest, _ map[string]string) { m.Files[2].Size++ })},
		{"missing file", "file-missing", "files/gone", "", goodBundle(t, func(m *Manifest, _ map[string]string) {
			m.Files = append(m.Files, ManifestFile{Path: "files/gone", SHA256: strings.Repeat("0", 64)})
		})},
		{"unlisted file", "file-unlisted", "data/Extra.csv", "", goodBundle(t, func(_ *Manifest, f map[string]string) { f["data/Extra.csv"] = "Id" })},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := openBundle(t, tc.files)
			wantProblem(t, in, tc.code, tc.path)
			for _, p := range in.Problems {
				if p.Code == tc.code && !strings.Contains(p.Message, tc.msg) {
					t.Fatalf("message %q lacks %q", p.Message, tc.msg)
				}
			}
			if in.Objects["Account"] == nil || in.Metadata == nil {
				t.Fatal("classification inputs must still be filled")
			}
		})
	}
}

func TestManifestUnknownFolder(t *testing.T) {
	files := append(goodBundle(t, nil), sample{"extra/x.txt", "x"}, sample{"notes.txt", "x"})
	in := openBundle(t, files)
	wantProblem(t, in, "folder-unknown", "extra/x.txt")
	wantProblem(t, in, "folder-unknown", "notes.txt")
	if len(in.Problems) != 2 {
		t.Fatalf("%+v", in.Problems)
	}
}

func TestManifestUnknownKeys(t *testing.T) {
	files := goodBundle(t, nil)
	files[0].data = strings.Replace(files[0].data, "{", `{"future":{"a":1},`, 1)
	in := openBundle(t, files)
	if len(in.Problems) != 0 || in.Manifest == nil {
		t.Fatalf("%+v", in.Problems)
	}
}

func TestManifestOrgID(t *testing.T) {
	in := openBundle(t, goodBundle(t, func(m *Manifest, _ map[string]string) { m.Source.OrgID = "00D000000000001AAA" }))
	if in.Manifest == nil || in.Manifest.Source.OrgID != "00D000000000001AAA" {
		t.Fatalf("%+v %+v", in.Problems, in.Manifest)
	}
	b, err := json.Marshal(ManifestSource{Kind: "salesforce"})
	if err != nil || strings.Contains(string(b), "orgId") {
		t.Fatalf("%s %v", b, err)
	}
}
