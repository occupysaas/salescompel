package load

import (
	"os"
	"regexp"
	"testing"
)

// Name matches in the load phases must not follow the database default
// collation: under a libc "C" database lower() folds ASCII only. Every
// lower(x)=lower(y) comparison pins pg_c_utf8, as the SOQL equality does.
func TestLowerMatchesPinCollation(t *testing.T) {
	bare := regexp.MustCompile(`lower\([a-z_.]+\)\s*=\s*lower\(`)
	for _, f := range []string{"naturalkey.go", "users.go"} {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := bare.Find(src); m != nil {
			t.Errorf("%s: unpinned %q", f, m)
		}
	}
}
