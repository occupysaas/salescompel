package openapi

import "strings"

// boundOf names the bound of each 2.0 boolean exclusive keyword, and
// exclusiveOf the other way round.
var (
	boundOf     = map[string]string{"exclusiveMaximum": "maximum", "exclusiveMinimum": "minimum"}
	exclusiveOf = map[string]string{"maximum": "exclusiveMaximum", "minimum": "exclusiveMinimum"}
)

// schema adds the 3.2 form of the 2.0 schema src to out at key. keep, when
// set, picks the keys of src that belong to the schema (a parameter's type
// keywords). params marks a parameter's schema, whose nested items may carry a
// collectionFormat that is left out.
//
// Boolean exclusive bounds become numbers, x-nullable a null member of the
// type (and of an enum), type file a binary string and a string
// discriminator a map; the schema-valued keywords are converted the same way;
// everything else is copied.
func (c *conv2) schema(out *Node, key string, src *Node, keep func(string) bool, params bool) {
	if src.Kind != KindMap {
		c.copy(out, key, src)
		return
	}
	has := func(k string) *Node {
		if keep != nil && !keep(k) {
			return nil
		}
		return lookup(src, k)
	}
	typeText := ""
	if t := has("type"); t != nil && t.Kind == KindString {
		typeText = t.Text
	}
	nullable := false
	if isTrue(has("x-nullable")) {
		if typeText != "" {
			nullable = true
			c.note("nullable", src, "x-nullable")
		} else {
			c.note("nullable-no-type", src, "x-nullable")
		}
	}
	m := c.b.addMap(out, key, src.Line)
	for i, k := range src.Keys {
		if keep != nil && !keep(k) {
			continue
		}
		v := src.Values[i]
		switch k {
		case "$ref":
			c.schemaRef(m, src, v)
		case "type":
			c.schemaType(m, v, typeText, nullable)
		case "format":
			if typeText != "file" {
				c.copy(m, k, v)
			}
		case "x-nullable":
		case "enum":
			if nullable && v.Kind == KindArray {
				c.nullableEnum(m, v)
			} else {
				c.copy(m, k, v)
			}
		case "maximum", "minimum":
			if !isTrue(has(exclusiveOf[k])) {
				c.copy(m, k, v)
			}
		case "exclusiveMaximum", "exclusiveMinimum":
			if v.Kind != KindBool {
				c.copy(m, k, v)
				break
			}
			c.note("exclusive-bound", src, k)
			if bound := has(boundOf[k]); isTrue(v) && bound != nil {
				c.copy(m, k, bound)
			}
		case "discriminator":
			if v.Kind == KindString {
				d := c.b.addMap(m, k, v.Line)
				c.b.addString(d, "propertyName", v.Text, v.Line)
			} else {
				c.copy(m, k, v)
			}
		case "properties":
			if v.Kind != KindMap {
				c.copy(m, k, v)
				break
			}
			pm := c.b.addMap(m, k, v.Line)
			for j, name := range v.Keys {
				c.schema(pm, name, v.Values[j], nil, false)
			}
		case "items":
			switch v.Kind {
			case KindMap:
				var itemsKeep func(string) bool
				if params {
					itemsKeep = func(k string) bool { return k != "collectionFormat" }
				}
				c.schema(m, k, v, itemsKeep, params)
			case KindArray:
				c.schemaList(m, k, v)
			default:
				c.copy(m, k, v)
			}
		case "additionalProperties", "not":
			c.schema(m, k, v, nil, false)
		case "allOf", "anyOf", "oneOf":
			if v.Kind == KindArray {
				c.schemaList(m, k, v)
			} else {
				c.copy(m, k, v)
			}
		default:
			c.copy(m, k, v)
		}
	}
}

// schemaList converts an array of schemas.
func (c *conv2) schemaList(m *Node, key string, v *Node) {
	arr := c.b.addArray(m, key, v.Line)
	for _, item := range v.Items {
		c.schema(arr, "", item, nil, false)
	}
}

// schemaType adds the type of a schema: type file becomes a string of format
// binary, and a nullable type an array of the type and "null".
func (c *conv2) schemaType(m, v *Node, typeText string, nullable bool) {
	name := typeText
	if name == "file" {
		name = "string"
	}
	switch {
	case nullable:
		arr := c.b.addArray(m, "type", v.Line)
		c.b.addString(arr, "", name, v.Line)
		c.b.addString(arr, "", "null", 0)
	case typeText == "file":
		c.b.addString(m, "type", name, v.Line)
	default:
		c.copy(m, "type", v)
	}
	if typeText == "file" {
		c.b.addString(m, "format", "binary", 0)
	}
}

// nullableEnum copies an enum and adds null when it does not hold one.
func (c *conv2) nullableEnum(m, v *Node) {
	arr := c.b.addArray(m, "enum", v.Line)
	hasNull := false
	for _, item := range v.Items {
		c.copy(arr, "", item)
		hasNull = hasNull || item.Kind == KindNull
	}
	if !hasNull {
		c.b.add(arr, "", KindNull, "", 0)
	}
}

// schemaRef adds the reference of a schema: only a definition, or a part of
// one, may be referred to from a schema.
func (c *conv2) schemaRef(m, src, v *Node) {
	if v.Kind != KindString {
		c.copy(m, "$ref", v)
		return
	}
	p := c.place(v.Text)
	if p.section != "definitions" || p.depth < 1 {
		c.block(CodeRefTarget, src, "$ref")
		return
	}
	c.b.addString(m, "$ref", "#/components/schemas/"+p.rest, v.Line)
}

// refPlace is where a reference points in a 2.0 document: the top-level
// section, how far below it, the target, and the reference's text after
// "#/<section>/".
type refPlace struct {
	section string
	depth   int
	target  *Node
	rest    string
}

