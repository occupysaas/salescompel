package openapi

import "strconv"

// builder makes the nodes of a new tree under a node budget. Every node and
// every map key it makes counts, as the readers count them; the first one over
// the budget panics with budgetExceeded, which the converter's entry point
// turns back into a CodeNodes *Error with budgetError. A node is made as the
// child of its parent, so its place (Node.Pointer) is right from the start.
type builder struct {
	limit int
	nodes int

	// ref, when set, gives copyTree the text of each "$ref" string entry it
	// copies: the new text, or false to leave the entry out. owner is the
	// source map that holds the entry.
	ref func(owner *Node, text string) (string, bool)
}

// newBuilder returns a builder with the node budget of lim.
func newBuilder(lim Limits) *builder {
	return &builder{limit: lim.Nodes}
}

// budgetExceeded is the panic value of a builder over its budget.
type budgetExceeded struct{ err *Error }

// budgetError returns the refusal a builder panicked with, given the value of
// recover(): nil for nil. Any other panic goes on.
func budgetError(r any) *Error {
	if r == nil {
		return nil
	}
	if be, ok := r.(budgetExceeded); ok {
		return be.err
	}
	panic(r)
}

// take counts one node or key, the child of parent at token, before it is
// made.
func (b *builder) take(parent *Node, token string) {
	if b.nodes >= b.limit {
		panic(budgetExceeded{errorAt(CodeNodes, parent, token)})
	}
	b.nodes++
}

// add makes a node and appends it to parent: under key in a map (the key
// counts too), as the next item of an array (key is ignored), or as the root
// when parent is nil.
func (b *builder) add(parent *Node, key string, kind Kind, text string, line int) *Node {
	token := key
	if parent != nil {
		switch parent.Kind {
		case KindMap:
			b.take(parent, key)
		case KindArray:
			token = strconv.Itoa(len(parent.Items))
		default:
			panic("openapi: builder adds to a " + parent.Kind.String())
		}
	}
	b.take(parent, token)
	n := &Node{Kind: kind, Text: text, Line: line, parent: parent, token: token}
	if parent != nil {
		if parent.Kind == KindMap {
			parent.Keys = append(parent.Keys, key)
			parent.Values = append(parent.Values, n)
		} else {
			parent.Items = append(parent.Items, n)
		}
	}
	return n
}

// addMap makes an empty map in parent at key.
func (b *builder) addMap(parent *Node, key string, line int) *Node {
	return b.add(parent, key, KindMap, "", line)
}

// addArray makes an empty array in parent at key.
func (b *builder) addArray(parent *Node, key string, line int) *Node {
	return b.add(parent, key, KindArray, "", line)
}

// addString makes a string in parent at key.
func (b *builder) addString(parent *Node, key, text string, line int) *Node {
	return b.add(parent, key, KindString, text, line)
}

// addBool makes a bool in parent at key.
func (b *builder) addBool(parent *Node, key string, v bool, line int) *Node {
	return b.add(parent, key, KindBool, strconv.FormatBool(v), line)
}

// copyTree copies src and everything under it into parent at key, keeping
// order and lines. It recurses as deep as src goes and no deeper.
func (b *builder) copyTree(parent *Node, key string, src *Node) *Node {
	n := b.add(parent, key, src.Kind, src.Text, src.Line)
	switch src.Kind {
	case KindMap:
		for i, k := range src.Keys {
			v := src.Values[i]
			if k == "$ref" && v.Kind == KindString && b.ref != nil {
				if text, ok := b.ref(src, v.Text); ok {
					b.addString(n, k, text, v.Line)
				}
				continue
			}
			b.copyTree(n, k, v)
		}
	case KindArray:
		for _, item := range src.Items {
			b.copyTree(n, "", item)
		}
	}
	return n
}

// dropLast removes the last entry of the map or array n and gives its nodes
// back to the budget.
func (b *builder) dropLast(n *Node) {
	switch n.Kind {
	case KindMap:
		last := len(n.Values) - 1
		if last < 0 {
			return
		}
		b.nodes -= 1 + treeSize(n.Values[last])
		n.Keys, n.Values = n.Keys[:last], n.Values[:last]
	case KindArray:
		last := len(n.Items) - 1
		if last < 0 {
			return
		}
		b.nodes -= treeSize(n.Items[last])
		n.Items = n.Items[:last]
	}
}

// treeSize counts the nodes and map keys of n as the budget does.
func treeSize(n *Node) int {
	c := 1 + len(n.Keys)
	for _, v := range n.Values {
		c += treeSize(v)
	}
	for _, item := range n.Items {
		c += treeSize(item)
	}
	return c
}

// lookup returns the value of key in the map m, or nil when m is not a map or
// has no such key.
func lookup(m *Node, key string) *Node {
	if m == nil || m.Kind != KindMap {
		return nil
	}
	for i, k := range m.Keys {
		if k == key {
			return m.Values[i]
		}
	}
	return nil
}

// stringAt returns the value of key in m when it is a string.
func stringAt(m *Node, key string) (string, bool) {
	v := lookup(m, key)
	if v == nil || v.Kind != KindString {
		return "", false
	}
	return v.Text, true
}

// isTrue reports whether n is the bool true.
func isTrue(n *Node) bool {
	return n != nil && n.Kind == KindBool && n.Text == "true"
}

// lineAt returns the line of the value of key in m, or 0.
func lineAt(m *Node, key string) int {
	if v := lookup(m, key); v != nil {
		return v.Line
	}
	return 0
}
