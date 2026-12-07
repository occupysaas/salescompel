package mdapi

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
)

type Limits struct {
	Compressed, Uncompressed int64
	Files                    int
}

var DefaultLimits = Limits{40894464, 419430400, 10000}

type Archive struct {
	Manifest  Package
	Pre, Post *Package
	Files     map[string][]byte
}

type InvalidPackageError struct{ Reason string }

func (e *InvalidPackageError) Error() string { return "The deployment package is invalid: " + e.Reason }

func invalid(s string) (*Archive, error) { return nil, &InvalidPackageError{s} }

func ReadZip(data []byte, lim Limits) (*Archive, error) {
	if int64(len(data)) > lim.Compressed || lim.Uncompressed < 0 || lim.Files < 0 {
		return invalid("archive exceeds limits")
	}
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil {
		return invalid(e.Error())
	}
	return readArchive(z, lim)
}

func readArchive(z *zip.Reader, lim Limits) (*Archive, error) {
	if len(z.File) > lim.Files {
		return invalid("archive exceeds limits")
	}
	seen := map[string]bool{}
	var files []*zip.File
	remaining := lim.Uncompressed
	for _, f := range z.File {
		mode := f.Mode()
		name := strings.TrimSuffix(f.Name, "/")
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:\x00") || seen[name] {
			return invalid("unsafe or duplicate path: " + name)
		}
		seen[name] = true
		if mode.Type() == fs.ModeDir && strings.HasSuffix(f.Name, "/") && f.UncompressedSize64 == 0 {
			continue
		}
		if !f.Mode().IsRegular() {
			return invalid("unsupported entry: " + name)
		}
		if f.UncompressedSize64 > uint64(remaining) {
			return invalid("archive exceeds limits")
		}
		remaining -= int64(f.UncompressedSize64)
		files = append(files, f)
	}
	// Reject file/directory collisions and require one unambiguous manifest.
	paths := slices.Sorted(maps.Keys(seen))
	prefix := ""
	found := false
	for _, f := range files {
		childPrefix := f.Name + "/"
		i, _ := slices.BinarySearch(paths, childPrefix)
		if i < len(paths) && strings.HasPrefix(paths[i], childPrefix) {
			return invalid("file used as a directory: " + f.Name)
		}
		if path.Base(f.Name) == "package.xml" {
			if found || strings.Count(f.Name, "/") > 1 {
				return invalid("multiple or nested package roots")
			}
			found = true
			prefix = strings.TrimSuffix(f.Name, "package.xml")
		}
	}
	if !found {
		return invalid("missing package.xml")
	}
	for _, name := range paths {
		if name != strings.TrimSuffix(prefix, "/") && !strings.HasPrefix(name, prefix) {
			return invalid("multiple package roots")
		}
	}
	a := &Archive{Files: map[string][]byte{}}

	remaining = lim.Uncompressed
	for _, f := range files {
		name := strings.TrimPrefix(f.Name, prefix)
		r, e := f.Open()
		if e != nil {
			return invalid(e.Error())
		}
		b, e := readLimited(r, remaining)
		r.Close()
		if e != nil {
			return invalid(e.Error())
		}
		remaining -= int64(len(b))
		a.Files[name] = b
		switch name {
		case "package.xml", "destructiveChangesPre.xml", "destructiveChangesPost.xml", "destructiveChanges.xml":
			p, e := ParsePackage(b)
			if e != nil {
				return invalid(fmt.Sprintf("%s: %v", name, e))
			}
			switch name {
			case "package.xml":
				a.Manifest = p

			case "destructiveChangesPre.xml":
				a.Pre = &p
			default:
				if a.Post != nil {
					return invalid("duplicate post-destructive manifest")
				}
				a.Post = &p
			}
		}
	}

	return a, nil
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	lr := &io.LimitedReader{R: r, N: limit}
	b, e := io.ReadAll(lr)
	if e != nil {
		return nil, e
	}
	if lr.N == 0 {
		var probe [1]byte
		n, e := io.ReadFull(r, probe[:])
		if n > 0 {
			return nil, errors.New("inflated data exceeds limit")
		}
		if e != io.EOF {
			return nil, e
		}
	}
	return b, nil
}