// place finds the target of a local reference. A reference that names its
// section in any other way than "#/<section>/" has no place.
func (c *conv2) place(ref string) refPlace {
	target, code := c.res.resolve(ref)
	if code != "" || target == nil || target == c.root {
		return refPlace{}
	}
	n, depth := target, 0
	for n.parent != nil && n.parent != c.root {
		n, depth = n.parent, depth+1
	}
	if n.parent == nil {
		return refPlace{}
	}
	rest, ok := strings.CutPrefix(ref, "#/"+n.token+"/")
	if depth > 0 && !ok {
		return refPlace{}
	}
	return refPlace{section: n.token, depth: depth, target: target, rest: rest}
}

// anyRef rewrites a reference copied anywhere: to a definition or a part of
// one, a whole response, or a whole body, query, path or header parameter.
// Any other reference is blocked and left out.
func (c *conv2) anyRef(owner *Node, ref string) (string, bool) {
	p := c.place(ref)
	switch {
	case p.section == "definitions" && p.depth >= 1:
		return "#/components/schemas/" + p.rest, true
	case p.section == "responses" && p.depth == 1:
		return "#/components/responses/" + p.rest, true
	case p.section == "parameters" && p.depth == 1:
		switch in, _ := stringAt(p.target, "in"); in {
		case "body":
			return "#/components/requestBodies/" + p.rest, true
		case "query", "path", "header":
			return "#/components/parameters/" + p.rest, true
		}
	}
	c.block(CodeRefTarget, owner, "$ref")
	return "", false
}

// maxRefHops bounds how many references defaultMedia follows.
const maxRefHops = 64

// defaultMedia returns S9's media type for a schema: application/json for an
// object or array (a type of object or array, or properties or items), after
// following references, else text/plain.
func (c *conv2) defaultMedia(schema *Node) string {
	n := schema
	for hops := 0; n != nil && n.Kind == KindMap && hops <= maxRefHops; hops++ {
		if ref, ok := stringAt(n, "$ref"); ok {
			target, code := c.res.resolve(ref)
			if code != "" {
				break
			}
			n = target
			continue
		}
		if t, _ := stringAt(n, "type"); t == "object" || t == "array" {
			return "application/json"
		}
		if lookup(n, "properties") != nil || lookup(n, "items") != nil {
			return "application/json"
		}
		break
	}
	return "text/plain"
}

// mediaList returns the strings of a consumes or produces list, each once.
func mediaList(v *Node) []string {
	if v == nil || v.Kind != KindArray {
		return nil
	}
	var out []string
	seen := make(map[string]bool)
	for _, item := range v.Items {
		if item.Kind == KindString && !seen[item.Text] {
			seen[item.Text] = true
			out = append(out, item.Text)
		}
	}
	return out
}

// content adds "content" to m: one entry per media type of mts, or S9's
// default for schema when mts is empty (noted at owner), each with the
// converted schema and the example of examples for that media type.
func (c *conv2) content(m *Node, mts []string, schema, examples, owner *Node) {
	if len(mts) == 0 {
		mts = []string{c.defaultMedia(schema)}
		c.noteAt("media-type-default", owner)
	}
	cm := c.b.addMap(m, "content", 0)
	for _, mt := range mts {
		e := c.b.addMap(cm, mt, 0)
		if schema != nil {
			c.schema(e, "schema", schema, nil, false)
		}
		if ex := lookup(examples, mt); ex != nil {
			c.copy(e, "example", ex)
		}
	}
}

// responses converts the responses of the operation op.
func (c *conv2) responses(out, src, op *Node) {
	if src.Kind != KindMap {
		c.blockAt(CodeKeyword, src)
		return
	}
	mts := c.produces
	if v := lookup(op, "produces"); v != nil {
		mts = mediaList(v)
	}
	m := c.b.addMap(out, "responses", src.Line)
	for i, k := range src.Keys {
		if isExtension(k) {
			c.copy(m, k, src.Values[i])
		} else {
			c.response(m, k, src.Values[i], mts)
		}
	}
}

// responseKeys are the fields of a 2.0 response besides extensions.
var responseKeys = map[string]bool{"description": true, "schema": true, "headers": true, "examples": true}

// response converts one response, its content in the media types mts.
func (c *conv2) response(out *Node, key string, r *Node, mts []string) {
	if r.Kind != KindMap {
		c.blockAt(CodeKeyword, r)
		return
	}
	if ref, ok := stringAt(r, "$ref"); ok {
		p := c.place(ref)
		if p.section != "responses" || p.depth != 1 {
			c.block(CodeRefTarget, r, "$ref")
			return
		}
		m := c.b.addMap(out, key, r.Line)
		c.b.addString(m, "$ref", "#/components/responses/"+p.rest, lineAt(r, "$ref"))
		return
	}
	for _, k := range r.Keys {
		if !responseKeys[k] && !isExtension(k) {
			c.block(CodeKeyword, r, k)
		}
	}
	m := c.b.addMap(out, key, r.Line)
	if v := lookup(r, "description"); v != nil {
		c.copy(m, "description", v)
	}
	if hs := lookup(r, "headers"); hs != nil {
		if hs.Kind != KindMap {
			c.blockAt(CodeKeyword, hs)
		} else if len(hs.Keys) > 0 {
			hm := c.b.addMap(m, "headers", hs.Line)
			for i, name := range hs.Keys {
				c.header(hm, name, hs.Values[i])
			}
		}
	}
	if schema := lookup(r, "schema"); schema != nil {
		c.content(m, mts, schema, lookup(r, "examples"), r)
		c.noteAt("response-content", r)
	}
	for i, k := range r.Keys {
		if isExtension(k) {
			c.copy(m, k, r.Values[i])
		}
	}
}
