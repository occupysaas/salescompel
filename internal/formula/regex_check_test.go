package formula

import (
	"regexp/syntax"
	"strings"
	"testing"
)

// Patterns are written as the lexer delivers them: the formula 'a\\d' is the
// pattern a\d, and the formula 'a\nb' keeps the two characters \n.

func TestRegexRefusals(t *testing.T) {
	for _, tc := range [][2]string{
		{`(?i)abc`, "flags"}, {`a(?s)b`, "flags"}, {`(?i:a)b`, "flags"}, {`(?=a)`, "flags"}, {`(?U)a+`, "flags"},
		{`(?P<n>a)`, "named groups"}, {`(?<n>a)`, "named groups"},
		{`\Qa.b\E`, `\Q...\E`},
		{`a\z`, `\A or \z`}, {`\Aa`, `\A or \z`},
		{`\ba`, "word boundaries"}, {`a\B`, "word boundaries"},
		{`\p{L}`, "Unicode classes"}, {`\pN`, "Unicode classes"}, {`\PL`, "Unicode classes"}, {`[\pL]`, "Unicode classes"},
		{`a.b`, `use [^\n] instead`}, {`.*`, `use [^\n] instead`},
		{`^a`, "^ or $"}, {`a$`, "^ or $"},
		{`[[.a.]]`, "[. or [="}, {`[[=a=]]`, "[. or [="},
		{`[\D]`, `\D, \S or \W`}, {`[a\S]`, `\D, \S or \W`}, {`[\W]`, `\D, \S or \W`},
		{`(a)\1`, "backreferences"}, {`\0`, "backreferences"}, {`\12`, "backreferences"},
		{`\x41B`, "hex escape"}, {`\x{41}`, "hex escape"}, {`a\x4`, "hex escape"},
		{`\v`, `\v`},
		{`[a[b]]`, "[ inside a bracket expression"}, {`[a&&b]`, "&&"}, {`[[:^alpha:]]`, "[:name:]"},
		{`[[:alpha:]]+`, "[:name:]"}, {`[[:]`, "[:name:]"}, {`[[:](?i)a`, "[:name:]"}, {`[a[:digit:]]`, "[:name:]"},
		{`[a-z0-9-_]`, `write \-`}, {`[a-c-e]`, `write \-`}, {`[\d-z]`, `write \-`}, {`[\w-.]`, `write \-`}, {`[A-Za-z0-9-_.]+`, `write \-`},
		{`[a-\x7A-z]`, `write \-`}, {`[0-\x39-_]`, `write \-`}, {`[\x30-\x39-_]`, `write \-`},
		{`[!-[:alpha:]]`, "[ inside a bracket expression"}, {`[!-[.a.]]`, "[ inside a bracket expression"}, {`[!-[=a=]]`, "[ inside a bracket expression"},
		{`a{,3}`, "a literal { as"}, {`a{x}`, "a literal { as"}, {`a{2`, "a literal { as"}, {`{`, "a literal { as"},
		{`(a`, "is invalid"}, {`a)`, "is invalid"}, {`a**`, "is invalid"}, {`[b-a]`, "is invalid"}, {`a\`, "is invalid"},
	} {
		err := checkRegex(tc[0])
		if err == nil || !strings.Contains(err.Error(), tc[1]) || !strings.HasPrefix(err.Error(), "REGEX pattern ") {
			t.Errorf("%s: %v, want %q", tc[0], err, tc[1])
		}
	}
}

func TestRegexAccepted(t *testing.T) {
	for _, p := range []string{
		``, `abc`, `[0-9]{3}`, `\d{3}-\d{4}`, `[A-Z][a-z]*`, `(a|b)+c?`, `[^\n]+`, `x\ny`, `[]a]`, `[^]a]`,
		`\.`, `[.]`, `[$^]`, `a{255}`, `a{2,}`, `a{0,255}`, `(?:ab)+`, `\x41-`, `[0-9]+(\.[0-9]+)?`, `(a+)?`, `\{`,
		`\w+@\w+`, `[\d\s]+`, `[a-]`, `[-a]`, `[a\-b]`, `[a-z-]`, `[^-a]`, `[a-z0-9\-_]`, `[\d-]`, `[a-\x7A]`, `[a-\x7A-]`, `[\x30-\x39]`, `a||b`, `(a?)*`,
	} {
		if err := checkRegex(p); err != nil {
			t.Errorf("%q: %v", p, err)
		}
	}
}

func TestRegexBounds(t *testing.T) {
	nest := func(n int) string { return strings.Repeat("(", n) + "a" + strings.Repeat(")", n) }
	for _, p := range []string{strings.Repeat("a", 1000), strings.Repeat("é", 1000), nest(20), `a{255}`, `(a{2})?`, `(?:abcdefghijklmnop){250}`, strings.Repeat(`[^\n]{0,250}`, 16)} {
		if err := checkRegex(p); err != nil {
			t.Errorf("%.40q: %v", p, err)
		}
	}
	for _, tc := range [][2]string{
		{strings.Repeat("a", 1001), "too long (1,001 characters). Maximum length is 1,000 characters"},
		{strings.Repeat("é", 1001), "too long (1,001 characters)"},
		{nest(21), "more than 20 deep"},
		{`(a+)+`, "already repeated"}, {`(a*)*`, "already repeated"}, {`(a+){2}`, "already repeated"},
		{`(a{2}){3}`, "already repeated"}, {`(a{2})*`, "already repeated"}, {`(a{2}){0,1}`, "already repeated"},
		{`(x(a*))+`, "already repeated"}, {`(a+)+$`, ""},
		{`a{256}`, "more than 255 times"}, {`a{1000}`, "more than 255 times"}, {`a{0,256}`, "more than 255 times"},
		{`a{1000}{1000}`, ""}, {`a{99999999999}`, "more than 255 times"},
		{`(?:abcdefghijklmnop){251}`, "expand to more than 4,000"}, {strings.Repeat(`[^\n]{0,250}`, 17), "expand to more than 4,000"},
	} {
		err := checkRegex(tc[0])
		if err == nil || !strings.Contains(err.Error(), tc[1]) {
			t.Errorf("%.40q: %v, want %q", tc[0], err, tc[1])
		}
	}
}

// The tree walk refuses what the spelling check already refuses, so a gap in
// one is caught by the other.
func TestRegexWalkAllowlist(t *testing.T) {
	for _, tc := range []struct {
		p    string
		want error
	}{
		// With Perl flags ^ parses as the beginning of the text.
		{`a.b`, errRegexDot}, {`^a`, errRegexTextAnchor}, {`a\z`, errRegexTextAnchor}, {`\ba`, errRegexBoundary},
		{`(a+)+`, errRegexNested}, {`a{300}`, errRegexCount}, {`(?i)a`, errRegexFlags}, {`[0-9]{3}`, nil},
	} {
		re, err := syntax.Parse(tc.p, syntax.Perl)
		if err != nil {
			t.Fatal(tc.p, err)
		}
		if got := walkRegex(re, false, false); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.p, got, tc.want)
		}
	}
}

func TestRegexCompileRefusals(t *testing.T) {
	for _, tc := range []struct {
		src  string
		ctx  Context
		code string
		msg  string
		col  int
	}{
		{`REGEX(Text__c, Text__c)`, ContextValidation, CodeWrongArgType, "Expected a text literal", 16},
		{`REGEX(Text__c, 'a' & 'b')`, ContextValidation, CodeWrongArgType, "Expected a text literal", 20},
		{`REGEX(Text__c, 'a.b')`, ContextValidation, CodeWrongArgType, `can't use . (any character), whose newline handling differs; use [^\n] instead`, 16},
		{`REGEX('x', '\\d+\\b')`, ContextDefault, CodeWrongArgType, "word boundaries", 12},
		{`REGEX(Text__c, '(a+)+')`, ContextValidation, CodeWrongArgType, "already repeated", 16},
		{`REGEX(Text__c)`, ContextValidation, CodeWrongArgCount, "Expected 2, received 1", 1},
		{`REGEX(1, 'a')`, ContextValidation, CodeWrongArgType, "Expected Text, received Number", 7},
		{`REGEX(Text__c, 'a')`, ContextField, CodeUnsupportedFunction, "REGEX is not available in formula fields", 1},
	} {
		p := Check(probeSnapshot(), "Probe__c", tc.src, Options{Type: TAny, Context: tc.ctx})
		if len(p) != 1 || p[0].Code != tc.code || !strings.Contains(p[0].Message, tc.msg) || p[0].Pos != (Pos{1, tc.col}) {
			t.Errorf("%s: %v", tc.src, p)
		}
	}
	for _, src := range []string{`REGEX(Text__c, '[0-9]{3}')`, `REGEX(Text__c, '\\d{3}') && REGEX('x', 'x\ny')`} {
		if p := Check(probeSnapshot(), "Probe__c", src, Options{Type: TBool, Context: ContextValidation}); len(p) > 0 {
			t.Errorf("%s: %v", src, p)
		}
	}
}

