package load

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"salescompel/internal/bundle"
	"salescompel/internal/recordid"
)

// InputHash is a run's identity: SHA-256 over the sorted (kind, path, size,
// sha256) of every input file and the metadata ZIP (spec "Run lifecycle and
// resume"). An archive input is one file. A folder input contributes only
// the entries the bundle reader recognised (object CSV parts and binaries),
// so the load's own report folder or any other stray file inside it doesn't
// change the hash; a folder bundle's metadata adds its packed bytes. Paths
// are absolute with symlinks resolved, so argument order doesn't matter.
func InputHash(in *bundle.Input, metadataPath string) (string, error) {
	var lines []string
	line := func(kind, path string, size int64, sum string) {
		lines = append(lines, fmt.Sprintf("%s\x00%s\x00%d\x00%s", kind, filepath.ToSlash(path), size, sum))
	}
	folders := map[string]string{} // source path as given -> resolved root
	for _, src := range in.Sources {
		root, err := resolve(src.Path)
		if err != nil {
			return "", err
		}
		if src.SHA256 != "" {
			line(string(src.Kind), root, src.Size, src.SHA256)
			continue
		}
		folders[src.Path] = root
		if src.Kind == bundle.KindBundle && len(in.Metadata) > 0 {
			sum := sha256.Sum256(in.Metadata)
			line("bundle-metadata", root, int64(len(in.Metadata)), hex.EncodeToString(sum[:]))
		}
	}
	var entries []bundle.Entry
	// The delta window, full copies and gaps affect a resume even without data rows.
	if in.Manifest != nil && in.Manifest.Delta != nil {
		line("delta-manifest", "manifest.json", 0, in.ManifestSHA256)
		for _, o := range in.Deleted {
			entries = append(entries, o.Parts...)
		}
	}
	for _, o := range in.Objects {
		entries = append(entries, o.Parts...)
	}
	for _, e := range in.Binaries {
		entries = append(entries, e)
	}
	for _, e := range entries {
		root, ok := folders[e.Input]
		if !ok {
			continue // inside an archive, which is hashed whole
		}
		r, err := e.Open()
		if err != nil {
			return "", err
		}
		h := sha256.New()
		n, err := io.Copy(h, r)
		if closeErr := r.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return "", err
		}
		line("entry", root+"/"+e.Path, n, hex.EncodeToString(h.Sum(nil)))
	}
	if metadataPath != "" {
		path, err := resolve(metadataPath)
		if err != nil {
			return "", err
		}
		sum, size, err := fileSum(path)
		if err != nil {
			return "", err
		}
		line("metadata", path, size, sum)
	}
	sort.Strings(lines)
	h := sha256.New()
	for _, l := range lines {
		io.WriteString(h, l+"\n")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// resolve is path made absolute with symlinks resolved.
func resolve(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func fileSum(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// SourceOrg picks the source org: the flag, else the manifest's
// source.orgId, else the Id of the single Organization.csv row, else
// "unknown" with warned set.
func SourceOrg(flag string, in *bundle.Input) (org string, warned bool) {
	if flag != "" {
		return flag, false
	}
	if in.Manifest != nil && in.Manifest.Source.OrgID != "" {
		return normalizeAny(in.Manifest.Source.OrgID), false
	}
	if o := objectFile(in, "Organization"); o != nil {
		var ids []string
		err := eachRow(o, func(_ int, row map[string]string) error {
			ids = append(ids, row["id"])
			return nil
		})
		// A file that can't be read in full names no org.
		if err == nil && len(ids) == 1 && ids[0] != "" {
			return normalizeAny(ids[0]), false
		}
	}
	return "unknown", true
}

// normalizeAny is id in its 18-character form when it is a valid record ID
// of any object, else id unchanged.
func normalizeAny(id string) string {
	if n, ok := normalizeID(id); ok {
		return n
	}
	return id
}

// normalizeID is id's 18-character form, checking its checksum.
func normalizeID(id string) (string, bool) {
	if len(id) < 3 {
		return "", false
	}
	n, err := recordid.Normalize(id[:3], id)
	return n, err == nil
}

// objectFile is the input's file for object, ignoring case, or nil.
func objectFile(in *bundle.Input, object string) *bundle.ObjectFile {
	if in == nil {
		return nil
	}
	for name, o := range in.Objects {
		if strings.EqualFold(name, object) {
			return o
		}
	}
	return nil
}

// ErrInputProblem means an input file could not be read in full (a
// malformed record, a header that differs between parts …). The dry run
// reports these as invalid input; a phase that meets one stops rather than
// leave the rest of the file without outcomes.
var ErrInputProblem = errors.New("load: input file could not be read in full")

// problemError is the first problem as an ErrInputProblem: its code, entry
// and row number, never a value.
func problemError(problems []bundle.Problem) error {
	if len(problems) == 0 {
		return nil
	}
	p := problems[0]
	msg := p.Code + " in " + p.Path
	if len(p.Rows) > 0 {
		msg += fmt.Sprintf(" at row %d", p.Rows[0])
	}
	return fmt.Errorf("%w: %s", ErrInputProblem, msg)
}

// eachRow calls fn with each data row keyed by lower-cased header name. A
// file problem is an ErrInputProblem, returned after the rows before it.
func eachRow(o *bundle.ObjectFile, fn func(n int, row map[string]string) error) error {
	header, problems := o.Header()
	if err := problemError(problems); err != nil {
		return err
	}
	keys := make([]string, len(header))
	for i, h := range header {
		keys[i] = strings.ToLower(strings.TrimSpace(h))
	}
	problems, err := o.Rows(func(n int, rec []string) error {
		row := make(map[string]string, len(rec))
		for i, v := range rec {
			if i < len(keys) {
				row[keys[i]] = v
			}
		}
		return fn(n, row)
	})
	if err != nil {
		return err
	}
	return problemError(problems)
}
