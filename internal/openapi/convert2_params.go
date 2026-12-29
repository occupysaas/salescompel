package openapi

import "strings"

// paramKept are the fields a 2.0 query, path or header parameter keeps.
var paramKept = map[string]bool{
	"name": true, "in": true, "description": true, "required": true,
	"allowEmptyValue": true, "deprecated": true,
}

// paramMoved are the fields of a 2.0 non-body parameter or header that move
// into its schema.
var paramMoved = map[string]bool{
	"type": true, "format": true, "items": true, "enum": true, "default": true,
	"maximum": true, "exclusiveMaximum": true, "minimum": true, "exclusiveMinimum": true,
	"maxLength": true, "minLength": true, "pattern": true, "maxItems": true, "minItems": true,
	"uniqueItems": true, "multipleOf": true, "x-nullable": true,
}

// bodyKeys are the fields of a 2.0 body parameter besides extensions.
var bodyKeys = map[string]bool{"name": true, "in": true, "description": true, "required": true, "schema": true}

func isMoved(key string) bool { return paramMoved[key] }

// paramEntry is one item of a parameters list.
type paramEntry struct {
	// src is the item; def is the parameter: src, or the component src
	// refers to.
	src, def *Node
	// ref is the reference's text after "#/parameters/" for a component, ""
	// for an inline parameter.
	ref      string
	name, in string
}

// knownIn reports whether in is a 2.0 parameter location.
func knownIn(in string) bool {
	switch in {
	case "query", "path", "header", "body", "formData":
		return true
	}
	return false
}

// blockIn blocks a parameter whose location is missing or unknown.
func (c *conv2) blockIn(p *Node) {
	if lookup(p, "in") != nil {
		c.block(CodeKeyword, p, "in")
	} else {
		c.blockAt(CodeKeyword, p)
	}
}

// entries resolves the items of a parameters list. An item that is not a
// map, refers to anything but a whole parameter, or has no known location is
// blocked and left out.
func (c *conv2) entries(list *Node) []paramEntry {
	if list.Kind != KindArray {
		c.blockAt(CodeKeyword, list)
		return nil
	}
	var out []paramEntry
	for _, item := range list.Items {
		if item.Kind != KindMap {
			c.blockAt(CodeKeyword, item)
			continue
		}
		e := paramEntry{src: item, def: item}
		if ref, ok := stringAt(item, "$ref"); ok {
			p := c.place(ref)
			if p.section != "parameters" || p.depth != 1 {
				c.block(CodeRefTarget, item, "$ref")
				continue
			}
			e.def, e.ref = p.target, p.rest
		}
		e.name, _ = stringAt(e.def, "name")
		e.in, _ = stringAt(e.def, "in")
		if !knownIn(e.in) {
			c.blockIn(e.def)
			continue
		}
		out = append(out, e)
	}
	return out
}

// styleFor returns the 3.x style and explode of an array in the location in
// ("header" also for a response header) with the collectionFormat cf, and
// whether it has one.
func styleFor(in, cf string) (style string, explode, ok bool) {
	switch in {
	case "query":
		switch cf {
		case "csv":
			return "form", false, true
		case "multi":
			return "form", true, true
		case "ssv":
			return "spaceDelimited", false, true
		case "pipes":
			return "pipeDelimited", false, true
		}
	case "formData":
		switch cf {
		case "csv":
			return "form", false, true
		case "multi":
			return "form", true, true
		}
	case "path", "header":
		if cf == "csv" {
			return "simple", false, true
		}
	}
	return "", false, false
}

// collectionFormat returns the collectionFormat of p, "csv" when it has
// none, and "" when it is not a string.
func collectionFormat(p *Node) string {
	v := lookup(p, "collectionFormat")
	switch {
	case v == nil:
		return "csv"
	case v.Kind == KindString:
		return v.Text
	}
	return ""
}

