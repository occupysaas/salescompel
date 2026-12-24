package formula

import (
	"encoding/base64"
	"errors"
	"strings"
)

// Header formulas (Plan 104, D104-12) run here, in Go, never in SQL: the
// $Credential values they read are secrets and must not become bind
// parameters. They know text literals, &, $Credential merge fields, BLOB and
// BASE64ENCODE, and nothing else. BLOB and BASE64ENCODE are not in the shared
// function table, so field, validation, default and flow formulas still
// refuse them.

// maxHeaderBytes caps every value a header formula makes, and the header
// value it gives, so nested BASE64ENCODE calls can't grow without bound.
const maxHeaderBytes = 64 << 10

// maxHeaderNodes caps the nodes of one header value, as field formulas are
// capped.
const maxHeaderNodes = 4000

// ErrHeaderTooLarge is returned by EvalHeader for a value over 64 KiB. It
// holds no part of the value.
var ErrHeaderTooLarge = errors.New("header value is longer than 64 KiB")

// HeaderValue is a checked header value: literal text with {!…} merge
// formulas in it. It holds no credential value.
type HeaderValue struct {
	parts []headerPart
	refs  []CredentialRef
	seen  map[string]bool // upper-cased keys of refs
}

type headerPart struct {
	text string      // literal text, when expr is nil
	expr *headerNode // a {!…} merge formula
}

type headerNode struct {
	kind string // "text", "ref", "&", "BLOB" or "BASE64ENCODE"
	text string
	ref  CredentialRef
	typ  Type
	kids []*headerNode
}

// Refs lists the $Credential merge fields of h, in order of appearance, each
// once.
func (h *HeaderValue) Refs() []CredentialRef { return append([]CredentialRef(nil), h.refs...) }

// CheckHeader checks a header value. Text outside {!…} is literal; each {!…}
// holds one formula whose result is text.
func CheckHeader(src string) (*HeaderValue, []Problem) {
	if len(src) > maxHeaderBytes {
		return nil, []Problem{{Code: CodeTooLong, Message: "Header value is longer than 64 KiB", Pos: Pos{1, 1}}}
	}
	h := &HeaderValue{seen: map[string]bool{}}
	nodes := 0
	pos, rest := Pos{1, 1}, src
	for rest != "" {
		i := strings.Index(rest, "{!")
		if i < 0 {
			h.parts = append(h.parts, headerPart{text: rest})
			break
		}
		if i > 0 {
			h.parts = append(h.parts, headerPart{text: rest[:i]})
		}
		pos = advance(pos, rest[:i])
		start := pos
		inner, ok := mergeBody(rest[i+2:])
		if !ok {
			return nil, []Problem{{Code: CodeSyntax, Message: "Syntax error. Missing '}'", Pos: start}}
		}
		base := advance(start, "{!")
		n, p := Parse(inner)
		if len(p) > 0 {
			p[0].Pos = shift(p[0].Pos, base)
			return nil, p[:1]
		}
		c := headerChecker{h: h, nodes: nodes}
		node, problem := c.visit(n)
		if problem == nil && node.typ != TText {
			problem = &Problem{Code: CodeReturnType, Pos: n.Pos(),
				Message: "Formula result is data type (" + node.typ.String() + "), incompatible with expected data type (Text)."}
		}
		if problem != nil {
			problem.Pos = shift(problem.Pos, base)
			return nil, []Problem{*problem}
		}
		nodes = c.nodes
		h.parts = append(h.parts, headerPart{expr: node})
		consumed := rest[:i+2+len(inner)+1]
		pos = advance(pos, consumed[i:])
		rest = rest[len(consumed):]
	}
	return h, nil
}

// mergeBody returns the text of a merge formula up to its closing brace. A
// brace inside a quoted string or a comment does not close it.
func mergeBody(s string) (string, bool) {
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0 && c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case strings.HasPrefix(s[i:], "/*"):
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return "", false
			}
			i += 2 + end + 1
		case c == '}':
			return s[:i], true
		}
	}
	return "", false
}

// advance moves p past text, counting lines as the lexer does.
func advance(p Pos, text string) Pos {
	for _, r := range text {
		if r == '\n' {
			p.Line++
			p.Col = 1
		} else {
			p.Col++
		}
	}
	return p
}

// shift places a position inside a merge formula in the whole header value.
func shift(p, base Pos) Pos {
	if p.Line == 1 {
		return Pos{base.Line, base.Col + p.Col - 1}
	}
	return Pos{base.Line + p.Line - 1, p.Col}
}

type headerChecker struct {
	h     *HeaderValue
	nodes int
}

func headerRefusal(pos Pos, msg string) *Problem {
	return &Problem{Code: CodeUnsupportedFunction, Message: msg, Pos: pos}
}

