package soql

import (
	"errors"
	"strings"
	"testing"

	"salescompel/internal/contract"
)

// Builders for a query with `levels` queries nested below the root, so the
// innermost query is at parser depth levels+1.
const (
	depthLeaf        = "SELECT Id FROM Leaf"
	depthChildOpen   = "SELECT Id, ("
	depthChildClose  = ") FROM Account"
	depthSemiOpen    = "SELECT Id FROM Account WHERE Id IN ("
	depthSemiClose   = ")"
	depthMixPairOpen = depthChildOpen + "SELECT Id FROM Contact WHERE Id IN ("
	depthMixPairEnd  = depthSemiClose + depthChildClose
)

func depthChild(levels int) string {
	return strings.Repeat(depthChildOpen, levels) + depthLeaf + strings.Repeat(depthChildClose, levels)
}

func depthSemi(levels int) string {
	return strings.Repeat(depthSemiOpen, levels) + depthLeaf + strings.Repeat(depthSemiClose, levels)
}

// depthMix alternates child selects and semi-joins; an odd level count
// adds one more child select outermost.
func depthMix(levels int) string {
	pairs := levels / 2
	s := strings.Repeat(depthMixPairOpen, pairs) + depthLeaf + strings.Repeat(depthMixPairEnd, pairs)
	if levels%2 == 1 {
		s = depthChildOpen + s + depthChildClose
	}
	return s
}

var depthShapes = map[string]func(int) string{
	"child": depthChild,
	"semi":  depthSemi,
	"mix":   depthMix,
}

func isSubqueryDepthErr(err error) bool {
	var want *contract.APIError
	if !errors.As(subqueryTooDeep(), &want) {
		return false
	}
	var ae *contract.APIError
	return errors.As(err, &ae) && ae.Code == want.Code && ae.Message == want.Message
}

// F48-15: subqueries at the limit parse; one level more is refused.
func TestParseSubqueryDepthLimit(t *testing.T) {
	for name, build := range depthShapes {
		if _, err := Parse(build(maxSubqueryLevels)); err != nil {
			t.Errorf("%s at limit: %v", name, err)
		}
		_, err := Parse(build(maxSubqueryLevels + 1))
		if !isSubqueryDepthErr(err) {
			t.Errorf("%s over limit: error = %v, want subquery depth error", name, err)
		}
	}
}

// The depth is the nesting, not the number of subqueries: siblings each at
// one level below the root parse, however many there are.
func TestParseSubqueryDepthSiblings(t *testing.T) {
	sibling := "(" + depthLeaf + ")"
	text := "SELECT Id, " + strings.Repeat(sibling+", ", maxSubqueryLevels+1) + sibling + " FROM Account"
	if _, err := Parse(text); err != nil {
		t.Errorf("siblings: %v", err)
	}
	// FOR VIEW still sees the root at depth 1 after the subqueries return.
	if _, err := Parse(depthChild(maxSubqueryLevels) + " FOR VIEW"); err != nil {
		t.Errorf("FOR VIEW after deepest subquery: %v", err)
	}
}

// The deepest nest that fits under maxQueryChars is refused for its depth,
// and a 20,000-deep nest, given to the parser directly so the text length
// check does not stop it first, returns the depth error without a panic.
func TestParseSubqueryDepthHuge(t *testing.T) {
	for name, build := range depthShapes {
		per := len(build(1)) - len(build(0))
		if name == "mix" {
			per = (len(build(2)) - len(build(0))) / 2
		}
		n := (maxQueryChars - len(depthLeaf)) / per
		for len(build(n)) > maxQueryChars {
			n--
		}
		if n <= maxSubqueryLevels+1 {
			t.Fatalf("%s: only %d levels fit under maxQueryChars", name, n)
		}
		if _, err := Parse(build(n)); !isSubqueryDepthErr(err) {
			t.Errorf("%s at %d levels: error = %v, want subquery depth error", name, n, err)
		}

		toks, err := Lex(build(20_000))
		if err != nil {
			t.Fatalf("%s: lex: %v", name, err)
		}
		p := &parser{toks: toks}
		if _, err := p.query(); !isSubqueryDepthErr(err) {
			t.Errorf("%s at 20000 levels: error = %v, want subquery depth error", name, err)
		}
		if p.depth != 0 {
			t.Errorf("%s: depth after refusal = %d, want 0", name, p.depth)
		}
		if _, err := Parse(build(20_000)); err == nil {
			t.Errorf("%s at 20000 levels: Parse accepted it", name)
		}
	}
}