// checkParam blocks each problem of the non-body parameter p in the location
// in, or of a response header when header is set, and reports whether p
// converts. An unknown key is blocked and left out; a file in a form, or a
// collectionFormat with no style in its place, stops the conversion of p.
func (c *conv2) checkParam(p *Node, in string, header bool) bool {
	for _, k := range p.Keys {
		known := paramMoved[k] || k == "collectionFormat" || isExtension(k)
		if header {
			known = known || k == "description"
		} else {
			known = known || paramKept[k]
		}
		if !known {
			c.block(CodeKeyword, p, k)
		}
	}
	ok := true
	typ, _ := stringAt(p, "type")
	if typ == "file" && in == "formData" {
		c.block(CodeBinary, p, "type")
		ok = false
	}
	if typ != "array" {
		return ok
	}
	if _, _, good := styleFor(in, collectionFormat(p)); !good {
		if lookup(p, "collectionFormat") != nil {
			c.block(CodeCollectionFormat, p, "collectionFormat")
		} else {
			c.blockAt(CodeCollectionFormat, p)
		}
		ok = false
	}
	for it := mapAt(p, "items"); it != nil; it = mapAt(it, "items") {
		if t, _ := stringAt(it, "type"); t != "array" {
			break
		}
		if collectionFormat(it) != "csv" {
			c.block(CodeCollectionFormat, it, "collectionFormat")
			ok = false
		}
	}
	return ok
}

// parameter converts a query, path or header parameter into out at key.
func (c *conv2) parameter(out *Node, key string, p *Node) {
	in, _ := stringAt(p, "in")
	switch in {
	case "query", "path", "header":
	default:
		c.blockIn(p)
		return
	}
	if !c.checkParam(p, in, false) {
		return
	}
	m := c.b.addMap(out, key, p.Line)
	c.paramFields(m, p, in, false)
	c.noteAt("parameter-schema", p)
}

// header converts a response header into out at name.
func (c *conv2) header(out *Node, name string, h *Node) {
	if h.Kind != KindMap {
		c.blockAt(CodeKeyword, h)
		return
	}
	if !c.checkParam(h, "header", true) {
		return
	}
	m := c.b.addMap(out, name, h.Line)
	c.paramFields(m, h, "header", true)
}

// paramFields fills m from a checked parameter or header p: the kept fields
// in source order, then style and explode for an array, then the schema.
func (c *conv2) paramFields(m, p *Node, in string, header bool) {
	for i, k := range p.Keys {
		if paramMoved[k] || k == "collectionFormat" {
			continue
		}
		if isExtension(k) || (header && k == "description") || (!header && paramKept[k]) {
			c.copy(m, k, p.Values[i])
		}
	}
	if typ, _ := stringAt(p, "type"); typ == "array" {
		style, explode, _ := styleFor(in, collectionFormat(p))
		c.b.addString(m, "style", style, 0)
		c.b.addBool(m, "explode", explode, 0)
	}
	c.paramSchema(m, "schema", p)
}

// paramSchema adds the schema made of the type keywords of p.
func (c *conv2) paramSchema(out *Node, key string, p *Node) {
	c.schema(out, key, p, isMoved, true)
}

// consumesOf returns the media types an operation consumes, and the place
// that declares them: the operation's consumes, else the document's.
func (c *conv2) consumesOf(op *Node) ([]string, *Node, string) {
	if v := lookup(op, "consumes"); v != nil {
		return mediaList(v), op, "consumes"
	}
	return c.consumes, c.root, "consumes"
}

// onlyMultipart reports whether mts holds multipart/form-data and nothing
// else.
func onlyMultipart(mts []string) bool {
	for _, mt := range mts {
		if !strings.EqualFold(mt, "multipart/form-data") {
			return false
		}
	}
	return len(mts) > 0
}

