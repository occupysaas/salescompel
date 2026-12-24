package formula

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"salescompel/internal/metadata"
)

type checker struct {
	snap    *metadata.Snapshot
	opts    Options
	out     Checked
	spans   map[string]bool
	stack   []string
	nodes   int
	problem *Problem
}

// Each source has its own token positions, expanded size and starting object.
type frame struct {
	*checker
	object string
	path   []metadata.Field
	size   int
	tokens []token
	ends   []int // character offsets immediately after each token
	index  map[Pos]int

	// multi is the one reference that may bind a multi-select picklist:
	// INCLUDES's first argument, directly or through PRIORVALUE.
	multi *Ref
}

func Check(snap *metadata.Snapshot, object, src string, opts Options) []Problem {
	_, p := Compile(snap, object, src, opts)
	return p
}
func Compile(snap *metadata.Snapshot, object, src string, opts Options) (*Checked, []Problem) {
	c := checker{snap: snap, opts: opts, spans: map[string]bool{}}
	c.out.flow = opts.Context == ContextFlow
	if opts.Type == TBlob {
		return nil, []Problem{blobResultProblem()}
	}
	if !c.out.flow {
		if obj, err := snap.Object(object); err == nil {
			object = obj.Name
		}
	}
	root, size := c.source(object, nil, Definition{src, opts.Type, opts.Scale, opts.Blanks}, 0)
	if c.problem != nil {
		return nil, []Problem{*c.problem}
	}
	c.out.Object = object
	c.out.Type = root.typ
	c.out.root = root
	c.out.Size = size
	c.out.blanks = opts.Blanks
	sql, err := c.out.SQL(sizeResolver{})
	if err != nil {
		if p, ok := err.(*Problem); ok {
			return nil, []Problem{*p}
		}
		return nil, []Problem{{Code: CodeTooComplex, Message: err.Error(), Pos: root.node.Pos()}}
	}
	if len(sql) > maxSQLBytes-1024 {
		return nil, []Problem{*sqlSizeProblem(root)}
	}
	return &c.out, nil
}
func (c *checker) fail(pos Pos, code, msg string, args ...any) {
	c.problem = &Problem{Code: code, Message: fmt.Sprintf(msg, args...), Pos: pos}
}
func grouped(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
func (c *checker) source(object string, path []metadata.Field, d Definition, depth int) (*typedNode, int) {
	f := frame{checker: c, object: object, path: path, size: utf8.RuneCountInString(d.Source), index: map[Pos]int{}}
	if f.size > 3900 {
		c.fail(Pos{1, 1}, CodeTooLong, "Formula is too long (%s characters).  Maximum length is 3,900 characters", grouped(f.size))
		return nil, 0
	}
	// Keep token positions for individual path components (including trivia between them).
	l := lexer{rest: d.Source, pos: Pos{1, 1}, flow: c.out.flow}
	offset := 0
	for {
		before := l.rest
		tok := l.next()
		offset += utf8.RuneCountInString(before[:len(before)-len(l.rest)])
		if tok.kind == end {
			break
		}
		if tok.kind == invalid {
			break
		}
		f.index[tok.pos] = len(f.tokens)
		f.tokens = append(f.tokens, tok)
		f.ends = append(f.ends, offset)
	}
	n, p := parse(d.Source, c.out.flow)
	if len(p) > 0 {
		c.problem = &p[0]
		return nil, 0
	}
	root := f.visit(n, depth, false)
	if root == nil {
		return nil, 0
	}
	if !matches(root.typ, d.Type) {
		expected := d.Type.String()
		if d.Type == TBool {
			expected = "true or false"
		}
		c.fail(n.Pos(), CodeReturnType, "Formula result is data type (%s), incompatible with expected data type (%s).", root.typ, expected)
		return nil, 0
	}
	if root.typ == TAny {
		root.typ = d.Type
	}
	if f.size > 15000 {
		c.fail(n.Pos(), CodeTooBig, "Compiled formula is too big to execute (%s characters). Maximum size is 15,000 characters", grouped(f.size))
		return nil, 0
	}
	return root, f.size
}
func (f *frame) visit(n Node, depth int, pick bool) *typedNode {
	f.nodes++
	if f.nodes > 4000 || depth > maxDepth {
		f.fail(n.Pos(), CodeTooComplex, "Formula is too complex for SalesCompel")
		return nil
	}
	t := &typedNode{node: n}
	switch x := n.(type) {
	case *Number:
		t.typ = TNumber
	case *String:
		t.typ = TText
	case *Bool:
		t.typ = TBool
	case *Null:
		t.typ = TAny
	case *mergeField:
		f.bindParam(x, t)
	case *Ref:
		if f.out.flow {
			f.fail(x.Pos(), CodeSyntax, "Flow reference %s requires merge syntax", strings.Join(x.Parts, "."))
			return nil
		}
		f.bind(x, t, depth, pick)
	case *Global:
		if f.out.flow {
			// A flow reads globals as merge fields ({!$User.Id}), which bind
			// as flow parameters; a bare global has no bound user here.
			f.fail(x.Pos(), CodeSyntax, "Flow reference $%s requires merge syntax", strings.Join(x.Parts, "."))
			return nil
		}
		f.global(x, t, pick)
	case *Call:
		f.call(x, t, depth, pick)
	case *Unary:
		child := f.visit(x.X, depth+1, false)
		if child == nil {
			return nil
		}
		t.children = []*typedNode{child}
		t.typ = TNumber
		if x.Op == "!" {
			t.typ = TBool
		}
		f.operand(x.Op, child, t.typ)
	case *Binary:
		left := f.visit(x.L, depth, false)
		if left == nil {
			return nil
		}
		right := f.visit(x.R, depth+1, false)
		if right == nil {
			return nil
		}
		t.children = []*typedNode{left, right}
		t.typ = f.binary(x.Op, left, right)
	}
	if f.problem != nil {
		return nil
	}
	return t
}
func (f *frame) call(x *Call, t *typedNode, depth int, pickResult bool) {
	if isWriteFunction(x.Name) {
		if (f.opts.Context != ContextValidation && !(f.out.flow && f.opts.TriggeredFlow)) || len(f.stack) != 0 {
			f.fail(x.Pos(), CodeFunctionContext, functionContextMessage, x.Name)
			return
		}
		f.writeCall(x, t, depth, pickResult)
		return
	}
	// An inlined formula field was saved, and is checked, as a formula field.
	// A context refusal is final, never deferred to a later plan.
	ctx := f.opts.Context
	if len(f.stack) != 0 {
		ctx = ContextField
	}
	if !availableIn(x.Name, ctx) {
		f.fail(x.Pos(), CodeFunctionContext, "%s", contextMessage(x.Name, ctx))
		return
	}
	if x.Name == "VLOOKUP" {
		f.vlookup(x, t, depth)
		return
	}
	entry, ok := functions[x.Name]
	if unsupported[x.Name] {
		f.fail(x.Pos(), CodeUnsupportedFunction, "Function %s is not supported yet", x.Name)
		return
	}
	if !ok {
		f.fail(x.Pos(), CodeUnknownFunction, "Unknown function %s. Check spelling.", x.Name)
		return
	}
	var args []Type
	for i, a := range x.Args {
		pick := i == 0 && (x.Name == "CASE" || x.Name == "TEXT" || x.Name == "ISPICKVAL" || x.Name == "INCLUDES")
		if pick && x.Name == "INCLUDES" {
			f.multi = multiArg(a)
		}
		child := f.visit(a, depth+1, pick)
		f.multi = nil
		if child == nil {
			return
		}
		args = append(args, child.typ)
		t.children = append(t.children, child)
	}
	typ, err := entry.args(args)
	if err != nil {
		pos := x.Pos()
		code := CodeWrongArgType
		if e, ok := err.(*argError); ok {
			code = e.code
			if e.index >= 0 {
				pos = x.Args[e.index].Pos()
			}
		}
		f.fail(pos, code, "%s", err)
		return
	}
	if !f.literalArgs(x, t) {
		return
	}
	t.typ = typ
	if x.Name == "TODAY" || x.Name == "NOW" {
		f.out.Volatile = true
	}
}
func (f *frame) operand(op string, n *typedNode, want Type) bool {
	if matches(want, n.typ) {
		return true
	}
	f.fail(n.node.Pos(), CodeWrongArgType, "Incorrect parameter type for operator '%s'. Expected %s, received %s", op, want, n.typ)
	return false
}
func (f *frame) binary(op string, l, r *typedNode) Type {
	want, result := TNumber, TNumber
	switch op {
	case "&":
		want, result = TText, TText
	case "&&", "||":
		want, result = TBool, TBool
	case "=", "!=", "<", "<=", ">", ">=":
		want, result = unified(l.typ, r.typ), TBool
	case "+", "-":
		if l.typ == TDate || l.typ == TDateTime {
			if op == "-" && r.typ == l.typ {
				return TNumber
			}
			f.operand(op, r, TNumber)
			return l.typ
		}
		if op == "+" && (l.typ == TText || l.typ == TAny && r.typ == TText) {
			want, result = TText, TText
		}
	}
	if f.operand(op, l, want) {
		f.operand(op, r, want)
	}
	return result
}
