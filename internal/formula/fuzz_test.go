package formula

import (
	"strings"
	"testing"
)

func FuzzFormulaParse(f *testing.F) {
	for _, s := range []string{strings.Repeat("(", 65) + "1" + strings.Repeat(")", 65), "", "IF(x.y, 1, -2^3)", "/*", "'abc\\", "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n, problems := Parse(s)
		if (n == nil) != (len(problems) > 0) {
			t.Fatalf("Parse(%q) returned %T and %d problems", s, n, len(problems))
		}
	})
}
