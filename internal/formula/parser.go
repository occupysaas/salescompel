package formula

import "strings"

const maxDepth = 64

// Prefix operators use the "prefix" row. A higher value binds more tightly.
var precedence = map[string]int{
	"||": 1, "&&": 2,
	"=": 3, "==": 3, "!=": 3, "<>": 3, "<": 3, "<=": 3, ">": 3, ">=": 3,
	"&": 4, "+": 5, "-": 5, "*": 6, "/": 6, "prefix": 7, "^": 8,
}

type parser struct {
	lex      lexer
	tok      token
	problems []Problem
}

func Parse(src string) (Node, []Problem) {
	p := parser{lex: lexer{src, Pos{1, 1}}}
	p.advance()
	n := p.expr(1, 0)
	if len(p.problems) == 0 && p.tok.kind != end {
		p.syntax("Unexpected trailing input")
	}
	if len(p.problems) > 0 {
		return nil, p.problems
	}
	return n, nil
}
func (p *parser) advance() { p.tok = p.lex.next() }
func (p *parser) syntax(msg string) Node {
	if p.tok.kind == invalid {
		msg = p.tok.text
	}
	p.problems = []Problem{{CodeSyntax, "Syntax error. " + msg, p.tok.pos}}
	return nil
}
func (p *parser) consume(mark string) bool {
	if p.tok.kind != punctuation || p.tok.text != mark {
		return false
	}
	p.advance()
	return true
}

// nested checks the limit before entering another recursive expression.
func (p *parser) nested(min, depth int) Node {
	if depth >= maxDepth {
		p.problems = []Problem{{CodeTooComplex, "Formula nesting exceeds 64", p.tok.pos}}
		return nil
	}
	return p.expr(min, depth+1)
}
func (p *parser) expr(min, depth int) Node {
	left := p.primary(depth)
	for left != nil && p.tok.kind == operator && precedence[p.tok.text] >= min {
		op := p.tok
		p.advance()
		next := precedence[op.text] + 1
		if op.text == "^" {
			next--
		} // Exponentiation groups from the right.
		right := p.nested(next, depth)
		if right == nil {
			return nil
		}
		switch op.text {
		case "==":
			op.text = "="
		case "<>":
			op.text = "!="
		}
		left = &Binary{location{op.pos}, op.text, left, right}
	}
	return left
}
func (p *parser) primary(depth int) Node {
	t := p.tok
	loc := location{t.pos}
	switch t.kind {
	case number:
		p.advance()
		return &Number{loc, t.text}
	case quoted:
		p.advance()
		return &String{loc, t.text}
	case identifier:
		p.advance()
		return p.name(t, depth)
	case operator:
		if t.text == "-" || t.text == "!" {
			p.advance()
			x := p.nested(precedence["prefix"], depth)
			if x == nil {
				return nil
			}
			return &Unary{loc, t.text, x}
		}
	case punctuation:
		if p.consume("(") {
			x := p.nested(1, depth)
			if x == nil {
				return nil
			}
			if !p.consume(")") {
				return p.syntax("Missing ')'")
			}
			return x
		}
	}
	return p.syntax("Expected an expression")
}
func (p *parser) name(t token, depth int) Node {
	loc := location{t.pos}
	name := strings.ToUpper(t.text)
	if p.consume("(") {
		c := &Call{location: loc, Name: name}
		if p.consume(")") {
			return c
		}
		for {
			arg := p.nested(1, depth)
			if arg == nil {
				return nil
			}
			c.Args = append(c.Args, arg)
			if p.consume(")") {
				return c
			}
			if !p.consume(",") {
				return p.syntax("Expected ',' or ')'")
			}
		}
	}
	switch name {
	case "TRUE", "FALSE":
		return &Bool{loc, name == "TRUE"}
	case "NULL":
		return &Null{loc}
	}
	parts := []string{t.text}
	for p.consume(".") {
		if p.tok.kind != identifier {
			return p.syntax("Expected a field name")
		}
		parts = append(parts, p.tok.text)
		p.advance()
	}
	return &Ref{loc, parts}
}
