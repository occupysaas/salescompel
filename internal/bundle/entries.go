package bundle

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type Entry struct {
	Input string
	Path  string
	Size  int64
	Open  func() (io.ReadCloser, error)
}

type entryWalk struct {
	input   *Input
	source  string
	lim     Limits
	seen    map[string]bool
	entries []Entry
	bundle  bool
}

func (w *entryWalk) accept(name string, mode fs.FileMode) bool {
	drive := len(name) >= 2 && name[1] == ':' && ((name[0] >= 'A' && name[0] <= 'Z') || (name[0] >= 'a' && name[0] <= 'z'))
	if !fs.ValidPath(name) || name == "." || drive || strings.ContainsAny(name, "\\\x00") || (mode.Type() != 0 && mode.Type() != fs.ModeDir) {
		w.input.problem("path-unsafe", name, "entry has an unsafe path or file type")
		return false
	}
	if name == "manifest.json" && mode.IsRegular() {
		w.bundle = true
	}
	key := strings.ToLower(name)
	if w.seen[key] {
		w.input.problem("path-duplicate", name, "entry path duplicates another entry")
		return false
	}
	w.seen[key] = true
	return true
}

func (w *entryWalk) folder() error {
	// The folder the user passed may be a symlink; entries inside it may not.
	root, err := filepath.EvalSymlinks(w.source)
	if err != nil {
		return err
	}
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		st, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if !w.accept(name, st.Mode()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if st.Size() > w.lim.MaxEntry {
			w.input.problem("size-limit", name, "entry exceeds the size limit")
			return nil
		}
		w.entries = append(w.entries, Entry{Input: w.source, Path: name, Size: st.Size(), Open: func() (io.ReadCloser, error) {
			f, err := os.OpenInRoot(root, rel)
			if err != nil {
				return nil, err
			}
			current, err := f.Stat()
			if err != nil || !os.SameFile(st, current) {
				f.Close()
				if err != nil {
					return nil, err
				}
				return nil, &os.PathError{Op: "open", Path: p, Err: errors.New("entry changed since discovery")}
			}
			return limitReader(f, w.lim.MaxEntry), nil
		}})
		return nil
	})
}

func (w *entryWalk) archive(src *SourceInfo) error {
	f, err := os.Open(w.source)
	if err != nil {
		return err
	}
	h := sha256.New()
	src.Size, err = io.Copy(h, f)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	src.SHA256 = hex.EncodeToString(h.Sum(nil))
	z, err := zip.OpenReader(w.source)
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		if errors.Is(err, zip.ErrFormat) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			w.input.problem("archive-corrupt", filepath.Base(w.source), "input is not a readable ZIP archive")
			return nil
		}
		return err
	}
	w.input.archives = append(w.input.archives, z)
	limit := w.lim.MaxEntry
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if !w.accept(name, f.Mode()) || f.Mode().IsDir() {
			continue
		}
		size := f.UncompressedSize64
		// Divide before comparing so a forged compressed size cannot overflow.
		if size > uint64(w.lim.MaxEntry) || (size > 0 && (size-1)/uint64(w.lim.MaxRatio) >= max(f.CompressedSize64, 1)) {
			w.input.problem("size-limit", name, "entry exceeds the size or compression ratio limit")
			continue
		}
		w.entries = append(w.entries, Entry{Input: w.source, Path: name, Size: int64(size), Open: func() (io.ReadCloser, error) {
			r, err := f.Open()
			if err != nil {
				return nil, err
			}
			return limitReader(r, limit), nil
		}})
	}
	return nil
}

var errSizeLimit = errors.New("entry exceeds the size limit")

type cappedReader struct {
	io.ReadCloser
	left int64
}

func limitReader(r io.ReadCloser, limit int64) io.ReadCloser { return &cappedReader{r, limit} }
func (r *cappedReader) Read(p []byte) (int, error) {
	if r.left == 0 && len(p) > 0 {
		var probe [1]byte
		n, err := r.ReadCloser.Read(probe[:])
		if n > 0 {
			return 0, errSizeLimit
		}
		return 0, err
	}
	n, err := r.ReadCloser.Read(p[:min(int64(len(p)), r.left)])
	r.left -= int64(n)
	return n, err
}
