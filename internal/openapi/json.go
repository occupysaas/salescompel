package openapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strconv"
)

// decodeJSON reads one JSON document into a Node tree under lim, building the
// same tree as decodeYAML: map keys and values in document order, array
// items in order, each node with its 1-based source line and its place
// (Node.Pointer).
//
// A string is KindString with its unescaped value; a number is KindNumber
// with its text exactly as written; true and false are KindBool; null is
// KindNull with Text "". The decoder reads tokens one at a time and never
// recurses into encoding/json's own unmarshalling.
//
// The root container is at depth 1; a container deeper than lim.Depth is
// CodeDepth at its pointer, refused before its children are read. Every node
// and every map key counts against lim.Nodes as in decodeYAML (a node before
// its children, a key just before its value); the first one over is CodeNodes
// at its pointer. Two keys of one map that are equal once unescaped are
// CodeDuplicateKey at the pointer of the second. A syntax error, an empty
// input or anything but whitespace after the root value is CodeSyntax at "".
// No error quotes the document: the decoder's own text never reaches it.
func decodeJSON(src []byte, lim Limits) (*Node, error) {
	r := &jsonReader{
		dec:      json.NewDecoder(bytes.NewReader(src)),
		lim:      lim,
		newlines: newlineOffsets(src),
	}
	r.dec.UseNumber()
	tok, line, err := r.token()
	if err != nil {
		return nil, err
	}
	root, err := r.value(tok, line, nil, "", 0)
	if err != nil {
		return nil, err
	}
	if _, err := r.dec.Token(); !errors.Is(err, io.EOF) {
		return nil, &Error{Code: CodeSyntax}
	}
	return root, nil
}

// jsonReader turns the decoder's tokens into a Node tree, counting what it
// produces against the node budget.
type jsonReader struct {
	dec      *json.Decoder
	lim      Limits
	nodes    int
	newlines []int64
}

// newlineOffsets returns the offset of every "\n" in src, in order.
func newlineOffsets(src []byte) []int64 {
	var out []int64
	for i, c := range src {
		if c == '\n' {
			out = append(out, int64(i))
		}
	}
	return out
}

// token reads the next token and the line of its last byte; a JSON token
// never spans lines. Any decoder error is a bare CodeSyntax, as its text may
// quote the document.
func (r *jsonReader) token() (json.Token, int, error) {
	tok, err := r.dec.Token()
	if err != nil {
		return nil, 0, &Error{Code: CodeSyntax}
	}
	last := r.dec.InputOffset() - 1
	// The newlines before the token's last byte, plus one.
	line := sort.Search(len(r.newlines), func(i int) bool { return r.newlines[i] >= last }) + 1
	return tok, line, nil
}

// take counts one node or key, the child of parent at token, refusing the
// first one over the budget. It runs before the node is allocated.
func (r *jsonReader) take(parent *Node, token string) error {
	if r.nodes >= r.lim.Nodes {
		return errorAt(CodeNodes, parent, token)
	}
	r.nodes++
	return nil
}

// value produces the node for tok as the child of parent at token (nil and
// "" for the root); depth is the depth of parent (0 for the root). Recursion
// goes no deeper than lim.Depth containers, as a container is refused before
// its children are read.
func (r *jsonReader) value(tok json.Token, line int, parent *Node, token string, depth int) (*Node, error) {
	var kind Kind
	var text string
	switch v := tok.(type) {
	case json.Delim:
		switch v {
		case '{':
			return r.object(line, parent, token, depth+1)
		case '[':
			return r.array(line, parent, token, depth+1)
		}
		return nil, &Error{Code: CodeSyntax}
	case string:
		kind, text = KindString, v
	case json.Number:
		kind, text = KindNumber, string(v)
	case bool:
		kind, text = KindBool, "false"
		if v {
			text = "true"
		}
	case nil:
		kind = KindNull
	default:
		return nil, &Error{Code: CodeSyntax}
	}
	if err := r.take(parent, token); err != nil {
		return nil, err
	}
	return &Node{Kind: kind, Text: text, Line: line, parent: parent, token: token}, nil
}

// container checks the depth of a map or array, counts it and allocates it.
func (r *jsonReader) container(line int, parent *Node, token string, depth int, kind Kind) (*Node, error) {
	if depth > r.lim.Depth {
		return nil, errorAt(CodeDepth, parent, token)
	}
	if err := r.take(parent, token); err != nil {
		return nil, err
	}
	return &Node{Kind: kind, Line: line, parent: parent, token: token}, nil
}

// object reads the entries of a map up to its closing brace.
func (r *jsonReader) object(line int, parent *Node, token string, depth int) (*Node, error) {
	n, err := r.container(line, parent, token, depth, KindMap)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	for {
		tok, _, err := r.token()
		if err != nil {
			return nil, err
		}
		if d, ok := tok.(json.Delim); ok && d == '}' {
			return n, nil
		}
		key, ok := tok.(string)
		if !ok {
			return nil, &Error{Code: CodeSyntax}
		}
		if _, dup := seen[key]; dup {
			return nil, errorAt(CodeDuplicateKey, n, key)
		}
		seen[key] = struct{}{}
		if err := r.take(n, key); err != nil {
			return nil, err
		}
		vtok, vline, err := r.token()
		if err != nil {
			return nil, err
		}
		value, err := r.value(vtok, vline, n, key, depth)
		if err != nil {
			return nil, err
		}
		n.Keys = append(n.Keys, key)
		n.Values = append(n.Values, value)
	}
}

// array reads the items of an array up to its closing bracket.
func (r *jsonReader) array(line int, parent *Node, token string, depth int) (*Node, error) {
	n, err := r.container(line, parent, token, depth, KindArray)
	if err != nil {
		return nil, err
	}
	for i := 0; ; i++ {
		tok, vline, err := r.token()
		if err != nil {
			return nil, err
		}
		if d, ok := tok.(json.Delim); ok && d == ']' {
			return n, nil
		}
		value, err := r.value(tok, vline, n, strconv.Itoa(i), depth)
		if err != nil {
			return nil, err
		}
		n.Items = append(n.Items, value)
	}
}