// requestBody converts the body parameter p into out at key, its content in
// the media types mts.
func (c *conv2) requestBody(out *Node, key string, p *Node, mts []string) {
	if p.Kind != KindMap {
		c.blockAt(CodeKeyword, p)
		return
	}
	for _, k := range p.Keys {
		if !bodyKeys[k] && !isExtension(k) {
			c.block(CodeKeyword, p, k)
		}
	}
	m := c.b.addMap(out, key, p.Line)
	if v := lookup(p, "description"); v != nil {
		c.copy(m, "description", v)
	}
	if v := lookup(p, "required"); v != nil {
		c.copy(m, "required", v)
	}
	c.content(m, mts, lookup(p, "schema"), nil, p)
	const bodyName = "x-salescompel-body-name"
	if name, ok := stringAt(p, "name"); ok {
		c.b.addString(m, bodyName, name, lineAt(p, "name"))
	}
	for i, k := range p.Keys {
		if isExtension(k) && k != bodyName {
			c.copy(m, k, p.Values[i])
		}
	}
}

// operationBody adds the request body of the operation op made from its body
// parameter, or from its form parameters.
func (c *conv2) operationBody(out, op *Node, bodies, forms []paramEntry) {
	switch {
	case len(bodies) == 0 && len(forms) == 0:
		return
	case len(bodies) > 1 || (len(bodies) == 1 && len(forms) > 0):
		c.blockAt(CodeKeyword, op)
		return
	case len(forms) > 0:
		c.formBody(out, op, forms)
		return
	}
	e := bodies[0]
	mts, _, _ := c.consumesOf(op)
	if e.ref == "" {
		c.noteAt("request-body", e.src)
	} else if equalLists(mts, c.consumes) {
		m := c.b.addMap(out, "requestBody", e.src.Line)
		c.b.addString(m, "$ref", "#/components/requestBodies/"+e.ref, lineAt(e.src, "$ref"))
		return
	} else {
		c.noteAt("request-body-inlined", e.src)
	}
	c.requestBody(out, "requestBody", e.def, mts)
}

func equalLists(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// formBody adds the application/x-www-form-urlencoded request body made of
// the form parameters forms, unless one of them, or the media types, is
// blocked.
func (c *conv2) formBody(out, op *Node, forms []paramEntry) {
	if mts, at, token := c.consumesOf(op); onlyMultipart(mts) {
		c.block(CodeBinary, at, token)
		return
	}
	ok := true
	names := make(map[string]bool)
	required := false
	for _, e := range forms {
		if !c.checkParam(e.def, "formData", false) {
			ok = false
		}
		switch {
		case e.name == "":
			c.blockAt(CodeKeyword, e.def)
			ok = false
		case names[e.name]:
			c.block(CodeKeyword, e.def, "name")
			ok = false
		}
		names[e.name] = true
		required = required || isTrue(lookup(e.def, "required"))
	}
	if !ok {
		return
	}
	rb := c.b.addMap(out, "requestBody", 0)
	if required {
		c.b.addBool(rb, "required", true, 0)
	}
	mt := c.b.addMap(c.b.addMap(rb, "content", 0), "application/x-www-form-urlencoded", 0)
	s := c.b.addMap(mt, "schema", 0)
	c.b.addString(s, "type", "object", 0)
	props := c.b.addMap(s, "properties", 0)
	var arrays []paramEntry
	for _, e := range forms {
		c.paramSchema(props, e.name, e.def)
		if t, _ := stringAt(e.def, "type"); t == "array" {
			arrays = append(arrays, e)
		}
	}
	if required {
		list := c.b.addArray(s, "required", 0)
		for _, e := range forms {
			if isTrue(lookup(e.def, "required")) {
				c.b.addString(list, "", e.name, lineAt(e.def, "name"))
			}
		}
	}
	if len(arrays) > 0 {
		enc := c.b.addMap(mt, "encoding", 0)
		for _, e := range arrays {
			em := c.b.addMap(enc, e.name, 0)
			_, explode, _ := styleFor("formData", collectionFormat(e.def))
			c.b.addString(em, "style", "form", 0)
			c.b.addBool(em, "explode", explode, 0)
		}
	}
	c.noteAt("form-body", op)
}