func (c *headerChecker) visit(n Node) (*headerNode, *Problem) {
	c.nodes++
	if c.nodes > maxHeaderNodes {
		return nil, &Problem{Code: CodeTooComplex, Message: "Formula is too complex for SalesCompel", Pos: n.Pos()}
	}
	switch x := n.(type) {
	case *String:
		return &headerNode{kind: "text", text: x.Value, typ: TText}, nil
	case *Global:
		if !isCredentialRoot(x.Parts[0]) {
			return nil, headerRefusal(x.Pos(), "Global $"+x.Parts[0]+" is not available in header formulas")
		}
		ref, p := credentialRef(x)
		if p != nil {
			return nil, p
		}
		c.addRef(ref)
		return &headerNode{kind: "ref", ref: ref, typ: TText}, nil
	case *Binary:
		if x.Op != "&" {
			return nil, headerRefusal(x.Pos(), "Operator "+x.Op+" is not supported in header formulas")
		}
		l, p := c.visit(x.L)
		if p != nil {
			return nil, p
		}
		r, p := c.visit(x.R)
		if p != nil {
			return nil, p
		}
		for _, side := range []*headerNode{l, r} {
			if side.typ != TText {
				return nil, &Problem{Code: CodeWrongArgType, Pos: x.Pos(),
					Message: "Incorrect parameter type for operator '&'. Expected Text, received " + side.typ.String()}
			}
		}
		return &headerNode{kind: "&", typ: TText, kids: []*headerNode{l, r}}, nil
	case *Call:
		return c.call(x)
	case *Ref:
		return nil, headerRefusal(x.Pos(), "Field "+strings.Join(x.Parts, ".")+" is not available in header formulas")
	case *Unary:
		return nil, headerRefusal(x.Pos(), "Operator "+x.Op+" is not supported in header formulas")
	}
	return nil, headerRefusal(n.Pos(), "Only text, &, $Credential, BLOB and BASE64ENCODE are supported in header formulas")
}

func (c *headerChecker) call(x *Call) (*headerNode, *Problem) {
	var in, out Type
	switch x.Name {
	case "BLOB":
		in, out = TText, TBlob
	case "BASE64ENCODE":
		in, out = TBlob, TText
	default:
		return nil, headerRefusal(x.Pos(), "Function "+x.Name+" is not supported in header formulas")
	}
	if len(x.Args) != 1 {
		e := countError(x.Name, 1, len(x.Args)).(*argError)
		return nil, &Problem{Code: e.code, Message: e.msg, Pos: x.Pos()}
	}
	arg, p := c.visit(x.Args[0])
	if p != nil {
		return nil, p
	}
	if err := requireType(x.Name, []Type{arg.typ}, 0, in); err != nil {
		e := err.(*argError)
		return nil, &Problem{Code: e.code, Message: e.msg, Pos: x.Args[0].Pos()}
	}
	return &headerNode{kind: x.Name, typ: out, kids: []*headerNode{arg}}, nil
}

func (c *headerChecker) addRef(r CredentialRef) {
	key := upperIdentifier(r.Key())
	if !c.h.seen[key] {
		c.h.seen[key] = true
		c.h.refs = append(c.h.refs, r)
	}
}

// EvalHeader gives the header value of h with the $Credential values filled
// in. values is keyed by CredentialRef.Key; a missing one reads as empty
// text. It reads no database: nothing here reaches SQL.
func EvalHeader(h *HeaderValue, values map[string]string) (string, error) {
	var out []byte
	for _, part := range h.parts {
		var err error
		if part.expr == nil {
			out = append(out, part.text...)
		} else if out, err = appendHeaderNode(out, part.expr, values); err != nil {
			return "", err
		}
		if len(out) > maxHeaderBytes {
			return "", ErrHeaderTooLarge
		}
	}
	return string(out), nil
}

// appendHeaderNode appends a node's value to dst: text in UTF-8, or a Blob's
// bytes. Text is appended in place, so a long & chain copies each part once;
// only BASE64ENCODE evaluates its argument into a buffer of its own.
func appendHeaderNode(dst []byte, n *headerNode, values map[string]string) ([]byte, error) {
	switch n.kind {
	case "text":
		dst = append(dst, n.text...)
	case "ref":
		dst = append(dst, lookupCredential(values, n.ref)...)
	case "BLOB":
		return appendHeaderNode(dst, n.kids[0], values)
	case "BASE64ENCODE":
		raw, err := appendHeaderNode(nil, n.kids[0], values)
		if err != nil {
			return nil, err
		}
		if len(dst)+base64.StdEncoding.EncodedLen(len(raw)) > maxHeaderBytes {
			return nil, ErrHeaderTooLarge
		}
		dst = base64.StdEncoding.AppendEncode(dst, raw)
	case "&":
		var err error
		for _, kid := range n.kids {
			if dst, err = appendHeaderNode(dst, kid, values); err != nil {
				return nil, err
			}
		}
	}
	if len(dst) > maxHeaderBytes {
		return nil, ErrHeaderTooLarge
	}
	return dst, nil
}
