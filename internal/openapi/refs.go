package openapi

import (
	"net/url"
	"strconv"
	"strings"
)

// checkRefs checks every reference in the tree under root: each map entry
// whose key is "$ref" and whose value is a string, wherever it is, examples
// included. Errors point at that "$ref" entry.
//
// Every reference is resolved first, in document order, and the first that
// fails is the error. A reference must be local: "#" followed by a
// percent-encoded JSON pointer ("" for the root, else starting with "/");
// anything else, or a bad percent escape, is CodeExternalRef. Its target must
// exist (CodeRefMissing): each token, with "~1" read as "/" and "~0" as "~",
// is a key of a map or the decimal index, without leading zeros, of an item.
//
// Only then are loops looked for, on a graph whose vertices are the targets.
// A reference adds an edge from every target that encloses its map (the map
// itself included) to its own target; the edge is an alias when that
// enclosing target is the map itself, so the target is nothing but a
// reference. A target is named when it is a direct child of
// /components/schemas or /definitions. A loop among targets that are not
// named, or a loop of alias edges, is CodeRefCycle at the first reference in
// document order whose edge lies on such a loop. Loops through a named
// schema that is a schema are allowed.
func checkRefs(root *Node) error {
	refs := collectRefs(root)
	if len(refs) == 0 {
		return nil
	}
	res := resolver{root: root, keys: make(map[*Node]map[string]int)}
	for i := range refs {
		target, code := res.resolve(refs[i].text)
		if code != "" {
			return errorAt(code, refs[i].owner, "$ref")
		}
		refs[i].target = target
	}
	if at := firstOnCycle(refs); at >= 0 {
		return errorAt(CodeRefCycle, refs[at].owner, "$ref")
	}
	return nil
}

// reference is one "$ref" entry: the map that holds it, its text and,
// once resolved, its target.
type reference struct {
	owner  *Node
	text   string
	target *Node
}

// collectRefs returns the references under root in document order. The walk
// keeps its own stack, so it does not recurse.
func collectRefs(root *Node) []reference {
	var refs []reference
	stack := []*Node{root}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch n.Kind {
		case KindString:
			// Only a map's entry has the token "$ref": an item's is decimal.
			if n.parent != nil && n.token == "$ref" {
				refs = append(refs, reference{owner: n.parent, text: n.Text})
			}
		case KindMap:
			for i := len(n.Values) - 1; i >= 0; i-- {
				stack = append(stack, n.Values[i])
			}
		case KindArray:
			for i := len(n.Items) - 1; i >= 0; i-- {
				stack = append(stack, n.Items[i])
			}
		}
	}
	return refs
}

// resolver finds the targets of local references. It indexes a map's keys
// the first time a reference steps through that map, so many references into
// one large map cost one pass over its keys.
type resolver struct {
	root *Node
	keys map[*Node]map[string]int
}

var pointerUnescaper = strings.NewReplacer("~1", "/", "~0", "~")

// resolve returns the target of ref, or the code that refuses it.
func (r *resolver) resolve(ref string) (*Node, Code) {
	frag, ok := strings.CutPrefix(ref, "#")
	if !ok {
		return nil, CodeExternalRef
	}
	frag, err := url.PathUnescape(frag)
	if err != nil {
		return nil, CodeExternalRef
	}
	if frag == "" {
		return r.root, ""
	}
	if frag[0] != '/' {
		return nil, CodeExternalRef
	}
	n := r.root
	for rest := frag[1:]; ; {
		tok, next, more := strings.Cut(rest, "/")
		if n = r.step(n, pointerUnescaper.Replace(tok)); n == nil {
			return nil, CodeRefMissing
		}
		if !more {
			return n, ""
		}
		rest = next
	}
}

// step returns the child of n at token, or nil when there is none.
func (r *resolver) step(n *Node, token string) *Node {
	switch n.Kind {
	case KindMap:
		index, ok := r.keys[n]
		if !ok {
			index = make(map[string]int, len(n.Keys))
			for i, k := range n.Keys {
				index[k] = i
			}
			r.keys[n] = index
		}
		if i, ok := index[token]; ok {
			return n.Values[i]
		}
	case KindArray:
		if token == "" || (len(token) > 1 && token[0] == '0') || !isDigits(token, 10) {
			return nil
		}
		if i, err := strconv.Atoi(token); err == nil && i < len(n.Items) {
			return n.Items[i]
		}
	}
	return nil
}

