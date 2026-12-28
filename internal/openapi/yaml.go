package openapi

import (
	"bytes"
	"errors"
	"io"
	"strconv"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// decodeYAML reads one YAML document into a Node tree under lim.
//
// A source of more than lim.YAMLChars characters is CodeSize. The stream must
// hold exactly one document: a parse error, an empty stream or a second
// document is CodeSyntax, and the error never carries the parser's text,
// which may quote the document.
//
// Anchors and aliases are allowed. Each use of an alias produces a fresh copy
// of the anchored subtree, placed under the container that holds the copy,
// with the anchored nodes' lines. A scalar is resolved, and a map's keys are
// checked, once per source node; every copy shares the result, so a copy
// costs the same whatever the length of its text.
//
// Every produced node and every map key counts against lim.Nodes, in document
// order: a node is counted when it is produced, before its children, and a map
// key is counted just before its value. The first node or key that would take
// the count past lim.Nodes is refused with CodeNodes at its pointer (a key's
// pointer is that of its value). The characters of every produced map key and
// string or number Text count, per copy and right after that node or key,
// against lim.JSONChars, the JSON size limit; the first one to pass it is
// CodeNodes at its pointer too. An alias that contains itself therefore ends
// at the depth or the node limit.
//
// The root container is at depth 1 and each nested map or array adds one; a
// container deeper than lim.Depth is CodeDepth at its pointer. Scalars add no
// depth.
//
// An explicit tag must be one of !!str, !!int, !!float, !!bool, !!null, !!map
// and !!seq, and a scalar tagged !!int, !!float, !!bool or !!null must match
// that type's pattern in the YAML 1.2 core schema; any other tag is
// CodeYAMLTag at the node's pointer. !!str makes the scalar a string. The
// YAML 1.1 merge key "<<" is CodeYAMLTag at the pointer the key would have.
// Known deviation: yaml.v3 drops the non-specific tag "!", so "! 123" is the
// number 123 here although YAML 1.2 makes it a string.
//
// Quoted, literal and folded scalars are strings. A plain scalar resolves by
// the YAML 1.2 core schema only: null (~, null, Null, NULL, empty), bool
// (true, True, TRUE, false, False, FALSE), int (decimal with an optional
// sign, 0o octal, 0x hexadecimal) and float (decimal with an optional
// fraction and exponent); anything else, such as yes, on, 2001-12-14, 0b101
// or 1_000, is a string. The infinities and NaN have no JSON value and are
// CodeSyntax. A number's Text is a JSON number of the same value: octal and
// hexadecimal written in decimal, a leading "+" and surplus leading zeros
// dropped, ".5" written "0.5" and "1." written "1"; the exponent stays as
// written. An octal or hexadecimal integer, plain or tagged !!int, with more
// than 64 digits after its leading zeros is CodeSyntax, as converting it to
// decimal costs more than linear time.
//
// A map key must be a scalar, or an alias of one, and its text is the
// scalar's source text whatever its type ("200" for 200:); any other key is
// CodeSyntax at the map's pointer. Two keys with the same text in one map are
// CodeDuplicateKey at the pointer of the second.
//
// A key carrying a tag outside the core schema is CodeYAMLTag at the pointer
// its value would have; an explicit !!map or !!seq must sit on a map or an
// array, and a scalar tag on a scalar.
//
// The reader builds no pointer string while it walks: a node records its
// parent and token (Node.Pointer), and a pointer is written out, cut to 1024
// bytes (Error), only for the Error that ends the walk.
func decodeYAML(src []byte, lim Limits) (*Node, error) {
	return decodeYAMLIn(src, lim, nil)
}

// decodeYAMLIn is decodeYAML in the slot held, when it holds one (Slot).
func decodeYAMLIn(src []byte, lim Limits, held *Slot) (*Node, error) {
	r := newYAMLReader(lim)
	r.held = held
	return r.decode(src)
}

// maxYAMLDecodes is the most YAML documents this process decodes at once.
// yaml.v3 builds its whole tree before the node budget is counted, about
// 250 MB for a flow sequence of numbers at the YAML size limit, so the slots
// bound that memory to a known multiple however many deploys, imports and
// Setup requests convert a document at the same time. A JSON document is
// counted as it is read and takes no slot.
const maxYAMLDecodes = 2

// yamlSlots holds one token per YAML document being decoded.
var yamlSlots = make(chan struct{}, maxYAMLDecodes)

func newYAMLReader(lim Limits) *yamlReader {
	return &yamlReader{
		slots:   yamlSlots,
		lim:     lim,
		scalars: make(map[*yaml.Node]*scalarInfo),
		maps:    make(map[*yaml.Node]*mapInfo),
		keyIDs:  make(map[string]int),
	}
}

// decode refuses src over the YAML size limit, then, in a slot of r.slots,
// parses it and reads its only document. In r.held, when it holds a slot of
// r.slots, it takes none; otherwise it waits for a free slot, and gives it
// back when it ends, whatever the outcome.
func (r *yamlReader) decode(src []byte) (*Node, error) {
	if utf8.RuneCount(src) > r.lim.YAMLChars {
		return nil, &Error{Code: CodeSize}
	}
	if !r.held.holds(r.slots) {
		select {
		case r.slots <- struct{}{}:
		default:
			if r.waiting != nil {
				r.waiting()
			}
			r.slots <- struct{}{}
		}
		defer func() { <-r.slots }()
	}
	root, err := parseYAML(src)
	if err != nil {
		return nil, err
	}
	n, err := r.read(root, nil, "", 0)
	if err != nil {
		return nil, err
	}
	return n, nil
}

// parseYAML returns the content of the stream's only document. Every failure
// is a bare CodeSyntax: the parser's own text may quote the document. A
// panic inside the parser is refused the same way rather than taking down
// the caller.
func parseYAML(src []byte) (node *yaml.Node, err error) {
	defer func() {
		if recover() != nil {
			node, err = nil, &Error{Code: CodeSyntax}
		}
	}()
	dec := yaml.NewDecoder(bytes.NewReader(src))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, &Error{Code: CodeSyntax}
	}
	var next yaml.Node
	if err := dec.Decode(&next); !errors.Is(err, io.EOF) {
		return nil, &Error{Code: CodeSyntax}
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0] == nil {
		return nil, &Error{Code: CodeSyntax}
	}
	return doc.Content[0], nil
}

