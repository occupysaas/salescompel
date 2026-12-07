package mdapi

import (
	"errors"
	"strings"
	"testing"
)

func TestParseTreeRefuses(t *testing.T) {
	for _, s := range []string{"<!DOCTYPE x><x/>", "<x>&external;</x>", strings.Repeat("<x>", 65) + strings.Repeat("</x>", 65), `<?xml version="1.0" encoding="latin1"?><x/>`, strings.Repeat(" ", 5<<20) + "<x/>"} {
		_, e := ParseTree("test", []byte(s))
		var p *ParseError
		if !errors.As(e, &p) {
			t.Fatal(e)
		}
	}
}

func tree(t *testing.T, s string) *Node {
	t.Helper()
	n, e := ParseTree("test", []byte(s))
	if e != nil {
		t.Fatal(e)
	}
	return n
}

func TestParseTreeLineColumn(t *testing.T) {
	n := tree(t, "<CustomObject>\n<fields>\n<fullName>Compat_P35_Bad__c</fullName>\n<label>Compat_P35_Bad</label>\n\n        <type>NotARealType</type>\n</fields></CustomObject>")
	v := n.Children[0].Children[2]
	if v.Line != 6 || v.Col != 34 {
		t.Fatal(v)
	}
}
