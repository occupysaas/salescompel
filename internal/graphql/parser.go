package graphql

import "fmt"

// Parse parses one GraphQL request document. Only the executable grammar is
// accepted: operations, fragments, selections, arguments and values.
func Parse(src string) (*Document, error) {
	p := &parser{lex: newLexer(src)}
	if err := p.advance(); err != nil {
		return nil, err
	}
	return p.document()
}

// maxNesting bounds how deeply a document may nest selection sets, values and
// type references. The executor caps field depth at five, so a few dozen
// levels only refuses pathological documents, never a real query.
const maxNesting = 64

type parser struct {
	lex   *lexer
	tok   token
	depth int
}

// enter counts one nesting level and refuses a document past the limit.
func (p *parser) enter() error {
	p.depth++
	if p.depth > maxNesting {
		return p.errorf("the document nests more than %d levels deep", maxNesting)
	}
	return nil
}

func (p *parser) leave() { p.depth-- }

func (p *parser) advance() error {
	t, err := p.lex.next()
	if err != nil {
		return err
	}
	p.tok = t
	return nil
}

func (p *parser) atPunct(s string) bool { return p.tok.kind == tokPunct && p.tok.text == s }
func (p *parser) atName(s string) bool  { return p.tok.kind == tokName && p.tok.text == s }

func (p *parser) errorf(format string, args ...any) error {
	return &SyntaxError{Pos: p.tok.pos, Message: fmt.Sprintf(format, args...)}
}

func (p *parser) expectPunct(s string) error {
	if !p.atPunct(s) {
		return p.errorf("expected %q", s)
	}
	return p.advance()
}

func (p *parser) expectName() (string, error) {
	if p.tok.kind != tokName {
		return "", p.errorf("expected a name")
	}
	name := p.tok.text
	return name, p.advance()
}

func (p *parser) document() (*Document, error) {
	doc := &Document{Fragments: map[string]*FragmentDefinition{}}
	for p.tok.kind != tokEOF {
		switch {
		case p.atPunct("{"):
			sel, err := p.selectionSet()
			if err != nil {
				return nil, err
			}
			doc.Operations = append(doc.Operations, &Operation{Type: Query, Selections: sel, Pos: p.tok.pos})
		case p.atName("query") || p.atName("mutation") || p.atName("subscription"):
			op, err := p.operation()
			if err != nil {
				return nil, err
			}
			doc.Operations = append(doc.Operations, op)
		case p.atName("fragment"):
			frag, err := p.fragment()
			if err != nil {
				return nil, err
			}
			if _, dup := doc.Fragments[frag.Name]; dup {
				return nil, p.errorf("duplicate fragment %q", frag.Name)
			}
			doc.Fragments[frag.Name] = frag
		default:
			return nil, p.errorf("expected an operation or fragment")
		}
	}
	if len(doc.Operations) == 0 {
		return nil, p.errorf("the document has no operation")
	}
	return doc, nil
}

func (p *parser) operation() (*Operation, error) {
	op := &Operation{Type: OperationType(p.tok.text), Pos: p.tok.pos}
	if err := p.advance(); err != nil {
		return nil, err
	}
	if p.tok.kind == tokName {
		op.Name = p.tok.text
		if err := p.advance(); err != nil {
			return nil, err
		}
	}
	if p.atPunct("(") {
		defs, err := p.variableDefinitions()
		if err != nil {
			return nil, err
		}
		op.Variables = defs
	}
	dirs, err := p.directives()
	if err != nil {
		return nil, err
	}
	op.Directives = dirs
	if !p.atPunct("{") {
		return nil, p.errorf("expected a selection set")
	}
	op.Selections, err = p.selectionSet()
	return op, err
}

