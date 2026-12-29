package openapi

import "strings"

// Note records one change conversion made to a document. Pointer is the JSON
// pointer of the place the change concerns, cut as an Error's pointer is when
// it is longer than 1024 bytes. Text says in plain English what changed; it
// may name keywords but never quotes a value of the document.
type Note struct {
	Code    string
	Pointer string
	Text    string
	// Document is false when Pointer is a place of the source document (the
	// version converters), and true when it is a place of the converted 3.2
	// document (the common pass). For a 3.0 or 3.2 source the two pointers
	// are the same text; for a 2.0 source they can differ.
	Document bool
}

// Blocker is a place of a converted document that External Services cannot
// use. Pointer is the JSON pointer of that place, cut as an Error's pointer
// is.
type Blocker struct {
	Code    Code
	Pointer string
	// Document is false when Pointer is a place of the source document (the
	// version converters), and true when it is a place of the converted 3.2
	// document (the common pass).
	Document bool
}

// noteTexts holds the text of each note code.
var noteTexts = map[string]string{
	"servers":                "The base path became the server URL; host and schemes are kept as an extension with no effect.",
	"components":             "The section moved under components, and references to it were rewritten.",
	"security-schemes":       "The security definitions moved to components unchanged; they are not used.",
	"parameter-schema":       "The type keywords of the parameter moved into its schema.",
	"request-body":           "The body parameter became a request body.",
	"request-body-inlined":   "The body parameter was copied into the operation, as its media types differ from the document's.",
	"form-parameter-inlined": "The form parameter is copied into each form request body that uses it.",
	"form-body":              "The form parameters became an application/x-www-form-urlencoded request body.",
	"media-type-default":     "No media type was declared, so the default for the schema was used.",
	"response-content":       "The response schema became content for each media type.",
	"exclusive-bound":        "A boolean exclusive bound became a number or was removed.",
	"nullable":               "x-nullable became a null member of the type.",
	"nullable-no-type":       "A nullable marker was removed from a schema without a type.",
	"operation-schemes":      "The schemes of the operation are ignored.",
	"nullable-keyword":       "nullable became a null member of the type.",
	"ref-siblings":           "The keys beside a reference were removed; only the reference is kept.",
	"servers-extra":          "Only the first server is used; the other servers were removed.",
	"reserved-header":        "A header parameter named Accept, Content-Type or Authorization was removed; the callout sets these headers itself.",
}

// convert2 converts a 2.0 document to a new 3.2 tree. A document of another
// family is a CodeVersion *Error.
//
// The output is a fresh tree: doc.Root is not changed, and every output node
// has its own place (Node.Pointer) in the output. A node derived from a source
// node keeps that node's Line; a node conversion makes up has Line 0. Every
// node and map key of the output counts against lim.Nodes, counted afresh for
// the output; the first one over is a CodeNodes *Error, and then nothing else
// is returned. Recursion follows the source tree, so it goes no deeper than
// the source does.
//
// The output holds "openapi" "3.2.0", "info", "servers", the other top-level
// keys kept in source order ("tags", "externalDocs", "security", "paths" and
// extensions), and "components" last when it holds anything. Inside every map
// that is copied the source order is kept.
//
// A blocker never stops conversion: the place it refuses is left out of the
// output, and every blocker of the document is returned once. Notes are kept
// once per code and place, in the order conversion makes them, at most 1000;
// past that one last note with code "notes-truncated", pointer "" and text
// "<n> more notes" counts the rest. The codes are the keys of noteTexts.
func convert2(doc *Doc, lim Limits) (out *Node, notes []Note, blockers []Blocker, err error) {
	if doc == nil || doc.Family != "2.0" || doc.Root == nil || doc.Root.Kind != KindMap {
		return nil, nil, nil, &Error{Code: CodeVersion}
	}
	defer func() {
		if e := budgetError(recover()); e != nil {
			out, notes, blockers, err = nil, nil, nil, e
		}
	}()
	c := newConv2(doc.Root, lim)
	out = c.document()
	return out, c.finalNotes(), c.blockers, nil
}

// conv2 is one conversion of a 2.0 document. It reports through the
// embedded recorder.
type conv2 struct {
	recorder
	b    *builder
	root *Node
	res  resolver

	// consumes and produces are the document's media types, deduplicated.
	consumes, produces []string
}

func newConv2(root *Node, lim Limits) *conv2 {
	c := &conv2{
		recorder: newRecorder(),
		b:        newBuilder(lim),
		root:     root,
		res:      resolver{root: root, keys: make(map[*Node]map[string]int)},
		consumes: mediaList(lookup(root, "consumes")),
		produces: mediaList(lookup(root, "produces")),
	}
	c.b.ref = c.anyRef
	return c
}

