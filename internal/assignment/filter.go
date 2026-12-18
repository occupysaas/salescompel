package assignment

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Expr is a parsed boolean filter over the criteria items of one entry. Item
// numbers are 1-based in the filter text and 0-based in Eval's input. The
// zero Expr matches nothing.
type Expr struct{ root *node }

type node struct {
	op   byte // 'n' item, '!' not, '&' and, '|' or
	item int  // 0-based, for 'n'
	kids []*node
}

// Eval reports whether the filter holds for the item results v. An item
// beyond the end of v counts as false.
func (e Expr) Eval(v []bool) bool {
	if e.root == nil {
		return false
	}
	return e.root.eval(v)
}

func (n *node) eval(v []bool) bool {
	switch n.op {
	case 'n':
		return n.item < len(v) && v[n.item]
	case '!':
		return !n.kids[0].eval(v)
	case '&':
		for _, k := range n.kids {
			if !k.eval(v) {
				return false
			}
		}
		return true
	default:
		for _, k := range n.kids {
			if k.eval(v) {
				return true
			}
		}
		return false
	}
}

// ParseBooleanFilter parses a filter such as "1 AND (2 OR NOT 3)" over n
// items. AND, OR and NOT match in any case; NOT binds tighter than AND, and
// AND tighter than OR. An empty filter joins all n items with AND (with no
// items it always holds).
func ParseBooleanFilter(s string, n int) (Expr, error) {
	toks, err := lex(s)
	if err != nil {
		return Expr{}, err
	}
	if len(toks) == 0 {
		all := &node{op: '&'}
		for i := 0; i < n; i++ {
			all.kids = append(all.kids, &node{op: 'n', item: i})
		}
		return Expr{all}, nil
	}
	p := &filterParser{toks: toks, n: n}
	root, err := p.or()
	if err != nil {
		return Expr{}, err
	}
	if p.pos < len(p.toks) {
		return Expr{}, fmt.Errorf("boolean filter %q: unexpected %q", s, p.toks[p.pos])
	}
	return Expr{root}, nil
}

// lex splits a filter into numbers, words and parentheses.
func lex(s string) ([]string, error) {
	var toks []string
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '(' || c == ')':
			toks = append(toks, string(c))
			i++
		case c >= '0' && c <= '9', c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z':
			j := i
			for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] >= 'A' && s[j] <= 'Z' || s[j] >= 'a' && s[j] <= 'z') {
				j++
			}
			toks = append(toks, s[i:j])
			i = j
		default:
			return nil, fmt.Errorf("boolean filter %q: unexpected character %q", s, c)
		}
	}
	return toks, nil
}

type filterParser struct {
	toks []string
	pos  int
	n    int
}

var errFilterEnd = errors.New("boolean filter ends too early")

func (p *filterParser) peek() string {
	if p.pos < len(p.toks) {
		return p.toks[p.pos]
	}
	return ""
}

func (p *filterParser) or() (*node, error) {
	return p.chain("OR", '|', p.and)
}

func (p *filterParser) and() (*node, error) {
	return p.chain("AND", '&', p.not)
}

// chain reads operands joined by the keyword word into one node.
func (p *filterParser) chain(word string, op byte, operand func() (*node, error)) (*node, error) {
	first, err := operand()
	if err != nil {
		return nil, err
	}
	out := first
	for strings.EqualFold(p.peek(), word) {
		p.pos++
		next, err := operand()
		if err != nil {
			return nil, err
		}
		if out == first {
			out = &node{op: op, kids: []*node{first}}
		}
		out.kids = append(out.kids, next)
	}
	return out, nil
}

func (p *filterParser) not() (*node, error) {
	if strings.EqualFold(p.peek(), "NOT") {
		p.pos++
		inner, err := p.not()
		if err != nil {
			return nil, err
		}
		return &node{op: '!', kids: []*node{inner}}, nil
	}
	return p.primary()
}

func (p *filterParser) primary() (*node, error) {
	tok := p.peek()
	if tok == "" {
		return nil, errFilterEnd
	}
	p.pos++
	if tok == "(" {
		inner, err := p.or()
		if err != nil {
			return nil, err
		}
		if p.peek() != ")" {
			return nil, errors.New("boolean filter: a parenthesis is not closed")
		}
		p.pos++
		return inner, nil
	}
	if tok[0] < '0' || tok[0] > '9' {
		return nil, fmt.Errorf("boolean filter: unexpected %q", tok)
	}
	k, err := strconv.Atoi(tok)
	if err != nil || k < 1 || k > p.n {
		return nil, fmt.Errorf("boolean filter: %s is not a criteria item number from 1 to %d", tok, p.n)
	}
	return &node{op: 'n', item: k - 1}, nil
}