func (p *parser) variableDefinitions() ([]*VariableDefinition, error) {
	if err := p.advance(); err != nil { // (
		return nil, err
	}
	var out []*VariableDefinition
	for !p.atPunct(")") {
		pos := p.tok.pos
		if err := p.expectPunct("$"); err != nil {
			return nil, err
		}
		name, err := p.expectName()
		if err != nil {
			return nil, err
		}
		if err := p.expectPunct(":"); err != nil {
			return nil, err
		}
		typ, err := p.typeNode()
		if err != nil {
			return nil, err
		}
		def := &VariableDefinition{Name: name, Type: typ, Pos: pos}
		if p.atPunct("=") {
			if err := p.advance(); err != nil {
				return nil, err
			}
			if def.Default, err = p.value(true); err != nil {
				return nil, err
			}
		}
		if def.Directives, err = p.directives(); err != nil {
			return nil, err
		}
		out = append(out, def)
	}
	return out, p.advance() // )
}

func (p *parser) typeNode() (*TypeNode, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer p.leave()
	n := &TypeNode{}
	if p.atPunct("[") {
		if err := p.advance(); err != nil {
			return nil, err
		}
		elem, err := p.typeNode()
		if err != nil {
			return nil, err
		}
		if err := p.expectPunct("]"); err != nil {
			return nil, err
		}
		n.Elem = elem
	} else {
		name, err := p.expectName()
		if err != nil {
			return nil, err
		}
		n.Name = name
	}
	if p.atPunct("!") {
		n.NonNull = true
		if err := p.advance(); err != nil {
			return nil, err
		}
	}
	return n, nil
}

func (p *parser) fragment() (*FragmentDefinition, error) {
	pos := p.tok.pos
	if err := p.advance(); err != nil { // fragment
		return nil, err
	}
	if p.atName("on") {
		return nil, p.errorf("fragment name must not be \"on\"")
	}
	name, err := p.expectName()
	if err != nil {
		return nil, err
	}
	if !p.atName("on") {
		return nil, p.errorf("expected \"on\"")
	}
	if err := p.advance(); err != nil {
		return nil, err
	}
	cond, err := p.expectName()
	if err != nil {
		return nil, err
	}
	dirs, err := p.directives()
	if err != nil {
		return nil, err
	}
	sel, err := p.selectionSet()
	if err != nil {
		return nil, err
	}
	return &FragmentDefinition{Name: name, TypeCondition: cond, Directives: dirs, Selections: sel, Pos: pos}, nil
}

func (p *parser) selectionSet() ([]Selection, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer p.leave()
	if err := p.expectPunct("{"); err != nil {
		return nil, err
	}
	var out []Selection
	for !p.atPunct("}") {
		if p.tok.kind == tokEOF {
			return nil, p.errorf("unterminated selection set")
		}
		sel, err := p.selection()
		if err != nil {
			return nil, err
		}
		out = append(out, sel)
	}
	if len(out) == 0 {
		return nil, p.errorf("expected at least one selection")
	}
	return out, p.advance() // }
}

func (p *parser) selection() (Selection, error) {
	pos := p.tok.pos
	if p.atPunct("...") {
		if err := p.advance(); err != nil {
			return nil, err
		}
		if p.tok.kind == tokName && !p.atName("on") {
			name := p.tok.text
			if err := p.advance(); err != nil {
				return nil, err
			}
			dirs, err := p.directives()
			if err != nil {
				return nil, err
			}
			return &FragmentSpread{Name: name, Directives: dirs, Pos: pos}, nil
		}
		frag := &InlineFragment{Pos: pos}
		if p.atName("on") {
			if err := p.advance(); err != nil {
				return nil, err
			}
			cond, err := p.expectName()
			if err != nil {
				return nil, err
			}
			frag.TypeCondition = cond
		}
		dirs, err := p.directives()
		if err != nil {
			return nil, err
		}
		frag.Directives = dirs
		if frag.Selections, err = p.selectionSet(); err != nil {
			return nil, err
		}
		return frag, nil
	}
	name, err := p.expectName()
	if err != nil {
		return nil, err
	}
	f := &Field{Name: name, Pos: pos}
	if p.atPunct(":") {
		if err := p.advance(); err != nil {
			return nil, err
		}
		f.Alias = f.Name
		if f.Name, err = p.expectName(); err != nil {
			return nil, err
		}
	}
	if p.atPunct("(") {
		if f.Arguments, err = p.arguments(false); err != nil {
			return nil, err
		}
	}
	if f.Directives, err = p.directives(); err != nil {
		return nil, err
	}
	if p.atPunct("{") {
		if f.Selections, err = p.selectionSet(); err != nil {
			return nil, err
		}
	}
	return f, nil
}

