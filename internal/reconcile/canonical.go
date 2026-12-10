// Package reconcile compares canonical field values and record hashes.
package reconcile

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"iter"
	"maps"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// Canonical returns the comparison text for a loaded cell or queried value.
func Canonical(f metadata.Field, v any) (string, error) {
	s, isString := v.(string)
	if v == nil || isString && s == "" {
		return "", nil
	}
	typ := f.Type
	if typ == "" {
		typ = f.Kind().DescribeType()
	}
	switch typ {
	case "int", "double", "currency", "percent":
		_, scale := f.NumericBounds()
		return canonicalDecimal(v, scale)
	case "boolean":
		if b, ok := v.(bool); ok {
			return strconv.FormatBool(b), nil
		}
		switch strings.ToLower(s) {
		case "1", "true":
			return "true", nil
		case "0", "false":
			return "false", nil
		}
		return "", fieldtype.ErrSyntax
	}
	if !isString {
		return "", fieldtype.ErrSyntax
	}
	switch typ {
	case "id", "reference":
		return recordid.Normalize("", s)
	case "date":
		return fieldtype.ParseDate(s)
	case "datetime":
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999-0700", "2006-01-02T15:04:05.999999999"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t.UTC().Format("2006-01-02T15:04:05.000Z"), nil
			}
		}
		return "", fieldtype.ErrSyntax
	case "multipicklist":
		parts := strings.Split(s, ";")
		slices.Sort(parts)
		return strings.Join(parts, ";"), nil
	default:
		return strings.ReplaceAll(s, "\r\n", "\n"), nil
	}
}

// Restrict Rat.SetString to decimal notation (it also accepts fractions and hex).
var decimalLiteral = regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?$`)

func canonicalDecimal(v any, scale int) (string, error) {
	r := new(big.Rat)
	var literal string
	parseLiteral := false
	switch n := v.(type) {
	case string:
		literal, parseLiteral = n, true
	case json.Number:
		literal, parseLiteral = n.String(), true
	case int:
		r.SetInt64(int64(n))
	case int32:
		r.SetInt64(int64(n))
	case int64:
		r.SetInt64(n)
	case float64:
		if r.SetFloat64(n) == nil {
			return "", fieldtype.ErrSyntax
		}
	default:
		return "", fieldtype.ErrSyntax
	}
	if parseLiteral {
		if !decimalLiteral.MatchString(literal) {
			return "", fieldtype.ErrSyntax
		}
		if _, ok := r.SetString(literal); !ok {
			return "", fieldtype.ErrSyntax
		}
	}
	return fieldtype.DecimalJSON(r.FloatString(scale)).String(), nil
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
