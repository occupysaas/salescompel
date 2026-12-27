package openapi

import "strings"

// The walk of the paths, operations, parameters, bodies and responses of a
// 3.0 or native 3.2 document. Each object keeps the keys of its 3.0
// vocabulary; any other key but an extension is a CodeKeyword blocker.

// methods3 are the operations of a 3.0 path item.
var methods3 = map[string]bool{
	"get": true, "put": true, "post": true, "delete": true,
	"options": true, "head": true, "patch": true, "trace": true,
}

// operationCopied are the fields of an operation copied as they are;
// callbacks are left for the common pass to refuse.
var operationCopied = map[string]bool{
	"tags": true, "summary": true, "description": true, "externalDocs": true,
	"operationId": true, "deprecated": true, "security": true, "callbacks": true,
}

// parameterCopied are the fields of a parameter copied as they are.
var parameterCopied = map[string]bool{
	"name": true, "description": true, "required": true, "deprecated": true,
	"allowEmptyValue": true, "style": true, "explode": true, "allowReserved": true,
	"example": true, "examples": true,
}

// headerCopied are the fields of a header copied as they are.
var headerCopied = map[string]bool{
	"description": true, "required": true, "deprecated": true,
	"allowEmptyValue": true, "style": true, "explode": true, "allowReserved": true,
	"example": true, "examples": true,
}

// parameterIn are the 3.0 parameter locations.
var parameterIn = map[string]bool{"query": true, "header": true, "path": true, "cookie": true}

// paths walks the paths object.
func (c *conv3) paths(out, src *Node) {
	if src.Kind != KindMap {
		c.blockAt(CodeKeyword, src)
		return
	}
	m := c.b.addMap(out, "paths", src.Line)
	for i, k := range src.Keys {
		v := src.Values[i]
		if strings.HasPrefix(k, "/") {
			c.pathItem(m, k, v)
		} else {
			c.other(m, src, k, v)
		}
	}
}

// pathItem walks one path item. A path item given by reference is copied as
// it is. Servers on a path item are blocked.
func (c *conv3) pathItem(out *Node, key string, item *Node) {
	if item.Kind != KindMap {
		c.blockAt(CodeKeyword, item)
		return
	}
	if lookup(item, "$ref") != nil {
		if c.walkedRef(item, refPathItem) {
			c.copy(out, key, item)
		}
		return
	}
	m := c.b.addMap(out, key, item.Line)
	for i, k := range item.Keys {
		v := item.Values[i]
		switch {
		case k == "summary" || k == "description":
			c.copy(m, k, v)
		case k == "parameters":
			c.parameterList(m, v)
		case k == "servers":
			c.block(CodeOperationServers, item, k)
		case methods3[k]:
			c.operation(m, k, v)
		default:
			c.other(m, item, k, v)
		}
	}
}

// operation walks the operation op into out at method. Servers on an
// operation are blocked.
func (c *conv3) operation(out *Node, method string, op *Node) {
	if op.Kind != KindMap {
		c.blockAt(CodeKeyword, op)
		return
	}
	m := c.b.addMap(out, method, op.Line)
	for i, k := range op.Keys {
		v := op.Values[i]
		switch {
		case operationCopied[k]:
			c.copy(m, k, v)
		case k == "parameters":
			c.parameterList(m, v)
		case k == "requestBody":
			c.requestBody(m, k, v)
		case k == "responses":
			c.responses(m, v)
		case k == "servers":
			c.block(CodeOperationServers, op, k)
		default:
			c.other(m, op, k, v)
		}
	}
}

// parameterList walks a parameters list into out.
func (c *conv3) parameterList(out, src *Node) {
	if src.Kind != KindArray {
		c.blockAt(CodeKeyword, src)
		return
	}
	arr := c.b.addArray(out, "parameters", src.Line)
	for _, p := range src.Items {
		c.parameter(arr, "", p)
	}
}

// parameter walks one parameter into out at key. A parameter given by
// content is blocked there, and its content left out; an unknown location
// (3.2's "querystring" among them) is blocked at "in".
func (c *conv3) parameter(out *Node, key string, p *Node) {
	if p.Kind != KindMap {
		c.blockAt(CodeKeyword, p)
		return
	}
	if c.reference(out, key, p, refParameter) {
		return
	}
	m := c.b.addMap(out, key, p.Line)
	for i, k := range p.Keys {
		v := p.Values[i]
		switch {
		case parameterCopied[k]:
			c.copy(m, k, v)
		case k == "in":
			if v.Kind == KindString && parameterIn[v.Text] {
				c.copy(m, k, v)
			} else {
				c.block(CodeKeyword, p, k)
			}
		case k == "schema":
			c.schema(m, k, v)
		case k == "content":
			c.block(CodeParameterContent, p, k)
		default:
			c.other(m, p, k, v)
		}
	}
}

