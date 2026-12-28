package openapi

import (
	"net/url"
	"strings"
)

// A 3.x converter walks only some places: the paths, their path items and
// operations, and components' schemas, parameters, request bodies, responses
// and headers. Everything else (extensions, examples, links, callbacks, a
// schema's example) is copied unchecked, so a reference into it would carry
// unchecked content into a walked place: refKind names the walked kind a
// reference stands for, and refWalked checks that its target is one.
type refKind int

const (
	refSchema refKind = iota
	refParameter
	refRequestBody
	refResponse
	refHeader
	refPathItem
)

var refSections = map[refKind]string{
	refParameter:   "parameters",
	refRequestBody: "requestBodies",
	refResponse:    "responses",
	refHeader:      "headers",
}

// refWalked reports whether the local reference ref names a place walked as
// kind: a path item is a direct child of /paths; a schema is a named schema
// of /components/schemas or a schema below one, reached through properties,
// items and additionalProperties (not, allOf, anyOf and oneOf are refused
// with their keyword, and the schemas inside them aren't walked); any other
// kind is a whole component of its own section. A schema inside a path is
// refused as well, as a 2.0 document's is.
func refWalked(ref string, kind refKind) bool {
	tokens, ok := refTokens(ref)
	if !ok {
		return false
	}
	switch kind {
	case refPathItem:
		return len(tokens) == 2 && tokens[0] == "paths"
	case refSchema:
		if len(tokens) < 3 || tokens[0] != "components" || tokens[1] != "schemas" {
			return false
		}
		return schemaBelow(tokens[3:])
	}
	return len(tokens) == 3 && tokens[0] == "components" && tokens[1] == refSections[kind]
}

// schemaBelow reports whether the tokens lead from a schema to a schema the
// block pass walks: through properties, items and additionalProperties
// only. A schema inside not, allOf, anyOf or oneOf is not walked (the
// keyword is refused), so a reference to it would carry unchecked content.
func schemaBelow(tokens []string) bool {
	for len(tokens) > 0 {
		switch tokens[0] {
		case "items", "additionalProperties":
			tokens = tokens[1:]
		case "properties":
			if len(tokens) < 2 {
				return false
			}
			tokens = tokens[2:]
		default:
			return false
		}
	}
	return true
}

// refTokens returns the unescaped tokens of a local reference, as resolve
// reads them; false for any other text.
func refTokens(ref string) ([]string, bool) {
	frag, ok := strings.CutPrefix(ref, "#")
	if !ok {
		return nil, false
	}
	frag, err := url.PathUnescape(frag)
	if err != nil || !strings.HasPrefix(frag, "/") {
		return nil, false
	}
	tokens := strings.Split(frag[1:], "/")
	for i, tok := range tokens {
		tokens[i] = pointerUnescaper.Replace(tok)
	}
	return tokens, true
}

// walkedRef reports whether the "$ref" of src names a place walked as kind,
// and blocks it as CodeRefTarget when it doesn't. A "$ref" that isn't a
// string is left to the copy, as before.
func (c *conv3) walkedRef(src *Node, kind refKind) bool {
	ref := lookup(src, "$ref")
	if ref == nil || ref.Kind != KindString || refWalked(ref.Text, kind) {
		return true
	}
	c.block(CodeRefTarget, src, "$ref")
	return false
}
