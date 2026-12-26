package extsvc

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// typeNamePrefix starts the name of every Apex-defined type of a
// registration (S3, S15).
const typeNamePrefix = "ExternalService__"

// maxTypeName is the longest Apex-defined type name, in characters (S3, S7).
const maxTypeName = 255

// encodeName returns the flow name of a wire name (S8): an ASCII letter
// stays, a digit stays unless it leads, and every other character, "_"
// among them, becomes "x" followed by the lower-case hex code of its UTF-8
// bytes ("-" is "x2d", a leading "5" is "x35"). A name that is then an Apex
// reserved word, or "type", ignoring case, gets the prefix "z0".
func encodeName(s string) string {
	var b strings.Builder
	for i, w := 0, 0; i < len(s); i += w {
		c := s[i]
		w = 1
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
			b.WriteByte(c)
		case c >= '0' && c <= '9' && i > 0:
			b.WriteByte(c)
		case c < utf8.RuneSelf:
			fmt.Fprintf(&b, "x%02x", c)
		default:
			// One "x" per character; an invalid byte is a character of its
			// own.
			if r, size := utf8.DecodeRuneInString(s[i:]); r != utf8.RuneError || size > 1 {
				w = size
			}
			fmt.Fprintf(&b, "x%x", s[i:i+w])
		}
	}
	out := b.String()
	if isReserved(out) {
		out = "z0" + out
	}
	return out
}

// operationName returns the flow name of an operation: its operationId,
// encoded, else the method in lower case followed by each segment of the
// path, encoded as one name (assumed: S7 gives no derived form).
func operationName(op *node, method, path string) string {
	if id, ok := str(op, "operationId"); ok && id != "" {
		return encodeName(id)
	}
	var b strings.Builder
	b.WriteString(strings.ToLower(method))
	for _, seg := range strings.Split(path, "/") {
		b.WriteString(seg)
	}
	return encodeName(b.String())
}

// typeName returns the Apex-defined type name of the registration for the
// name parts given, joined with "_".
func (b *builder) typeName(parts ...string) string {
	return typeNamePrefix + b.reg.Name + "_" + strings.Join(parts, "_")
}

// tooLong reports whether a type name passes maxTypeName characters.
func tooLong(name string) bool {
	return utf8.RuneCountInString(name) > maxTypeName
}
