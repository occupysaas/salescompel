package formula

import (
	"slices"
	"strings"
	"testing"
)

func parsed(t *testing.T, src string) Node {
	t.Helper()
	n, p := Parse(src)
	if n == nil || len(p) > 0 {
		t.Fatalf("Parse(%q) = %v, %v", src, n, p)
	}
	return n
}
func TestParsePrecedence(t *testing.T) {
	n := parsed(t, "1 || 2 && 3 = 4 & 5 + 6 * -7 ^ 8")
	for i, op := range []string{"||", "&&", "=", "&", "+", "*"} {
		b := n.(*Binary)
		if b.Op != op || b.L.(*Number).Text != string(rune('1'+i)) {
			t.Fatalf("unexpected binary node %#v", b)
		}
		n = b.R
	}
	u := n.(*Unary)
	b := u.X.(*Binary)
	if u.Op != "-" || b.Op != "^" || b.L.(*Number).Text != "7" || b.R.(*Number).Text != "8" {
		t.Fatal(u, b)
	}
}
func TestParseComments(t *testing.T) {
	for _, src := range []string{"/* x */ 1", "/* x\ny */ 1"} {
		n := parsed(t, src).(*Number)
		if n.Text != "1" || n.Pos().Col != len(src[strings.LastIndex(src, "\n")+1:]) {
			t.Fatal(n)
		}
	}
}
func TestParseStrings(t *testing.T) {
	for _, src := range []string{`'a\'\"\\\n'`, `"a\'\"\\\n"`} {
		if got := parsed(t, src).(*String).Value; got != "a'\"\\\n" {
			t.Errorf("%q decoded to %q", src, got)
		}
	}
}
func TestParseOperatorsAliases(t *testing.T) {
	for op, want := range map[string]string{"=": "=", "==": "=", "!=": "!=", "<>": "!=", "<=": "<=", ">=": ">=", "<": "<", ">": ">"} {
		if got := parsed(t, "a"+op+"b").(*Binary).Op; got != want {
			t.Errorf("%s became %s", op, got)
		}
	}
}
func TestParseCaseInsensitiveNames(t *testing.T) {
	for _, name := range []string{"if", "IF"} {
		c := parsed(t, name+"(TRUE,false,NULL)").(*Call)
		if c.Name != "IF" || len(c.Args) != 3 || !c.Args[0].(*Bool).Value || c.Args[1].(*Bool).Value {
			t.Fatal(c)
		}
		if _, ok := c.Args[2].(*Null); !ok {
			t.Fatal(c.Args)
		}
	}
}
func TestParseReferencesAndCalls(t *testing.T) {
	c := parsed(t, "f(Account__r.MyField__c, g(), 001.20)").(*Call)
	if !slices.Equal(c.Args[0].(*Ref).Parts, []string{"Account__r", "MyField__c"}) || len(c.Args[1].(*Call).Args) != 0 || c.Args[2].(*Number).Text != "001.20" {
		t.Fatal(c)
	}
}
func TestParseErrors(t *testing.T) {
	for src, pos := range map[string]Pos{"(1": {1, 3}, "\n ,": {2, 2}, "\n 'open": {2, 2}, "'é' @": {1, 5}, "A.": {1, 3}, "F(1,)": {1, 5}, "1 /*": {1, 3}, "1 2": {1, 3}} {
		n, p := Parse(src)
		if n != nil || len(p) != 1 || p[0].Code != "syntax" || p[0].Message == "" || p[0].Pos != pos {
			t.Errorf("Parse(%q) = %v, %v", src, n, p)
		}
	}
}
func TestParseDepth(t *testing.T) {
	for _, pair := range [][2]string{{"(", ")"}, {"!", ""}, {"F(", ")"}, {"1^", ""}} {
		parsed(t, strings.Repeat(pair[0], 64)+"1"+strings.Repeat(pair[1], 64))
		_, p := Parse(strings.Repeat(pair[0], 65) + "1" + strings.Repeat(pair[1], 65))
		if len(p) != 1 || p[0].Code != "too-complex" {
			t.Fatal(pair, p)
		}
	}
}
