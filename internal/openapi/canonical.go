package openapi

import (
	"bytes"
	"encoding/json"
)

// canonicalJSON writes tree as the canonical document: compact JSON with no
// insignificant whitespace, map keys in the tree's order, numbers and bools as
// their Text (Read and the converters keep a number as written, so 1.50 stays
// 1.50), and strings escaped as encoding/json escapes them but with no HTML
// escaping, so "<", ">" and "&" appear as they are. A node in drop is left
// out, with its key in a map or its place in an array.
//
// The same tree always gives the same bytes, and a document written here
// reads back to the same tree. Recursion follows the tree, which the node
// budget and the depth limit bound.
func canonicalJSON(tree *Node, drop map[*Node]bool) []byte {
	w := &canonWriter{drop: drop}
	w.enc = json.NewEncoder(&w.buf)
	w.enc.SetEscapeHTML(false)
	w.node(tree)
	return w.buf.Bytes()
}

// canonWriter is one run of canonicalJSON.
type canonWriter struct {
	buf  bytes.Buffer
	enc  *json.Encoder
	drop map[*Node]bool
}

func (w *canonWriter) node(n *Node) {
	switch n.Kind {
	case KindNull:
		w.buf.WriteString("null")
	case KindBool, KindNumber:
		w.buf.WriteString(n.Text)
	case KindString:
		w.str(n.Text)
	case KindArray:
		w.buf.WriteByte('[')
		first := true
		for _, item := range n.Items {
			if w.drop[item] {
				continue
			}
			if !first {
				w.buf.WriteByte(',')
			}
			first = false
			w.node(item)
		}
		w.buf.WriteByte(']')
	case KindMap:
		w.buf.WriteByte('{')
		first := true
		for i, k := range n.Keys {
			v := n.Values[i]
			if w.drop[v] {
				continue
			}
			if !first {
				w.buf.WriteByte(',')
			}
			first = false
			w.str(k)
			w.buf.WriteByte(':')
			w.node(v)
		}
		w.buf.WriteByte('}')
	}
}

// str writes s as a JSON string. The encoder ends what it writes with a
// newline, which is taken off again.
func (w *canonWriter) str(s string) {
	if err := w.enc.Encode(s); err != nil {
		// A Go string always encodes; this keeps the output valid anyway.
		w.buf.WriteString(`""`)
		return
	}
	w.buf.Truncate(w.buf.Len() - 1)
}
