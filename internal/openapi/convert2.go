package openapi

import (
	"strconv"
	"strings"
)

// Note records one change conversion made to a document. Pointer is the JSON
// pointer of the place in the source document the change concerns, cut as an
// Error's pointer is when it is longer than 1024 bytes. Text says in plain
// English what changed; it may name keywords but never quotes a value of the
// document.
type Note struct {
	Code    string
	Pointer string
	Text    string
}

// Blocker is a place of a converted document that External Services cannot
// use. Pointer is the JSON pointer of that place in the source document, cut
// as an Error's pointer is.
type Blocker struct {
	Code    Code
	Pointer string
}

// maxNotes is the most notes a conversion returns before its last note, which
// counts the rest.
const maxNotes = 1000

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
	"nullable-no-type":       "x-nullable was removed from a schema without a type.",
	"operation-schemes":      "The schemes of the operation are ignored.",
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

// location is a place in the source: the child of parent at token.
type location struct {
	parent *Node
	token  string
}

type noteKey struct {
	code string
	at   location
}

type blockKey struct {
	code Code
	at   location
}

// conv2 is one conversion of a 2.0 document.
type conv2 struct {
	b        *builder
	root     *Node
	res      resolver
	notes    []Note
	more     int
	noted    map[noteKey]bool
	blockers []Blocker
	blocked  map[blockKey]bool

	// consumes and produces are the document's media types, deduplicated.
	consumes, produces []string
}

func newConv2(root *Node, lim Limits) *conv2 {
	c := &conv2{
		b:        newBuilder(lim),
		root:     root,
		res:      resolver{root: root, keys: make(map[*Node]map[string]int)},
		noted:    make(map[noteKey]bool),
		blocked:  make(map[blockKey]bool),
		consumes: mediaList(lookup(root, "consumes")),
		produces: mediaList(lookup(root, "produces")),
	}
	c.b.ref = c.anyRef
	return c
}

// note records the note code for the child of parent at token, once.
func (c *conv2) note(code string, parent *Node, token string) {
	k := noteKey{code, location{parent, token}}
	if c.noted[k] {
		return
	}
	c.noted[k] = true
	if len(c.notes) >= maxNotes {
		c.more++
		return
	}
	c.notes = append(c.notes, Note{Code: code, Pointer: clippedPointer(parent, token), Text: noteTexts[code]})
}

// noteAt records the note code for the source node n.
func (c *conv2) noteAt(code string, n *Node) {
	c.note(code, n.parent, n.token)
}

// block records the blocker code for the child of parent at token, once.
func (c *conv2) block(code Code, parent *Node, token string) {
	k := blockKey{code, location{parent, token}}
	if c.blocked[k] {
		return
	}
	c.blocked[k] = true
	c.blockers = append(c.blockers, Blocker{Code: code, Pointer: clippedPointer(parent, token)})
}

// blockAt records the blocker code for the source node n.
func (c *conv2) blockAt(code Code, n *Node) {
	c.block(code, n.parent, n.token)
}

// finalNotes returns the notes, with the count of those left out.
func (c *conv2) finalNotes() []Note {
	if c.more == 0 {
		return c.notes
	}
	return append(c.notes, Note{Code: "notes-truncated", Text: strconv.Itoa(c.more) + " more notes"})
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
