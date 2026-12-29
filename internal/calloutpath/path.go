// Package calloutpath holds the check of the path and query a callout adds
// to a credential's URL. It imports nothing of SalesCompel, so the callout
// runtime and the External Service model share it (Plan 105, D105-18).
package calloutpath

import "strings"

// CheckRest reports whether the text after callout:<Name> may extend the
// credential's URL (Review Focus 3). The host can't change: the callout
// runtime's buildURL also checks it. Within the path it refuses @, a
// leading //, . and .. segments (also percent-encoded), an encoded /, \ or
// @, and an encoded percent sign (%25), which a server that decodes twice
// could read as one of these. Anywhere it refuses a backslash, a fragment,
// controls, spaces, non-ASCII bytes and a percent sign that doesn't start a
// valid escape. It does not know how the endpoint maps the path it accepts.
func CheckRest(rest string) bool {
	if rest == "" {
		return true
	}
	if rest[0] != '/' && rest[0] != '?' {
		return false
	}
	path, _, _ := strings.Cut(rest, "?")
	for i := 0; i < len(rest); i++ {
		switch c := rest[i]; {
		case c <= ' ' || c >= 0x7f || c == '#' || c == '\\':
			return false
		case c == '@' && i < len(path):
			return false
		case c == '%':
			if i+2 >= len(rest) || !IsHex(rest[i+1]) || !IsHex(rest[i+2]) {
				return false
			}
		}
	}
	// The query may hold an encoded /, \ or @ (an e-mail address as a
	// parameter): the callout runtime's buildURL parses the result again and
	// keeps the host.
	path = strings.ToLower(path)
	for _, bad := range []string{"%2f", "%5c", "%40", "%25"} {
		if strings.Contains(path, bad) {
			return false
		}
	}
	if strings.HasPrefix(path, "//") {
		return false
	}
	for _, seg := range strings.Split(path, "/") {
		if s := strings.ReplaceAll(seg, "%2e", "."); s == "." || s == ".." {
			return false
		}
	}
	return true
}

// IsHex reports whether c is a hexadecimal digit.
func IsHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
