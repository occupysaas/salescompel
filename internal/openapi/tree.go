package openapi

import "unicode/utf8"

// The tree of a converted document, for the packages that read it (the
// External Services model): decoding without the reference check, lookups,
// reference resolution and pointers cut as blockers cut them.

// DecodeJSON reads one JSON document into a Node tree under lim, as Read does
// for JSON, but checks no version and no reference: a document that left out
// a blocked place may hold a reference whose target is gone. Errors are
// *Error values and never quote the document.
func DecodeJSON(src []byte, lim Limits) (*Node, error) {
	return decodeJSON(src, lim)
}

// Lookup returns the value of key in the map m, the first of equal keys, or
// nil when m is nil, not a map, or has no such key.
func Lookup(m *Node, key string) *Node {
	return lookup(m, key)
}

// Resolver finds the targets of local references in one tree. It indexes a
// map's keys the first time a reference steps through that map, so many
// references into one large map cost one pass over its keys.
type Resolver struct {
	r resolver
}

// NewResolver returns a Resolver for the tree under root.
func NewResolver(root *Node) *Resolver {
	return &Resolver{resolver{root: root, keys: make(map[*Node]map[string]int)}}
}

// Resolve returns the target of the local reference ref ("#" followed by a
// percent-encoded JSON pointer), or nil when ref is not local or its target
// is missing.
func (r *Resolver) Resolve(ref string) *Node {
	n, code := r.r.resolve(ref)
	if code != "" {
		return nil
	}
	return n
}

// Resolve returns the target of the local reference ref in the tree under
// root, or nil; see Resolver.Resolve. Each call indexes the maps it steps
// through anew: a caller resolving many references uses a Resolver.
func Resolve(root *Node, ref string) *Node {
	return NewResolver(root).Resolve(ref)
}

// ClipPointer cuts a pointer as an Error's pointer is cut: one longer than
// 1024 bytes is cut at a character boundary to at most 1024 bytes and ends
// in "…"; a shorter one is returned as it is.
func ClipPointer(p string) string {
	if len(p) <= maxErrorPointer {
		return p
	}
	cut := maxErrorPointer
	for cut > 0 && !utf8.RuneStart(p[cut]) {
		cut--
	}
	return p[:cut] + "…"
}
