package formula

import "testing"

// TestMergeNameDigitSegment: a segment after a dot may start with a digit
// (D105-06), so {!Call.200} and {!Call.2XX} lex as one merge reference; the
// first segment still may not.
func TestMergeNameDigitSegment(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		src, name string
		ok        bool
	}{
		{"{!Call.200}", "Call.200", true},
		{"{!Call.2XX}", "Call.2XX", true},
		{"{! Call.responseCode }", "Call.responseCode", true},
		{"{!Call.default}", "Call.default", true},
		{"{!$Record.Name}", "$Record.Name", true},
		{"{!200.x}", "", false},
		{"{!2XX}", "", false},
		{"{!Call.}", "", false},
		{"{!Call.2-X}", "", false},
	} {
		l := lexer{rest: tc.src, pos: Pos{1, 1}, flow: true}
		tok := l.next()
		if tc.ok && (tok.kind != mergeReference || tok.text != tc.name) {
			t.Errorf("%s: %v %q, want the merge reference %s", tc.src, tok.kind, tok.text, tc.name)
		}
		if !tc.ok && tok.kind != invalid {
			t.Errorf("%s: %v %q, want invalid", tc.src, tok.kind, tok.text)
		}
		if tc.ok {
			if rest := l.next(); rest.kind != end {
				t.Errorf("%s: %v %q after the reference", tc.src, rest.kind, rest.text)
			}
		}
	}
}