// reference adds src to out at key when it holds "$ref", and reports whether
// it did; src is a parameter, request body, response or header, as kind
// says, and a reference to anything else is blocked. In 3.0 only
// the reference is kept, and its siblings are noted. In 3.2 a reference may
// carry a summary and a description; any other sibling is blocked.
func (c *conv3) reference(out *Node, key string, src *Node, kind refKind) bool {
	if lookup(src, "$ref") == nil {
		return false
	}
	m := c.b.addMap(out, key, src.Line)
	for i, k := range src.Keys {
		v := src.Values[i]
		switch {
		case k == "$ref":
			if c.walkedRef(src, kind) {
				c.copy(m, k, v)
			}
		case !c.is32:
			c.noteAt("ref-siblings", src)
		case k == "summary" || k == "description":
			c.copy(m, k, v)
		default:
			c.block(CodeKeyword, src, k)
		}
	}
	return true
}

// requestBody walks a request body into out at key.
func (c *conv3) requestBody(out *Node, key string, rb *Node) {
	if rb.Kind != KindMap {
		c.blockAt(CodeKeyword, rb)
		return
	}
	if c.reference(out, key, rb, refRequestBody) {
		return
	}
	m := c.b.addMap(out, key, rb.Line)
	for i, k := range rb.Keys {
		v := rb.Values[i]
		switch k {
		case "description", "required":
			c.copy(m, k, v)
		case "content":
			c.content(m, v)
		default:
			c.other(m, rb, k, v)
		}
	}
}

// content walks a content map into out.
func (c *conv3) content(out, src *Node) {
	if src.Kind != KindMap {
		c.blockAt(CodeKeyword, src)
		return
	}
	m := c.b.addMap(out, "content", src.Line)
	for i, name := range src.Keys {
		c.mediaType(m, name, src.Values[i])
	}
}

// mediaType walks one media type into out at key.
func (c *conv3) mediaType(out *Node, key string, src *Node) {
	if src.Kind != KindMap {
		c.blockAt(CodeKeyword, src)
		return
	}
	m := c.b.addMap(out, key, src.Line)
	for i, k := range src.Keys {
		v := src.Values[i]
		switch k {
		case "example", "examples", "encoding":
			c.copy(m, k, v)
		case "schema":
			c.schema(m, k, v)
		default:
			c.other(m, src, k, v)
		}
	}
}

// responses walks the responses of an operation into out.
func (c *conv3) responses(out, src *Node) {
	if src.Kind != KindMap {
		c.blockAt(CodeKeyword, src)
		return
	}
	m := c.b.addMap(out, "responses", src.Line)
	for i, k := range src.Keys {
		v := src.Values[i]
		if isExtension(k) {
			c.copy(m, k, v)
		} else {
			c.response(m, k, v)
		}
	}
}

// response walks one response into out at key.
func (c *conv3) response(out *Node, key string, r *Node) {
	if r.Kind != KindMap {
		c.blockAt(CodeKeyword, r)
		return
	}
	if c.reference(out, key, r, refResponse) {
		return
	}
	m := c.b.addMap(out, key, r.Line)
	for i, k := range r.Keys {
		v := r.Values[i]
		switch k {
		case "description", "links":
			c.copy(m, k, v)
		case "headers":
			c.named(m, k, v)
		case "content":
			c.content(m, v)
		default:
			c.other(m, r, k, v)
		}
	}
}

// header walks one header into out at key.
func (c *conv3) header(out *Node, key string, h *Node) {
	if h.Kind != KindMap {
		c.blockAt(CodeKeyword, h)
		return
	}
	if c.reference(out, key, h, refHeader) {
		return
	}
	m := c.b.addMap(out, key, h.Line)
	for i, k := range h.Keys {
		v := h.Values[i]
		switch {
		case headerCopied[k]:
			c.copy(m, k, v)
		case k == "schema":
			c.schema(m, k, v)
		case k == "content":
			c.content(m, v)
		default:
			c.other(m, h, k, v)
		}
	}
}
