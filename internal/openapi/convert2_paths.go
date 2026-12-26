package openapi

import "strings"

// methods2 are the operations of a 2.0 path item.
var methods2 = map[string]bool{
	"get": true, "put": true, "post": true, "delete": true,
	"options": true, "head": true, "patch": true,
}

// operationKeys are the fields of a 2.0 operation that are copied as they
// are; parameters, responses, consumes, produces and schemes are converted.
var operationKeys = map[string]bool{
	"tags": true, "summary": true, "description": true, "externalDocs": true,
	"operationId": true, "deprecated": true, "security": true,
}

// paths converts the paths object.
func (c *conv2) paths(out, src *Node) {
	if src.Kind != KindMap {
		c.blockAt(CodeKeyword, src)
		return
	}
	m := c.b.addMap(out, "paths", src.Line)
	for i, k := range src.Keys {
		v := src.Values[i]
		switch {
		case strings.HasPrefix(k, "/"):
			c.pathItem(m, k, v)
		case isExtension(k):
			c.copy(m, k, v)
		default:
			c.block(CodeKeyword, src, k)
		}
	}
}

// pathItem converts one path item. Its query, path and header parameters stay
// on the path; its body and form parameters are merged into each operation.
// A path item given by reference is blocked and left out.
func (c *conv2) pathItem(out *Node, key string, item *Node) {
	if item.Kind != KindMap {
		c.blockAt(CodeKeyword, item)
		return
	}
	if lookup(item, "$ref") != nil {
		c.block(CodeRefTarget, item, "$ref")
		return
	}
	var shared, moved []paramEntry
	if list := lookup(item, "parameters"); list != nil {
		for _, e := range c.entries(list) {
			if e.in == "body" || e.in == "formData" {
				moved = append(moved, e)
			} else {
				shared = append(shared, e)
			}
		}
	}
	m := c.b.addMap(out, key, item.Line)
	for i, k := range item.Keys {
		v := item.Values[i]
		switch {
		case k == "parameters":
			c.paramList(m, v, shared)
		case methods2[k]:
			c.operation(m, k, v, moved)
		case isExtension(k):
			c.copy(m, k, v)
		default:
			c.block(CodeKeyword, item, k)
		}
	}
}

// paramList adds "parameters" to out from the query, path and header
// parameters list, when any of them converts; src is the source list.
func (c *conv2) paramList(out, src *Node, list []paramEntry) {
	if len(list) == 0 {
		return
	}
	arr := c.b.addArray(out, "parameters", src.Line)
	for _, e := range list {
		if e.ref == "" {
			c.parameter(arr, "", e.def)
			continue
		}
		r := c.b.addMap(arr, "", e.src.Line)
		c.b.addString(r, "$ref", "#/components/parameters/"+e.ref, lineAt(e.src, "$ref"))
	}
	if len(arr.Items) == 0 {
		c.b.dropLast(out)
	}
}

// operation converts the operation op into out at method. inherited are the
// body and form parameters of its path item; the operation's own body
// replaces the path's, and its own form parameter replaces the path's of the
// same name. The request body goes where the parameters were, else before
// the responses, else last.
func (c *conv2) operation(out *Node, method string, op *Node, inherited []paramEntry) {
	if op.Kind != KindMap {
		c.blockAt(CodeKeyword, op)
		return
	}
	var own []paramEntry
	if list := lookup(op, "parameters"); list != nil {
		own = c.entries(list)
	}
	ownBody, ownForm := false, make(map[string]bool)
	for _, e := range own {
		switch e.in {
		case "body":
			ownBody = true
		case "formData":
			ownForm[e.name] = true
		}
	}
	var shared, bodies, forms []paramEntry
	for _, e := range inherited {
		switch {
		case e.in == "body" && !ownBody:
			bodies = append(bodies, e)
		case e.in == "formData" && !ownForm[e.name]:
			forms = append(forms, e)
		}
	}
	for _, e := range own {
		switch e.in {
		case "body":
			bodies = append(bodies, e)
		case "formData":
			forms = append(forms, e)
		default:
			shared = append(shared, e)
		}
	}
	m := c.b.addMap(out, method, op.Line)
	placed := false
	body := func() {
		if !placed {
			placed = true
			c.operationBody(m, op, bodies, forms)
		}
	}
	for i, k := range op.Keys {
		v := op.Values[i]
		switch {
		case k == "parameters":
			c.paramList(m, v, shared)
			body()
		case k == "responses":
			body()
			c.responses(m, v, op)
		case k == "consumes" || k == "produces":
		case k == "schemes":
			c.note("operation-schemes", op, k)
		case operationKeys[k] || isExtension(k):
			c.copy(m, k, v)
		default:
			c.block(CodeKeyword, op, k)
		}
	}
	body()
}
