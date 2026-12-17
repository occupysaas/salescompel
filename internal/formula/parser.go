package formula

const maxDepth = 64

// Zero means the operator has no binding in that position. Binary operators
// group from the left when right is greater than left.
var precedence = map[string]struct{ left, right, prefix int }{
	"||": {1, 2, 0}, "&&": {2, 3, 0},
	"=": {3, 4, 0}, "==": {3, 4, 0}, "!=": {3, 4, 0}, "<>": {3, 4, 0}, "<": {3, 4, 0}, "<=": {3, 4, 0}, ">": {3, 4, 0}, ">=": {3, 4, 0},
	"&": {4, 5, 0}, "+": {5, 6, 8}, "-": {5, 6, 8}, "^": {6, 7, 0}, "*": {7, 8, 0}, "/": {7, 8, 0}, "!": {0, 0, 8},
}

type parser struct {
	lex      lexer
	tok      token
	problems []Problem
}

func Parse(src string) (Node, []Problem) {
	return parse(src, false)
}
func parse(src string, flow bool) (Node, []Problem) {
	p := parser{lex: lexer{rest: src, pos: Pos{1, 1}, flow: flow}}
	p.advance()
	n := p.expr(1, 0)
	if len(p.problems) == 0 && p.tok.kind != end {
		p.syntax("Extra '" + p.tok.text + "'")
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
	message := "Syntax error"
	if msg != "" {
		message += ". " + msg
	}
	p.problems = []Problem{{Code: CodeSyntax, Message: message, Pos: p.tok.pos}}
	return nil
}
func (p *parser) consume(mark string) bool {
	if p.tok.kind != punctuation || p.tok.text != mark {
		return false
	}
	p.advance()
	return true
}

func (p *parser) canNest(depth int) bool {
	if depth < maxDepth {
		return true
	}
	p.problems = []Problem{{Code: CodeTooComplex, Message: "Formula nesting exceeds 64", Pos: p.tok.pos}}
	return false
}
func (p *parser) expr(min, depth int) Node {
	left := p.primary(depth)
	for left != nil && p.tok.kind == operator {
		binding := precedence[p.tok.text]
		if binding.left < min {
			break
		}
		op := p.tok
		p.advance()
		if !p.canNest(depth) {
			return nil
		}
		right := p.expr(binding.right, depth+1)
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
	case mergeReference:
		p.advance()
		return &mergeField{loc, t.text}
	case number:
		p.advance()
		return &Number{loc, t.text}
	case quoted:
		p.advance()
		return &String{loc, t.text}
	case identifier:
		p.advance()
		return p.name(t, depth)
	case globalReference:
		p.advance()
		return p.global(t)
	case operator:
		if prefix := precedence[t.text].prefix; prefix > 0 {
			if !p.canNest(depth) {
				return nil
			}
			p.advance()
			x := p.expr(prefix, depth+1)
			if x == nil {
				return nil
			}
			return &Unary{loc, t.text, x}
		}
	case punctuation:
		if p.consume("(") {
			if !p.canNest(depth) {
				return nil
			}
			x := p.expr(1, depth+1)
			if x == nil {
				return nil
			}
			if !p.consume(")") {
				return p.syntax(" Missing ')'")
			}
			return x
		}
	}
	if t.kind == end {
		return p.syntax(" Found 'end of formula'")
	}
	return p.syntax(" Found '" + t.text + "'")
}
func (p *parser) name(t token, depth int) Node {
	loc := location{t.pos}
	name := upperIdentifier(t.text)
	if p.consume("(") {
		if !p.canNest(depth) {
			return nil
		}
		c := &Call{location: loc, Name: name}
		if p.consume(")") {
			return c
		}
		for {
			arg := p.expr(1, depth+1)
			if arg == nil {
				return nil
			}
			c.Args = append(c.Args, arg)
			if p.consume(")") {
				return c
			}
			if !p.consume(",") {
				return p.syntax(" Missing ')'")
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

// global reads $Name.Field after the $ token t. The name follows the $
// directly; the parts after it may be spaced like a field path.
func (p *parser) global(t token) Node {
	if p.tok.kind != identifier || p.tok.pos != (Pos{t.pos.Line, t.pos.Col + 1}) {
		return p.syntax("Expected a global name after '$'")
	}
	parts := []string{p.tok.text}
	p.advance()
	for p.consume(".") {
		if p.tok.kind != identifier {
			return p.syntax("Expected a field name")
		}
		parts = append(parts, p.tok.text)
		p.advance()
	}
	if len(parts) < 2 {
		return p.syntax("Expected a field name")
	}
	return &Global{location{t.pos}, parts}
}

func upperIdentifier(name string) string {
	b := []byte(name)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 'a' + 'A'
		}
	}
	return string(b)
}
