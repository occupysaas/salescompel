package bundle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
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
	// CoveredUntil is the source's time when the extraction began, cut to the
	// minute: changes after it may be missing. Bundles older than format 1.1
	// don't carry it; CreatedAt stands in for it.
	CoveredUntil string `json:"coveredUntil,omitempty"`
	// Delta is set on a delta bundle: one that holds only what changed.
	Delta *ManifestDelta `json:"delta,omitempty"`
}

// ManifestDelta marks a bundle as a delta (format 1.1). Its data files hold
// the records changed since Since, and deleted/<Object>.csv the records
// deleted since then.
type ManifestDelta struct {
	Since string        `json:"since"`
	Base  *ManifestBase `json:"base,omitempty"`
	// FullObjects were copied whole: they have no modification stamp.
	FullObjects []string `json:"fullObjects,omitempty"`
	// DeletionGaps lists the objects whose deletions the delta may miss.
	DeletionGaps []DeletionGap `json:"deletionGaps,omitempty"`
	// ObjectSince lists the objects whose window starts before Since,
	// because the bundle the delta continues could not read them or list
	// all their deletions. An empty time means the delta holds the object
	// whole: the bundle it continues holds none of its records.
	ObjectSince map[string]string `json:"objectSince,omitempty"`
}

// ManifestBase identifies the bundle a delta continues.
type ManifestBase struct {
	CreatedAt      string `json:"createdAt"`
	OrgID          string `json:"orgId,omitempty"`
	ManifestSHA256 string `json:"manifestSha256"`
}

// DeletionGap is one object whose deletions could not be listed for the
// whole window. AvailableFrom is where the listed deletions begin, if any
// were listed.
type DeletionGap struct {
	Object        string `json:"object"`
	Reason        string `json:"reason"`
	AvailableFrom string `json:"availableFrom,omitempty"`
}

// Until returns the time the bundle covers the source up to.
func (m *Manifest) Until() string {
	if m.CoveredUntil != "" {
		return m.CoveredUntil
	}
	return m.CreatedAt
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

var bundleFolders = []string{"metadata/", "data/", "files/", "deleted/"}

func inBundleFolder(p string) bool {
	for _, f := range bundleFolders {
		if strings.HasPrefix(p, f) {
			return true
		}
	}
	return false
}

// verifyBundle reads manifest.json and checks every entry under metadata/,
// data/, files/ and deleted/ against it. Problems are recorded; the entries stay usable.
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
			in.problem("folder-unknown", e.Path, "entry is outside manifest.json, metadata/, data/, files/ and deleted/")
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
	m, problem := parseManifest(b)
	if problem != "" {
		in.problem("manifest-invalid", e.Path, problem)
		return nil
	}
	sum := sha256.Sum256(b)
	in.ManifestSHA256 = hex.EncodeToString(sum[:])
	return m
}

// parseManifest decodes manifest.json, or says why it is not valid.
func parseManifest(b []byte) (*Manifest, string) {
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, "manifest is not valid JSON of the expected shape"
	}
	if m.Format != manifestFormat {
		return nil, "format is not " + manifestFormat
	}
	if m.Version != ManifestVersion {
		return nil, fmt.Sprintf("manifest is version %d; this build reads bundle version %d", m.Version, ManifestVersion)
	}
	if d := m.Delta; d != nil {
		if _, err := time.Parse(time.RFC3339, d.Since); err != nil {
			return nil, "delta.since is not a time"
		}
		for name, t := range d.ObjectSince {
			if _, err := time.Parse(time.RFC3339, t); t != "" && err != nil {
				return nil, "delta.objectSince." + name + " is not a time"
			}
		}
	}
	return &m, ""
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