// yamlReader turns a yaml.Node tree into a Node tree, counting what it
// produces against the node and character budgets.
type yamlReader struct {
	// slots bounds the decodes at once (yamlSlots); held, when it holds one
	// of them, is the caller's slot (Slot); waiting, when set, is called
	// before a decode waits for a slot, for the tests.
	slots   chan struct{}
	held    *Slot
	waiting func()

	lim   Limits
	nodes int
	chars int

	scalars map[*yaml.Node]*scalarInfo
	maps    map[*yaml.Node]*mapInfo
	keyIDs  map[string]int

	// resolved and hashed count the scalars resolved and the key texts
	// hashed, for the tests: each is once per source node.
	resolved int
	hashed   int
}

// take counts one node or key, the child of parent at token, refusing the
// first one over the budget. It runs before the node is allocated.
func (r *yamlReader) take(parent *Node, token string) error {
	if r.nodes >= r.lim.Nodes {
		return errorAt(CodeNodes, parent, token)
	}
	r.nodes++
	return nil
}

// charge counts the characters of the key or text of the child of parent at
// token against the character budget.
func (r *yamlReader) charge(parent *Node, token string, chars int) error {
	if chars > r.lim.JSONChars-r.chars {
		return errorAt(CodeNodes, parent, token)
	}
	r.chars += chars
	return nil
}

// deref follows an alias to its anchored node. An anchor never sits on an
// alias, so one step is enough; anything else is a syntax error.
func deref(y *yaml.Node) (*yaml.Node, bool) {
	if y != nil && y.Kind == yaml.AliasNode {
		y = y.Alias
	}
	if y == nil || y.Kind == yaml.AliasNode {
		return nil, false
	}
	return y, true
}

// read produces the node for y as the child of parent at token (nil and ""
// for the root); depth is the depth of parent (0 for the root). Recursion goes
// no deeper than lim.Depth containers, as a container is refused before its
// children are read.
func (r *yamlReader) read(y *yaml.Node, parent *Node, token string, depth int) (*Node, error) {
	y, ok := deref(y)
	if !ok {
		return nil, errorAt(CodeSyntax, parent, token)
	}
	switch y.Kind {
	case yaml.ScalarNode:
		s := r.scalar(y)
		if s.code != "" {
			return nil, errorAt(s.code, parent, token)
		}
		if err := r.take(parent, token); err != nil {
			return nil, err
		}
		if err := r.charge(parent, token, s.chars); err != nil {
			return nil, err
		}
		return &Node{Kind: s.kind, Text: s.text, Line: y.Line, parent: parent, token: token}, nil
	case yaml.MappingNode:
		return r.mapping(y, parent, token, depth+1)
	case yaml.SequenceNode:
		return r.sequence(y, parent, token, depth+1)
	}
	return nil, errorAt(CodeSyntax, parent, token)
}

// container checks the tag and depth of a map or array, counts it and
// allocates it.
func (r *yamlReader) container(y *yaml.Node, parent *Node, token string, depth int, kind Kind) (*Node, error) {
	tag := "!!map"
	if kind == KindArray {
		tag = "!!seq"
	}
	if y.Style&yaml.TaggedStyle != 0 && y.Tag != tag {
		return nil, errorAt(CodeYAMLTag, parent, token)
	}
	if depth > r.lim.Depth {
		return nil, errorAt(CodeDepth, parent, token)
	}
	if err := r.take(parent, token); err != nil {
		return nil, err
	}
	return &Node{Kind: kind, Line: y.Line, parent: parent, token: token}, nil
}

// mapping reads a map. Its keys were checked once for the source node
// (mapKeys); a refused key is reported after the entries before it, as if
// the keys were checked one by one in document order.
func (r *yamlReader) mapping(y *yaml.Node, parent *Node, token string, depth int) (*Node, error) {
	n, err := r.container(y, parent, token, depth, KindMap)
	if err != nil {
		return nil, err
	}
	info := r.mapKeys(y)
	for i, key := range info.keys {
		if err := r.take(n, key); err != nil {
			return nil, err
		}
		if err := r.charge(n, key, info.chars[i]); err != nil {
			return nil, err
		}
		value, err := r.read(y.Content[2*i+1], n, key, depth)
		if err != nil {
			return nil, err
		}
		n.Keys = append(n.Keys, key)
		n.Values = append(n.Values, value)
	}
	switch {
	case info.failCode == "":
		return n, nil
	case info.failAtMap:
		return nil, errorAt(info.failCode, parent, token)
	}
	return nil, errorAt(info.failCode, n, info.failKey)
}

func (r *yamlReader) sequence(y *yaml.Node, parent *Node, token string, depth int) (*Node, error) {
	n, err := r.container(y, parent, token, depth, KindArray)
	if err != nil {
		return nil, err
	}
	for i, item := range y.Content {
		value, err := r.read(item, n, strconv.Itoa(i), depth)
		if err != nil {
			return nil, err
		}
		n.Items = append(n.Items, value)
	}
	return n, nil
}
