// Package openapi reads OpenAPI documents written as JSON or YAML into an
// ordered tree and checks them against the limits of External Services.
//
// The tree keeps document order, records each node's source line and RFC 6901
// JSON pointer, and never holds more than the configured node budget. Errors
// carry a code and a pointer only: they never quote a value of the document.
// The package has no database and imports no other package of this module.
package openapi

import (
	"strconv"
	"strings"
)

// Kind is the JSON type of a Node.
type Kind uint8

// The kinds of a Node.
const (
	KindNull Kind = iota
	KindBool
	KindNumber
	KindString
	KindArray
	KindMap
)

// String names the kind in lower case.
func (k Kind) String() string {
	switch k {
	case KindNull:
		return "null"
	case KindBool:
		return "bool"
	case KindNumber:
		return "number"
	case KindString:
		return "string"
	case KindArray:
		return "array"
	case KindMap:
		return "map"
	}
	return "kind(" + strconv.Itoa(int(k)) + ")"
}

// Node is one value of a decoded document.
//
// A map holds its keys and values in Keys and Values, which are parallel and in
// document order. An array holds its elements in Items. A string holds its
// value in Text; a bool holds "true" or "false"; a null holds "". A number holds
// a valid JSON number in Text, normalized from the source without changing its
// value. Line is the 1-based source line; a node copied from an anchor keeps
// the anchored node's line.
//
// A node knows its place as its parent container and its token there (the
// key, or the decimal index), not as a pointer string: a document with a long
// key over many nodes would otherwise hold the key once per node. Pointer
// builds the pointer when it is asked for.
type Node struct {
	Kind   Kind
	Keys   []string
	Values []*Node
	Items  []*Node
	Text   string
	Line   int

	parent *Node
	token  string
}

// Pointer returns the node's RFC 6901 JSON pointer: "" for the root, and for
// any other node each token from the root down, written as "/" and the token
// with "~" as "~0" and "/" as "~1".
func (n *Node) Pointer() string {
	return pointerOf(n.parent, n.token)
}

// pointerOf returns the pointer of the child of parent at token; a nil parent
// is the root's place, whose pointer is "".
func pointerOf(parent *Node, token string) string {
	if parent == nil {
		return ""
	}
	tokens := []string{token}
	for p := parent; p.parent != nil; p = p.parent {
		tokens = append(tokens, p.token)
	}
	var b strings.Builder
	for i := len(tokens) - 1; i >= 0; i-- {
		b.WriteByte('/')
		b.WriteString(pointerEscaper.Replace(tokens[i]))
	}
	return b.String()
}

var pointerEscaper = strings.NewReplacer("~", "~0", "/", "~1")

// Limits bound what a document may cost to read.
type Limits struct {
	// JSONChars and YAMLChars are the most characters (not bytes) a document
	// of that format may hold. JSONChars, the JSON size limit, also bounds a
	// YAML document once its aliases are expanded: the characters of every
	// produced map key and string or number text, counted per copy, may not
	// pass it (CodeNodes).
	JSONChars int
	YAMLChars int
	// Depth is the deepest nesting of maps and arrays; the root container is
	// at depth 1.
	Depth int
	// Nodes is the most nodes and map keys a document may produce, counting
	// every copy made by expanding an alias. The characters those copies hold
	// are bounded by JSONChars.
	Nodes int
}

// DefaultLimits returns the limits External Services applies to a document.
func DefaultLimits() Limits {
	return Limits{
		JSONChars: 10_000_000,
		YAMLChars: 3_000_000,
		Depth:     64,
		Nodes:     1_000_000,
	}
}
