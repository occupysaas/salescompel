package formula

import "testing"

func FuzzParse(f *testing.F) {
	for _, s := range []string{"", "IF(x.y, 1, -2^3)", "/*", "'abc\\", "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) < 4096 {
			Parse(s)
		}
	})
}
