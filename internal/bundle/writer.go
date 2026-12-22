package bundle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Writer streams a bundle into a directory and writes manifest.json last.
type Writer struct {
	dir   string
	m     Manifest
	mu    sync.Mutex
	files map[string]ManifestFile
	claim map[string]bool
	tmpN  int
	// resumed is set by ResumeWriter: Close then drops binaries no row uses.
	resumed bool
}

// NewWriter creates dir (0700) with metadata/, data/ and files/. It fails if
// dir exists and is not empty.
func NewWriter(dir string, src ManifestSource, now time.Time) (*Writer, error) {
	if ents, err := os.ReadDir(dir); err == nil && len(ents) > 0 {
		return nil, fmt.Errorf("output directory %s is not empty", dir)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	for _, d := range []string{"", "metadata", "data", "files", "deleted"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return nil, err
		}
	}
	return &Writer{
		dir:   dir,
		files: map[string]ManifestFile{},
		claim: map[string]bool{},
		m: Manifest{Format: manifestFormat, Version: ManifestVersion, Source: src,
			CreatedAt: now.UTC().Format(time.RFC3339), Inaccessible: []InaccessibleEntry{}},
	}, nil
}

// Dir returns the folder the bundle is written to.
func (w *Writer) Dir() string { return w.dir }

func checkRel(rel string) error {
	if rel == "" || path.IsAbs(rel) || strings.Contains(rel, `\`) || path.Clean(rel) != rel || !inBundleFolder(rel) {
		return fmt.Errorf("bundle path %q must be a clean relative path under metadata/, data/, files/ or deleted/", rel)
	}
	return nil
}

type fileWriter struct {
	w    *Writer
	rel  string
	f    *os.File
	h    interface{ Sum([]byte) []byte }
	out  io.Writer
	size int64
	done bool
}

func (fw *fileWriter) Write(p []byte) (int, error) {
	n, err := fw.out.Write(p)
	fw.size += int64(n)
	return n, err
}

func (fw *fileWriter) Close() error {
	if fw.done {
		return nil
	}
	fw.done = true
	if err := fw.f.Close(); err != nil {
		return err
	}
	fw.w.record(ManifestFile{Path: fw.rel, SHA256: hex.EncodeToString(fw.h.Sum(nil)), Size: fw.size})
	return nil
}

func (w *Writer) record(f ManifestFile) {
	w.mu.Lock()
	w.files[f.Path] = f
	w.mu.Unlock()
}

// Create opens a new file at rel for writing. Its size and SHA-256 are
// recorded when the returned writer is closed.
func (w *Writer) Create(rel string) (io.WriteCloser, error) {
	if err := checkRel(rel); err != nil {
		return nil, err
	}
	if strings.HasPrefix(rel, "files/") {
		return nil, fmt.Errorf("bundle path %q: files/ is written with AddFile", rel)
	}
	key := strings.ToLower(rel)
	w.mu.Lock()
	if w.claim[key] {
		w.mu.Unlock()
		return nil, fmt.Errorf("bundle path %q is already created (paths are compared without case)", rel)
	}
	w.claim[key] = true
	w.mu.Unlock()
	full := filepath.Join(w.dir, filepath.FromSlash(rel))
	release := func() {
		w.mu.Lock()
		delete(w.claim, key)
		w.mu.Unlock()
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		release()
		return nil, err
	}
	f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		release()
		return nil, err
	}
	h := sha256.New()
	return &fileWriter{w: w, rel: rel, f: f, h: h, out: io.MultiWriter(f, h)}, nil
}

// AddFile stores the content as files/<sha>. Identical content is stored and
// listed once. The temporary file never outlives the call.
func (w *Writer) AddFile(r io.Reader) (string, int64, error) {
	w.mu.Lock()
	w.tmpN++
	tmp := filepath.Join(w.dir, "files", fmt.Sprintf(".tmp-%d", w.tmpN))
	w.mu.Unlock()
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", 0, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return "", 0, err
	}
	sha := hex.EncodeToString(h.Sum(nil))
	rel := "files/" + sha
	w.mu.Lock()
	_, have := w.files[rel]
	w.mu.Unlock()
	if have {
		os.Remove(tmp)
		return sha, n, nil
	}
	if err := os.Rename(tmp, filepath.Join(w.dir, "files", sha)); err != nil {
		os.Remove(tmp)
		return "", 0, err
	}
	w.record(ManifestFile{Path: rel, SHA256: sha, Size: n})
	return sha, n, nil
}

// Remove deletes a created file and its manifest entry.
func (w *Writer) Remove(rel string) error {
	if err := checkRel(rel); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(w.dir, filepath.FromSlash(rel))); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	w.mu.Lock()
	delete(w.files, rel)
	delete(w.claim, strings.ToLower(rel))
	w.mu.Unlock()
	return nil
}

// SetSource replaces the manifest source, for values only known after the
// extraction has started (edition, namespace). Call it before Close.
func (w *Writer) SetSource(src ManifestSource) {
	w.mu.Lock()
	w.m.Source = src
	w.mu.Unlock()
}

// Update changes the manifest's optional keys (CoveredUntil, Delta) before
// Close.
func (w *Writer) Update(change func(*Manifest)) {
	w.mu.Lock()
	change(&w.m)
	w.mu.Unlock()
}

// Inaccessible records something the extractor could not read.
func (w *Writer) Inaccessible(e InaccessibleEntry) {
	w.mu.Lock()
	w.m.Inaccessible = append(w.m.Inaccessible, e)
	w.mu.Unlock()
}

// Close writes manifest.json, with files sorted by path.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.m.Files = make([]ManifestFile, 0, len(w.files))
	for _, f := range w.files {
		w.m.Files = append(w.m.Files, f)
	}
	slices.SortFunc(w.m.Files, func(a, b ManifestFile) int { return strings.Compare(a.Path, b.Path) })
	if err := w.tidy(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(w.m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(w.dir, "manifest.json"), append(b, '\n'), 0o600)
}