// copy copies src into out at key, rewriting references.
func (c *conv2) copy(out *Node, key string, src *Node) {
	c.b.copyTree(out, key, src)
}

func isExtension(key string) bool { return strings.HasPrefix(key, "x-") }

// document converts the root.
func (c *conv2) document() *Node {
	src := c.root
	out := c.b.addMap(nil, "", src.Line)
	c.b.addString(out, "openapi", "3.2.0", 0)
	if info := lookup(src, "info"); info != nil {
		c.copy(out, "info", info)
	}
	c.servers(out)
	for i, k := range src.Keys {
		v := src.Values[i]
		switch k {
		case "swagger", "info", "host", "basePath", "schemes", "consumes", "produces",
			"definitions", "parameters", "responses", "securityDefinitions":
		case "paths":
			c.paths(out, v)
		case "tags", "externalDocs", "security":
			c.copy(out, k, v)
		default:
			if isExtension(k) {
				c.copy(out, k, v)
			} else {
				c.block(CodeKeyword, src, k)
			}
		}
	}
	c.components(out)
	return out
}

// servers adds the one server: the base path, with host and schemes kept as
// an extension.
func (c *conv2) servers(out *Node) {
	src := c.root
	list := c.b.addArray(out, "servers", 0)
	entry := c.b.addMap(list, "", 0)
	switch base := lookup(src, "basePath"); {
	case base == nil:
		c.b.addString(entry, "url", "/", 0)
		c.note("servers", nil, "")
	case base.Kind == KindString:
		c.b.addString(entry, "url", base.Text, base.Line)
		c.note("servers", src, "basePath")
	default:
		c.b.addString(entry, "url", "/", 0)
		c.block(CodeKeyword, src, "basePath")
	}
	host, schemes := lookup(src, "host"), lookup(src, "schemes")
	if host == nil && schemes == nil {
		return
	}
	h := c.b.addMap(entry, "x-salescompel-source-host", 0)
	if host != nil {
		c.copy(h, "host", host)
	}
	if schemes != nil {
		c.copy(h, "schemes", schemes)
	}
}

// components adds "components" from definitions, parameters, responses and
// security definitions, when any of them holds something.
func (c *conv2) components(out *Node) {
	src := c.root
	for _, k := range []string{"definitions", "parameters", "responses", "securityDefinitions"} {
		v := lookup(src, k)
		switch {
		case v == nil:
			continue
		case v.Kind != KindMap:
			c.block(CodeKeyword, src, k)
		case k == "securityDefinitions":
			c.note("security-schemes", src, k)
		default:
			c.note("components", src, k)
		}
	}
	defs, resps := mapAt(src, "definitions"), mapAt(src, "responses")
	secs, params := mapAt(src, "securityDefinitions"), mapAt(src, "parameters")
	var plain, bodies []int
	if params != nil {
		for i, name := range params.Keys {
			switch in, _ := stringAt(params.Values[i], "in"); in {
			case "body":
				bodies = append(bodies, i)
			case "formData":
				c.note("form-parameter-inlined", params, name)
			default:
				plain = append(plain, i)
			}
		}
	}
	if !hasKeys(defs) && !hasKeys(resps) && !hasKeys(secs) && len(plain) == 0 && len(bodies) == 0 {
		return
	}
	comp := c.b.addMap(out, "components", 0)
	if hasKeys(defs) {
		m := c.b.addMap(comp, "schemas", defs.Line)
		for i, name := range defs.Keys {
			c.schema(m, name, defs.Values[i], nil, false)
		}
	}
	if hasKeys(resps) {
		m := c.b.addMap(comp, "responses", resps.Line)
		for i, name := range resps.Keys {
			c.response(m, name, resps.Values[i], c.produces)
		}
	}
	if len(plain) > 0 {
		m := c.b.addMap(comp, "parameters", params.Line)
		for _, i := range plain {
			c.parameter(m, params.Keys[i], params.Values[i])
		}
		if len(m.Keys) == 0 {
			c.b.dropLast(comp)
		}
	}
	if len(bodies) > 0 {
		m := c.b.addMap(comp, "requestBodies", params.Line)
		for _, i := range bodies {
			c.note("request-body", params, params.Keys[i])
			c.requestBody(m, params.Keys[i], params.Values[i], c.consumes)
		}
	}
	if hasKeys(secs) {
		c.copy(comp, "securitySchemes", secs)
	}
	if len(comp.Keys) == 0 {
		c.b.dropLast(out)
	}
}

// mapAt returns the value of key in m when it is a map.
func mapAt(m *Node, key string) *Node {
	if v := lookup(m, key); v != nil && v.Kind == KindMap {
		return v
	}
	return nil
}

// hasKeys reports whether m is a map with at least one key.
func hasKeys(m *Node) bool { return m != nil && len(m.Keys) > 0 }
