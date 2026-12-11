package bundle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// ManifestVersion is the only bundle version this reader accepts.
const ManifestVersion = 1

const manifestFormat = "salescompel-bundle"

// maxManifestSize bounds how much of manifest.json is read into memory.
const maxManifestSize = 64 << 20

type Manifest struct {
	Format       string              `json:"format"`
	Version      int                 `json:"version"`
	CreatedAt    string              `json:"createdAt"`
	Source       ManifestSource      `json:"source"`
	Files        []ManifestFile      `json:"files"`
	Inaccessible []InaccessibleEntry `json:"inaccessible"`
}

type ManifestSource struct {
	Kind       string `json:"kind"`
	APIVersion string `json:"apiVersion"`
	Edition    string `json:"edition"`
	Namespace  string `json:"namespace"`
	// OrgID is the source org's ID, the data load's default --source-org
	// (Plan 45). Optional; older bundles don't carry it.
	OrgID string `json:"orgId,omitempty"`
}

type ManifestFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// InaccessibleEntry is something the extractor could not read. Area, Type,
// Name and Count are optional; an entry without Area is a data object or field.
type InaccessibleEntry struct {
	Area   string `json:"area,omitempty"`
	Object string `json:"object"`
	Field  string `json:"field"`
	Type   string `json:"type,omitempty"`
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason"`
	Count  int    `json:"count,omitempty"`
}

var bundleFolders = []string{"metadata/", "data/", "files/"}

func inBundleFolder(p string) bool {
	for _, f := range bundleFolders {
		if strings.HasPrefix(p, f) {
			return true
		}
	}
	return false
}

// verifyBundle reads manifest.json and checks every entry under metadata/,
// data/ and files/ against it. Problems are recorded; the entries stay usable.
func (in *Input) verifyBundle(entries []Entry) {
	var manifest *Entry
	payload := make(map[string]Entry)
	for i, e := range entries {
		switch {
		case e.Path == "manifest.json":
			manifest = &entries[i]
		case inBundleFolder(e.Path):
			payload[e.Path] = e
		default:
			in.problem("folder-unknown", e.Path, "entry is outside manifest.json, metadata/, data/ and files/")
		}
	}
	if manifest == nil {
		return
	}
	m := in.readManifest(*manifest)
	if m == nil {
		return
	}
	in.Manifest = m
	listed := make(map[string]bool, len(m.Files))
	for _, f := range m.Files {
		if listed[f.Path] {
			continue
		}
		listed[f.Path] = true
		e, ok := payload[f.Path]
		if !ok {
			in.problem("file-missing", f.Path, "file listed in the manifest is not in the bundle")
			continue
		}
		sum, n, err := hashEntry(e)
		switch {
		case err != nil:
			in.problem("archive-corrupt", f.Path, "entry could not be read")
		case n != f.Size:
			in.problem("hash-mismatch", f.Path, fmt.Sprintf("size is %d, manifest says %d", n, f.Size))
		case !strings.EqualFold(sum, f.SHA256):
			in.problem("hash-mismatch", f.Path, "SHA-256 differs from the manifest")
		}
	}
	for _, e := range entries {
		if e.Path != "manifest.json" && inBundleFolder(e.Path) && !listed[e.Path] {
			in.problem("file-unlisted", e.Path, "file is not listed in the manifest")
		}
	}
}

func (in *Input) readManifest(e Entry) *Manifest {
	r, err := e.Open()
	if err != nil {
		in.problem("archive-corrupt", e.Path, "entry could not be read")
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(r, maxManifestSize+1))
	if cerr := r.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		in.problem("archive-corrupt", e.Path, "entry could not be read")
		return nil
	}
	if len(b) > maxManifestSize {
		in.problem("manifest-invalid", e.Path, "manifest is too large")
		return nil
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		in.problem("manifest-invalid", e.Path, "manifest is not valid JSON of the expected shape")
		return nil
	}
	if m.Format != manifestFormat {
		in.problem("manifest-invalid", e.Path, "format is not "+manifestFormat)
		return nil
	}
	if m.Version != ManifestVersion {
		in.problem("manifest-invalid", e.Path, fmt.Sprintf("manifest is version %d; this build reads bundle version %d", m.Version, ManifestVersion))
		return nil
	}
	return &m
}

func hashEntry(e Entry) (string, int64, error) {
	r, err := e.Open()
	if err != nil {
		return "", 0, err
	}
	h := sha256.New()
	n, err := io.Copy(h, r)
	if cerr := r.Close(); err == nil {
		err = cerr
	}
	return hex.EncodeToString(h.Sum(nil)), n, err
}
