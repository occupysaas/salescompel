package bundle

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// WriterState is what a Writer needs to continue a bundle after an
// interruption: the files it finished and what it could not read.
type WriterState struct {
	CreatedAt    string              `json:"createdAt"`
	Files        []ManifestFile      `json:"files"`
	Inaccessible []InaccessibleEntry `json:"inaccessible"`
}

// State returns the writer's progress. Files still being written are not in it.
func (w *Writer) State() WriterState {
	w.mu.Lock()
	defer w.mu.Unlock()
	st := WriterState{CreatedAt: w.m.CreatedAt, Files: make([]ManifestFile, 0, len(w.files)), Inaccessible: append([]InaccessibleEntry{}, w.m.Inaccessible...)}
	for _, f := range w.files {
		st.Files = append(st.Files, f)
	}
	return st
}

// ResumeWriter continues the bundle in dir from st. Files under metadata/,
// data/ and deleted/ that st does not list were cut off mid-write and are
// removed. Binaries under files/ stay until Close, so the caller can Adopt
// the ones it knows; a listed file that is gone is an error.
func ResumeWriter(dir string, src ManifestSource, st WriterState) (*Writer, error) {
	w := &Writer{dir: dir, files: map[string]ManifestFile{}, claim: map[string]bool{}, resumed: true,
		m: Manifest{Format: manifestFormat, Version: ManifestVersion, Source: src, CreatedAt: st.CreatedAt, Inaccessible: append([]InaccessibleEntry{}, st.Inaccessible...)}}
	for _, f := range st.Files {
		if err := checkRel(f.Path); err != nil {
			return nil, err
		}
		fi, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(f.Path)))
		if err != nil || !fi.Mode().IsRegular() || fi.Size() != f.Size {
			return nil, errors.New("the interrupted run's files changed: " + f.Path + " is missing or has another size")
		}
		w.files[f.Path] = f
		w.claim[strings.ToLower(f.Path)] = true
	}
	for _, d := range []string{"metadata", "data", "deleted", "files"} {
		root := filepath.Join(dir, d)
		if err := os.MkdirAll(root, 0o700); err != nil {
			return nil, err
		}
		err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if _, ok := w.files[rel]; ok || (d == "files" && !strings.HasPrefix(e.Name(), ".tmp-")) {
				return nil
			}
			return os.Remove(p)
		})
		if err != nil {
			return nil, err
		}
	}
	return w, nil
}

// Adopt lists the binary files/<sha> that an interrupted run stored. It
// reports false when the file is not there or its content is not sha.
func (w *Writer) Adopt(sha string) (bool, error) {
	rel := "files/" + sha
	if checkRel(rel) != nil || strings.ContainsAny(sha, "/.") {
		return false, nil
	}
	w.mu.Lock()
	_, have := w.files[rel]
	w.mu.Unlock()
	if have {
		return true, nil
	}
	f, err := os.Open(filepath.Join(w.dir, "files", sha))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return false, err
	}
	if hex.EncodeToString(h.Sum(nil)) != sha {
		return false, nil
	}
	w.record(ManifestFile{Path: rel, SHA256: sha, Size: n})
	return true, nil
}

// tidy removes what a bundle must not hold when it closes: binaries a resumed
// run found but no row uses, and an empty deleted/ folder. w.mu is held.
func (w *Writer) tidy() error {
	if w.resumed {
		ents, err := os.ReadDir(filepath.Join(w.dir, "files"))
		if err != nil {
			return err
		}
		for _, e := range ents {
			if _, ok := w.files["files/"+e.Name()]; !ok {
				if err := os.Remove(filepath.Join(w.dir, "files", e.Name())); err != nil {
					return err
				}
			}
		}
	}
	deleted := filepath.Join(w.dir, "deleted")
	if ents, err := os.ReadDir(deleted); err == nil && len(ents) == 0 {
		return os.Remove(deleted)
	}
	return nil
}