func (p *parser) arguments(constant bool) ([]*Argument, error) {
	if err := p.advance(); err != nil { // (
		return nil, err
	}
	var out []*Argument
	for !p.atPunct(")") {
		pos := p.tok.pos
		name, err := p.expectName()
		if err != nil {
			return nil, err
		}
		if err := p.expectPunct(":"); err != nil {
			return nil, err
		}
		v, err := p.value(constant)
		if err != nil {
			return nil, err
		}
		out = append(out, &Argument{Name: name, Value: v, Pos: pos})
	}
	return out, p.advance() // )
}

func (p *parser) directives() ([]*Directive, error) {
	var out []*Directive
	for p.atPunct("@") {
		pos := p.tok.pos
		if err := p.advance(); err != nil {
			return nil, err
		}
		name, err := p.expectName()
		if err != nil {
			return nil, err
		}
		d := &Directive{Name: name, Pos: pos}
		if p.atPunct("(") {
			if d.Arguments, err = p.arguments(false); err != nil {
				return nil, err
			}
		}
		out = append(out, d)
	}
	return out, nil
}

// value parses one input value. constant forbids variables (variable
// defaults and fragment-level constants).
func (p *parser) value(constant bool) (Value, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer p.leave()
	t := p.tok
	switch t.kind {
	case tokPunct:
		switch t.text {
		case "$":
			if constant {
				return nil, p.errorf("variables are not allowed here")
			}
			if err := p.advance(); err != nil {
				return nil, err
			}
			name, err := p.expectName()
			if err != nil {
				return nil, err
			}
			return &Variable{Name: name, Pos: t.pos}, nil
		case "[":
			if err := p.advance(); err != nil {
				return nil, err
			}
			list := &ListValue{Pos: t.pos}
			for !p.atPunct("]") {
				v, err := p.value(constant)
				if err != nil {
					return nil, err
				}
				list.Values = append(list.Values, v)
			}
			return list, p.advance() // ]
		case "{":
			if err := p.advance(); err != nil {
				return nil, err
			}
			obj := &ObjectValue{Pos: t.pos}
			seen := map[string]bool{}
			for !p.atPunct("}") {
				fpos := p.tok.pos
				name, err := p.expectName()
				if err != nil {
					return nil, err
				}
				if seen[name] {
					return nil, p.errorf("duplicate input field %q", name)
				}
				seen[name] = true
				if err := p.expectPunct(":"); err != nil {
					return nil, err
				}
				v, err := p.value(constant)
				if err != nil {
					return nil, err
				}
				obj.Fields = append(obj.Fields, &ObjectField{Name: name, Value: v, Pos: fpos})
			}
			return obj, p.advance() // }
		}
	case tokInt:
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &IntValue{Raw: t.text, Pos: t.pos}, nil
	case tokFloat:
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &FloatValue{Raw: t.text, Pos: t.pos}, nil
	case tokString:
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &StringValue{Text: t.text, Pos: t.pos}, nil
	case tokName:
		if err := p.advance(); err != nil {
			return nil, err
		}
		switch t.text {
		case "true":
			return &BooleanValue{Value: true, Pos: t.pos}, nil
		case "false":
			return &BooleanValue{Value: false, Pos: t.pos}, nil
		case "null":
			return &NullValue{Pos: t.pos}, nil
		}
		return &EnumValue{Name: t.text, Pos: t.pos}, nil
	}
	return nil, p.errorf("expected a value")
}
