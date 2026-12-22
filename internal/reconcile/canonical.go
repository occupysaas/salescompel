// Package reconcile compares canonical field values and record hashes.
package reconcile

import (
	"crypto/sha256"
	"encoding/hex"
	"iter"
	"maps"
	"slices"

	"salescompel/internal/canonical"
	"salescompel/internal/metadata"
)

// Canonical retains the comparison API used by export checks.
func Canonical(f metadata.Field, v any) (string, error) {
	return canonical.Canonical(f, v)
}

// RecordHash hashes comparable fields in field-name order.
func RecordHash(values map[string]string) string {
	h := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(values)) {
		h.Write([]byte(name + "\x1f" + values[name] + "\x1e"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Digest hashes sorted record hashes, preserving the caller's order.
func Digest(hashes []string) string {
	sorted := slices.Clone(hashes)
	slices.Sort(sorted)
	return digestSorted(slices.Values(sorted))
}

// digestSorted also consumes hashes sorted by PostgreSQL without buffering the object.
func digestSorted(sorted iter.Seq[string]) string {
	h := sha256.New()
	first := true
	for hash := range sorted {
		if !first {
			h.Write([]byte("\n"))
		}
		h.Write([]byte(hash))
		first = false
	}
	return hex.EncodeToString(h.Sum(nil))
}
