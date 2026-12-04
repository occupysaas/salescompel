package search

import (
	"strings"
	"testing"
)

func TestParseTerms(t *testing.T) {
	for _, tc := range []struct{ in, want, code string }{
		{"acme", "'acme'", ""}, {"ac*", "'ac':*", ""}, {`"acme corp"`, "('acme' <-> 'corp')", ""},
		{"acme OR beta AND NOT gamma", "('acme' | ('beta' & !'gamma'))", ""},
		{"acme beta", "('acme' & 'beta')", ""}, {"(acme OR beta) gamma", "(('acme' | 'beta') & 'gamma')", ""},
		{"a", "", "INVALID_SEARCH"}, {"*", "", "INVALID_SEARCH"}, {"z*", "", "INVALID_SEARCH"},
		{"(acme", "", "MALFORMED_SEARCH"}, {"acme?", "", "MALFORMED_SEARCH"}, {"acme AND", "", "MALFORMED_SEARCH"},
		{`ac\+me*`, "'ac+me':*", ""}, {`ac\+*me`, "", "MALFORMED_SEARCH"}, {`\*acme`, "'*acme'", ""},
		{"*acme", "('never' & !'never')", ""}, {"", "", "INVALID_SEARCH"},
	} {
		t.Run(tc.in, func(t *testing.T) {
			got, e := ParseTerms(tc.in)
			if tc.code != "" {
				if e == nil || !strings.Contains(e.Error(), tc.code) {
					t.Fatalf("error %v, want %s", e, tc.code)
				}
				return
			}
			if e != nil || got.TSQuery() != tc.want {
				t.Fatalf("%q %v, want %q", got.TSQuery(), e, tc.want)
			}
		})
	}
}
func TestTermsSpecialCharacters(t *testing.T) {
	for _, raw := range []string{`O'Brien`, `{acme}`, `a&b`, `"half quote`, `***`, `x:y|z!`, `foo\`, `foo?`, `foo-bar`} {
		if _, e := ParseTerms(raw); e == nil {
			t.Errorf("unescaped %q accepted", raw)
		}
		got, e := ParseTerms(EscapeTerms(raw))
		if raw == "***" {
			if e == nil {
				t.Fatal("stars accepted")
			}
			continue
		}
		if e != nil || got.TSQuery() == "" {
			t.Errorf("escaped %q: %v", raw, e)
		}
	}
}
func TestTermsSafeErrors(t *testing.T) {
	for _, tc := range []struct{ in, msg string }{{"x", "search term must be longer than one character"}, {"private?value", "single-character wildcards are not supported"}, {"private:value", "Malformed search"}} {
		_, e := ParseTerms(tc.in)
		if e == nil || !strings.Contains(e.Error(), tc.msg) || strings.Contains(e.Error(), tc.in) {
			t.Fatalf("unsafe error: %v", e)
		}
	}
}

func TestEscapeTermsOperators(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"smith AND", "('smith' & 'and')"}, {"OR", "'or'"}, {"NOT now", "('not' & 'now')"},
		{"and Or not", "(('and' & 'or') & 'not')"}, {"AND OR NOT", "(('and' & 'or') & 'not')"},
	} {
		got, e := ParseTerms(EscapeTerms(tc.raw))
		if e != nil || got.TSQuery() != tc.want {
			t.Errorf("%q: %q %v", tc.raw, got.TSQuery(), e)
		}
	}
}
