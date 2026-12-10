package load

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"salescompel/internal/bundle"
	"salescompel/internal/recordid"
)

// InputHash is a run's identity: SHA-256 over the sorted (kind, path, size,
// sha256) of every input file and the metadata ZIP (spec "Run lifecycle and
// resume"). An archive input is one file; a folder input is every regular
// file in it. Paths are absolute, so argument order doesn't matter.
func InputHash(in *bundle.Input, metadataPath string) (string, error) {
	var lines []string
	add := func(kind, path string) error {
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		sum, size, err := fileSum(abs)
		if err != nil {
			return err
		}
		lines = append(lines, fmt.Sprintf("%s\x00%s\x00%d\x00%s", kind, filepath.ToSlash(abs), size, sum))
		return nil
	}
	for _, src := range in.Sources {
		if src.Kind != bundle.KindCSV {
			if err := add(string(src.Kind), src.Path); err != nil {
				return "", err
			}
			continue
		}
		err := filepath.WalkDir(src.Path, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return err
			}
			return add(string(src.Kind), path)
		})
		if err != nil {
			return "", err
		}
	}
	if metadataPath != "" {
		if err := add("metadata", metadataPath); err != nil {
			return "", err
		}
	}
	sort.Strings(lines)
	h := sha256.New()
	for _, line := range lines {
		io.WriteString(h, line+"\n")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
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
		_ = eachRow(o, func(_ int, row map[string]string) error {
			ids = append(ids, row["id"])
			return nil
		})
		if len(ids) == 1 && ids[0] != "" {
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

// eachRow calls fn with each data row keyed by lower-cased header name.
// Problems in the file were reported by the dry run; rows that parse are
// still visited.
func eachRow(o *bundle.ObjectFile, fn func(n int, row map[string]string) error) error {
	header, _ := o.Header()
	keys := make([]string, len(header))
	for i, h := range header {
		keys[i] = strings.ToLower(strings.TrimSpace(h))
	}
	_, err := o.Rows(func(n int, rec []string) error {
		row := make(map[string]string, len(rec))
		for i, v := range rec {
			if i < len(keys) {
				row[keys[i]] = v
			}
		}
		return fn(n, row)
	})
	return err
}
