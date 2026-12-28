package openapi

import "strings"

// convert3 converts a 3.0 document to a new 3.2 tree. A document of another
// family, or none, is a CodeVersion *Error.
//
// It converts what 3.2 writes differently: "nullable" becomes a null member
// of the type and of an enum (or is removed from a schema without a type), a
// boolean exclusive bound becomes a number or is removed, and the keys beside
// a "$ref" are removed (a path item given by reference is copied as it is).
// Examples, defaults and enum values are data and are copied unchanged, as
// are info, tags, external docs, security and security schemes. Each change
// is a note; the codes are the keys of noteTexts.
//
// The server and parameter rules, which native shares: only the first server
// is kept, the others are dropped with a "servers-extra"
// warning; a server URL with a variable (CodeServerVariable), servers on a
// path item or an operation (CodeOperationServers) and a parameter given by
// content (CodeParameterContent) are blockers. A key outside the 3.0
// vocabulary is a CodeKeyword blocker.
//
// The output is a fresh tree; doc.Root is not changed. It keeps the source's
// order, top-level keys included, with the "openapi" value "3.2.0" in place.
// Every output node keeps the line of the source node it comes from; a node
// conversion makes up has Line 0. Every node and map key of the output counts
// against lim.Nodes; the first one over is a CodeNodes *Error, and then
// nothing else is returned. Recursion follows the source tree.
//
// A blocker never stops conversion: the place it refuses is left out of the
// output, and every blocker is returned once with its source pointer. Notes
// are capped as convert2's are.
func convert3(doc *Doc, lim Limits) (out *Node, notes, warnings []Note, blockers []Blocker, err error) {
	return convert3x(doc, lim, "3.0")
}

// native checks a native 3.2 document against the vocabulary External
// Services takes and returns it as a new tree, as convert3 does. A document
// of another family, or none, is a CodeVersion *Error.
//
// The vocabulary is 3.0's, with a schema "type" that may also be an array of
// one type other than "null" and, optionally, "null"; exclusive bounds are
// numbers; a schema "$ref" stands alone, as JSON Schema 2020-12 would apply
// its siblings. Everything else is a CodeKeyword blocker at its key: other
// type arrays, "nullable", boolean exclusive bounds, keys beside a schema
// "$ref", the 2020-12 keywords ("const", "prefixItems", "if", "then", "else",
// "$defs", "unevaluatedProperties", "unevaluatedItems" and any other), the
// "query" method, "additionalOperations", the "querystring" location,
// "itemSchema", "webhooks", "jsonSchemaDialect", "$self", and the "pathItems"
// and "mediaTypes" components. The server and parameter rules of convert3
// hold too. Nothing is converted, so a native document makes no notes.
// Composition, discriminators, callbacks and binary content are left in the
// output for the common pass to refuse.
func native(doc *Doc, lim Limits) (out *Node, notes, warnings []Note, blockers []Blocker, err error) {
	return convert3x(doc, lim, "3.2")
}

// convert3x runs the walk of a 3.x document of family.
func convert3x(doc *Doc, lim Limits, family string) (out *Node, notes, warnings []Note, blockers []Blocker, err error) {
	if doc == nil || doc.Family != family || doc.Root == nil || doc.Root.Kind != KindMap {
		return nil, nil, nil, nil, &Error{Code: CodeVersion}
	}
	defer func() {
		if e := budgetError(recover()); e != nil {
			out, notes, warnings, blockers, err = nil, nil, nil, nil, e
		}
	}()
	c := &conv3{recorder: newRecorder(), b: newBuilder(lim), is32: family == "3.2"}
	out = c.document(doc.Root)
	return out, c.finalNotes(), c.finalWarnings(), c.blockers, nil
}

// conv3 is one walk of a 3.0 or native 3.2 document. It reports through the
// embedded recorder. The walk of the document's structure is shared; only
// schemas are handled by family (schema30, schema32).
type conv3 struct {
	recorder
	b    *builder
	is32 bool // a native 3.2 document
}

// copy copies src into out at key as it is.
func (c *conv3) copy(out *Node, key string, src *Node) {
	c.b.copyTree(out, key, src)
}

// document walks the root.
func (c *conv3) document(src *Node) *Node {
	out := c.b.addMap(nil, "", src.Line)
	for i, k := range src.Keys {
		v := src.Values[i]
		switch k {
		case "openapi":
			c.b.addString(out, k, "3.2.0", v.Line)
		case "info", "tags", "externalDocs", "security":
			c.copy(out, k, v)
		case "servers":
			c.servers(out, v)
		case "paths":
			c.paths(out, v)
		case "components":
			c.components(out, v)
		default:
			c.other(out, src, k, v)
		}
	}
	return out
}

// other copies the entry k of the source map src into out when it is an
// extension, and blocks it otherwise.
func (c *conv3) other(out, src *Node, k string, v *Node) {
	if isExtension(k) {
		c.copy(out, k, v)
	} else {
		c.block(CodeKeyword, src, k)
	}
}

// servers adds the document's servers: the first one only, as it is, when
// its URL holds no variable. The others are dropped with one warning at the
// second. A first server with a variable is blocked at its URL and left out
// with the whole list.
func (c *conv3) servers(out, src *Node) {
	if src.Kind != KindArray {
		c.blockAt(CodeKeyword, src)
		return
	}
	if len(src.Items) > 1 {
		c.warn("servers-extra", src, "1")
	}
	if len(src.Items) == 0 {
		c.copy(out, "servers", src)
		return
	}
	first := src.Items[0]
	if first.Kind != KindMap {
		c.blockAt(CodeKeyword, first)
		return
	}
	url := lookup(first, "url")
	switch {
	case url == nil:
		c.blockAt(CodeKeyword, first)
		return
	case url.Kind != KindString:
		c.block(CodeKeyword, first, "url")
		return
	case strings.ContainsAny(url.Text, "{}"):
		c.block(CodeServerVariable, first, "url")
		return
	}
	list := c.b.addArray(out, "servers", src.Line)
	c.copy(list, "", first)
}

// componentCopied are the component sections copied as they are; callbacks
// are left for the common pass to refuse.
var componentCopied = map[string]bool{
	"examples": true, "securitySchemes": true, "links": true, "callbacks": true,
}

// components walks the components object.
func (c *conv3) components(out, src *Node) {
	if src.Kind != KindMap {
		c.blockAt(CodeKeyword, src)
		return
	}
	m := c.b.addMap(out, "components", src.Line)
	for i, k := range src.Keys {
		v := src.Values[i]
		switch {
		case componentCopied[k]:
			c.copy(m, k, v)
		case k == "schemas" || k == "responses" || k == "parameters" || k == "requestBodies" || k == "headers":
			c.named(m, k, v)
		default:
			c.other(m, src, k, v)
		}
	}
}

// named walks a map of named objects of the kind section ("schemas",
// "responses", "parameters", "requestBodies" or "headers") into out at
// section.
func (c *conv3) named(out *Node, section string, src *Node) {
	if src.Kind != KindMap {
		c.blockAt(CodeKeyword, src)
		return
	}
	m := c.b.addMap(out, section, src.Line)
	for i, name := range src.Keys {
		v := src.Values[i]
		switch section {
		case "schemas":
			c.schema(m, name, v)
		case "responses":
			c.response(m, name, v)
		case "parameters":
			c.parameter(m, name, v)
		case "requestBodies":
			c.requestBody(m, name, v)
		case "headers":
			c.header(m, name, v)
		}
	}
}
