package extsvc

import (
	"errors"

	"salescompel/internal/openapi"
)

// node is one value of the canonical document, as openapi reads it.
type node = openapi.Node

// errDocument is the error of a document Build cannot read. It never quotes
// the document.
var errDocument = errors.New("extsvc: the document is not a JSON object")

// convertedDepth is how much deeper conversion can make a document than its
// source: a 2.0 body parameter's or response's schema moves under
// requestBody or a response's content and a media type.
const convertedDepth = 8

// decode reads the canonical document doc under openapi's default limits,
// which its source came through, with room for the depth conversion adds,
// without the reference check (a blocked place left out may leave a
// reference dangling), and returns its root map and the number of its nodes.
func decode(doc []byte) (*node, int, error) {
	lim := openapi.DefaultLimits()
	lim.Depth += convertedDepth
	root, err := openapi.DecodeJSON(doc, lim)
	if err != nil || root.Kind != openapi.KindMap {
		return nil, 0, errDocument
	}
	return root, countNodes(root), nil
}

// countNodes counts the nodes of the tree under root, without recursion.
func countNodes(root *node) int {
	count := 0
	stack := []*node{root}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		count++
		stack = append(stack, n.Values...)
		stack = append(stack, n.Items...)
	}
	return count
}

// get returns the value of key in the map n, or nil.
func get(n *node, key string) *node {
	return openapi.Lookup(n, key)
}

// str returns the value of key in n when it is a string.
func str(n *node, key string) (string, bool) {
	v := get(n, key)
	if v == nil || v.Kind != openapi.KindString {
		return "", false
	}
	return v.Text, true
}

// isTrue reports whether key in n is the bool true.
func isTrue(n *node, key string) bool {
	v := get(n, key)
	return v != nil && v.Kind == openapi.KindBool && v.Text == "true"
}

// isMap reports whether n is a map.
func isMap(n *node) bool {
	return n != nil && n.Kind == openapi.KindMap
}

// isArray reports whether n is an array.
func isArray(n *node) bool {
	return n != nil && n.Kind == openapi.KindArray
}

// pointer returns the pointer of n for a blocker or warning, cut as openapi
// cuts its blockers'.
func pointer(n *node) string {
	return openapi.ClipPointer(n.Pointer())
}
