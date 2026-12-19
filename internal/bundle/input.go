// Package bundle discovers and reads the sources of an import dry run.
package bundle

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"salescompel/internal/mdapi"
)

type Kind string

const (
	KindBundle Kind = "bundle"
	KindExport Kind = "salesforce-export"
	KindCSV    Kind = "csv-folder"
)

type Limits struct {
	MaxEntry int64
	MaxRatio int64
}

var DefaultLimits = Limits{MaxEntry: 10 << 30, MaxRatio: 100}

type SourceInfo struct {
	Path   string `json:"path"`
	Kind   Kind   `json:"kind"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type Input struct {
	Kind     Kind
	Sources  []SourceInfo
	Objects  map[string]*ObjectFile
	Binaries map[string]Entry
	// Deleted holds a delta bundle's deleted/<Object>.csv files by object.
	Deleted  map[string]*ObjectFile
	Metadata []byte
	Manifest *Manifest
	// ManifestSHA256 is the hash of manifest.json, which names the bundle.
	ManifestSHA256 string
	Extra          []Entry
	Problems       []Problem

	archives []*zip.ReadCloser
	// objectKeys maps a lower-cased object name to its key in Objects, so
	// parts whose names differ only in case merge into one object.
	objectKeys map[string]string
}

type ObjectFile struct {
	Name  string
	Parts []Entry
}

// Open discovers entries in the sources. The caller must close the returned Input
// after finishing all ZIP entry reads.
func Open(paths []string, lim Limits) (*Input, error) {
	if len(paths) == 0 {
		return nil, errors.New("no input paths supplied")
	}
	if lim.MaxEntry <= 0 {
		lim.MaxEntry = DefaultLimits.MaxEntry
	}
	if lim.MaxRatio <= 0 {
		lim.MaxRatio = DefaultLimits.MaxRatio
	}
	in := &Input{Objects: make(map[string]*ObjectFile), Binaries: make(map[string]Entry), objectKeys: make(map[string]string)}
	for _, source := range paths {
		if err := in.addSource(source, lim, len(paths) > 1); err != nil {
			in.Close()
			return nil, err
		}
	}
	return in, nil
}

// object returns the object named name, ignoring case, creating it on first
// sight. The first spelling seen is kept as its name and key.
func (in *Input) object(name string) *ObjectFile {
	if in.objectKeys == nil {
		in.objectKeys = make(map[string]string)
	}
	key := strings.ToLower(name)
	if first, ok := in.objectKeys[key]; ok {
		return in.Objects[first]
	}
	o := &ObjectFile{Name: name}
	in.objectKeys[key] = name
	in.Objects[name] = o
	return o
}

// Close releases all ZIP archives opened by this Input.
func (in *Input) Close() error {
	var errs []error
	for _, archive := range in.archives {
		if err := archive.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	in.archives = nil
	return errors.Join(errs...)
}

func (in *Input) addSource(source string, lim Limits, multiple bool) error {
	// The path the user passed may be a symlink; entries inside it may not.
	st, err := os.Stat(source)
	if err != nil {
		return err
	}
	src := SourceInfo{Path: source, Kind: KindExport}
	w := entryWalk{input: in, source: source, lim: lim, seen: make(map[string]bool)}
	before := len(in.Problems)
	switch {
	case st.IsDir():
		src.Kind = KindCSV
		err = w.folder()
	case st.Mode().IsRegular():
		err = w.archive(&src)
	default:
		in.problem("path-unsafe", filepath.Base(source), "input must be a regular file or directory")
	}
	if err != nil {
		return err
	}
	if w.bundle {
		if multiple {
			return errors.New("a bundle can't be combined with other inputs")
		}
		src.Kind = KindBundle
	}
	if len(in.Sources) == 0 {
		in.Kind = src.Kind
	}
	in.Sources = append(in.Sources, src)
	if src.Kind == KindBundle {
		in.verifyBundle(w.entries)
	}
	var metadata []Entry
	hasCSV := false
	csvDir := ""
	if src.Kind == KindBundle {
		csvDir = "data/"
	}
	for _, e := range w.entries {
		dir, base := path.Split(e.Path)
		switch {
		case src.Kind == KindBundle && e.Path == "manifest.json":
		case dir == csvDir && strings.EqualFold(path.Ext(base), ".csv") && len(base) > 4:
			o := in.object(base[:len(base)-4])
			o.Parts = append(o.Parts, e)
			hasCSV = true
		case src.Kind == KindBundle && strings.HasPrefix(dir, "metadata/"):
			metadata = append(metadata, e)
		case src.Kind == KindBundle && dir == "files/":
			in.Binaries[base] = e
		case src.Kind == KindBundle && dir == "deleted/" && strings.EqualFold(path.Ext(base), ".csv") && len(base) > 4:
			if in.Deleted == nil {
				in.Deleted = map[string]*ObjectFile{}
			}
			in.Deleted[base[:len(base)-4]] = &ObjectFile{Name: base[:len(base)-4], Parts: []Entry{e}}
		case src.Kind == KindExport && (dir == "Attachments/" || dir == "ContentVersion/"):
			in.Binaries[e.Path] = e
		default:
			in.Extra = append(in.Extra, e)
		}
	}
	if !hasCSV && !w.bundle && len(in.Problems) == before {
		in.problem("input-empty", filepath.Base(source), "input contains no object CSV or manifest")
	}
	if len(metadata) > 0 {
		return in.packMetadata(metadata)
	}
	return nil
}

// Capping both the files copied and the compressed output keeps the in-memory
// archive within the same limits as a standalone Metadata API ZIP.
func (in *Input) packMetadata(entries []Entry) error {
	lim := mdapi.DefaultLimits
	var data bytes.Buffer
	z := zip.NewWriter(&boundedBuffer{buf: &data, left: lim.Compressed})
	remaining := lim.Uncompressed
	for i, e := range entries {
		if i >= lim.Files || e.Size > remaining {
			in.problem("size-limit", e.Path, "metadata exceeds the archive limits")
			return nil
		}
		dst, err := z.Create(strings.TrimPrefix(e.Path, "metadata/"))
		if err != nil {
			return in.metadataError(e.Path, err)
		}
		r, err := e.Open()
		if err != nil {
			return in.metadataError(e.Path, err)
		}
		n, copyErr := io.Copy(dst, io.LimitReader(r, remaining+1))
		if err := errors.Join(copyErr, r.Close()); err != nil {
			return in.metadataError(e.Path, err)
		}
		remaining -= n
		if remaining < 0 {
			return in.metadataError(e.Path, errSizeLimit)
		}
	}
	if err := z.Close(); err != nil {
		return in.metadataError(entries[len(entries)-1].Path, err)
	}
	in.Metadata = data.Bytes()
	return nil
}

type boundedBuffer struct {
	buf  *bytes.Buffer
	left int64
}

func (w *boundedBuffer) Write(p []byte) (int, error) {
	if int64(len(p)) > w.left {
		return 0, errSizeLimit
	}
	w.left -= int64(len(p))
	return w.buf.Write(p)
}

func (in *Input) metadataError(name string, err error) error {
	var pathErr *os.PathError
	switch {
	case errors.As(err, &pathErr):
		return err
	case errors.Is(err, errSizeLimit):
		in.problem("size-limit", name, "metadata exceeds the archive limits")
	default:
		in.problem("archive-corrupt", name, "metadata entry could not be read")
	}
	return nil
}
