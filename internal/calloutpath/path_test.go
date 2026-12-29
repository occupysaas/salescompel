package calloutpath

import "testing"

// TestCheckRest pins the path check where it now lives: what may extend a
// credential's URL, and each kind of text it refuses.
func TestCheckRest(t *testing.T) {
	t.Parallel()
	for _, rest := range []string{"", "/x", "/x/", "?q=1", "?", "/v1/x?k=1", "/a%20b", "/a.b/c..d",
		"?to=a@evil.example", "/x?to=a%40evil.example&p=%2F%2Fevil%5C"} {
		if !CheckRest(rest) {
			t.Errorf("%q: refused", rest)
		}
	}
	for _, rest := range []string{"x", "evil.example/x", "/a@b", "//evil.example/x", "/.", "/..", "/a/../b",
		"/%2e%2e/x", "/%2E/x", "/a%2Fb", "/a%2fb", "/a%5Cb", "/a%40b", "/a%25", "/%252e%252e/x",
		"/a#f", "?q#f", "/a\\b", "?q=a\\b", "/a b", "/a\tb", "/a\r\nX: 1", "/a\x00", "/a\x7f", "/\u00e9",
		"/%zz", "/%2", "/a%", "?q=%g1"} {
		if CheckRest(rest) {
			t.Errorf("%q: accepted", rest)
		}
	}
}

func TestIsHex(t *testing.T) {
	t.Parallel()
	for c := 0; c < 256; c++ {
		want := c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
		if IsHex(byte(c)) != want {
			t.Errorf("%q: got %v", rune(c), !want)
		}
	}
}
