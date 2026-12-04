package platform

import (
	"strings"
	"unicode"
)

// foldKey returns a key that two strings share exactly when
// strings.EqualFold reports them equal: each rune maps to the smallest rune in
// its Unicode simple-fold orbit. Lookups by this key keep duplicate detection
// linear in the number of JSON members.
func foldKey(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		least := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			if f < least {
				least = f
			}
		}
		b.WriteRune(least)
	}
	return b.String()
}