// refEdge is an edge of the reference graph, added by reference ref.
type refEdge struct {
	from, to int
	ref      int
	alias    bool
}

// firstOnCycle returns the index of the first reference whose edge lies on a
// forbidden loop, or -1. A reference's map has at most as many enclosing
// targets as the tree is deep, so the edges are at most that many per
// reference.
func firstOnCycle(refs []reference) int {
	vertex := make(map[*Node]int)
	var named []bool
	for _, ref := range refs {
		if _, ok := vertex[ref.target]; !ok {
			vertex[ref.target] = len(named)
			named = append(named, isNamedSchema(ref.target))
		}
	}
	var edges []refEdge
	for i, ref := range refs {
		to := vertex[ref.target]
		for a := ref.owner; a != nil; a = a.parent {
			if from, ok := vertex[a]; ok {
				edges = append(edges, refEdge{from: from, to: to, ref: i, alias: a == ref.owner})
			}
		}
	}
	unnamed := onCycle(len(named), edges, func(e refEdge) bool { return !named[e.from] && !named[e.to] })
	alias := onCycle(len(named), edges, func(e refEdge) bool { return e.alias })
	// The edges were added in reference order.
	for i, e := range edges {
		if unnamed[i] || alias[i] {
			return e.ref
		}
	}
	return -1
}

// isNamedSchema reports whether n is /components/schemas/<name> or
// /definitions/<name>.
func isNamedSchema(n *Node) bool {
	p := n.parent
	if p == nil || p.parent == nil {
		return false
	}
	if p.token == "definitions" {
		return p.parent.parent == nil
	}
	return p.token == "schemas" && p.parent.token == "components" &&
		p.parent.parent != nil && p.parent.parent.parent == nil
}

// onCycle marks each edge that keep selects and that lies on a loop of the
// subgraph of selected edges: a self loop, or an edge inside a strongly
// connected component of more than one vertex.
func onCycle(vertices int, edges []refEdge, keep func(refEdge) bool) []bool {
	adj := make([][]int, vertices)
	for _, e := range edges {
		if keep(e) {
			adj[e.from] = append(adj[e.from], e.to)
		}
	}
	comp, size := components(adj)
	marks := make([]bool, len(edges))
	for i, e := range edges {
		if keep(e) && comp[e.from] == comp[e.to] && (e.from == e.to || size[comp[e.from]] > 1) {
			marks[i] = true
		}
	}
	return marks
}

// components returns the strongly connected component of each vertex and
// the size of each component, by Tarjan's algorithm with its own call stack
// rather than recursion.
func components(adj [][]int) (comp, size []int) {
	n := len(adj)
	index := make([]int, n) // 0 is unvisited, else the visit number
	low := make([]int, n)
	onStack := make([]bool, n)
	comp = make([]int, n)
	var stack []int
	type frame struct{ v, next int }
	var calls []frame
	visits := 0
	visit := func(v int) {
		visits++
		index[v], low[v] = visits, visits
		stack = append(stack, v)
		onStack[v] = true
		calls = append(calls, frame{v: v})
	}
	for s := 0; s < n; s++ {
		if index[s] != 0 {
			continue
		}
		visit(s)
		for len(calls) > 0 {
			top := len(calls) - 1
			v := calls[top].v
			if next := calls[top].next; next < len(adj[v]) {
				calls[top].next++
				w := adj[v][next]
				if index[w] == 0 {
					visit(w)
				} else if onStack[w] && index[w] < low[v] {
					low[v] = index[w]
				}
				continue
			}
			if low[v] == index[v] {
				c, count := len(size), 0
				for {
					w := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					onStack[w] = false
					comp[w] = c
					count++
					if w == v {
						break
					}
				}
				size = append(size, count)
			}
			calls = calls[:top]
			if top > 0 {
				if u := calls[top-1].v; low[v] < low[u] {
					low[u] = low[v]
				}
			}
		}
	}
	return comp, size
}