// TestRegexEval writes each pattern as formula source.
func TestRegexEval(t *testing.T) {
	tx, _, s := newProbeTenant(t)
	for _, tc := range []struct {
		pattern string
		text    any
		want    bool
	}{
		{`[0-9]{3}`, "123", true}, {`[0-9]{3}`, "1234", false}, {`[0-9]{3}`, "x123", false},
		{`[0-9]{3}`, "", false}, {`[0-9]{3}`, nil, false},
		{`a|b`, "a", true}, {`a|b`, "ab", false},
		{`x[^a]y`, "x\ny", true}, {`x\ny`, "x\ny", true}, {`x\ny`, "xny", false},
		{`\\d{3}`, "123", true}, {`[^\n]+`, "a\nb", false}, {`[^\n]+`, "ab", true},
		{``, "", false}, {`(a?)*`, "aaa", true},
		// Classes are ASCII whatever the database locale.
		{`\\w+`, "abc_1", true}, {`\\w+`, "é", false}, {`\\d`, "٣", false}, {`\\s`, "\u00a0", false}, {`[a-z]+`, "é", false},
		// The largest accepted expansions compile in PostgreSQL.
		{`(?:abcdefghijklmnop){250}`, "x", false}, {strings.Repeat(`[^\n]{0,250}`, 16), "ab", true},
		{"abcdefghijklmnopqrstuvwxyz" + strings.Repeat(`[a-z]{0,250}`, 15), "x", false}, {altDigits(100), "x", false},
		// A - at either end of a class, or escaped, is literal in PostgreSQL too.
		{`[a-]`, "-", true}, {`[-a]`, "-", true}, {`[a\\-b]`, "-", true}, {`[a-z-]+`, "q-", true}, {`[^-a]`, "-", false},
		{`[\\d-]`, "-", true}, {`[a-z0-9\\-_]`, "-", true}, {`[a-\\x7A]`, "z", true}, {`[a-\\x7A-]`, "-", true}, {`[\\x30-\\x39]`, "5", true},
	} {
		src := "REGEX(Text__c, '" + tc.pattern + "')"
		got := evalIn(t, tx, s, ContextValidation, src, TBool, map[string]any{"Text__c": tc.text})
		if got[0] != (Result{Value: tc.want}) {
			t.Errorf("%s on %q: %+v, want %v", src, tc.text, got[0], tc.want)
		}
	}
	// An error in the text propagates.
	if got := evalIn(t, tx, s, ContextValidation, "REGEX(TEXT(1/0), 'a')", TBool, map[string]any{}); got[0] != (Result{Err: true}) {
		t.Fatal(got)
	}
}

// altDigits is n branches of \d{255} and two letters: Go's parser factors
// the shared \d{255} out, PostgreSQL compiles each branch.
func altDigits(n int) string {
	branches := make([]string, n)
	for i := range branches {
		branches[i] = `\\d{255}` + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	return strings.Join(branches, "|")
}
