package openapi

import "strings"

// pass is the common pass over a converted 3.2 tree, whatever the source's
// version. It reports through its recorder, whose pointers are places of the
// converted tree (Document true), and marks in drop each place it refuses, so
// the canonical document leaves it out. It changes nothing in the tree and
// makes no node, so it needs no node budget; it recurses as deep as the tree
// goes and no deeper, and it never walks into a place it refused.
type pass struct {
	recorder
	res resolver
	// mapped holds each media type (by mediaKey) that the service binding
	// maps to a supported target, in every entry that names it.
	mapped map[string]bool
	drop   map[*Node]bool
}

// commonPass checks tree, the output of a converter, under the service
// binding. warnings are the converter's final warnings, which come first and
// count toward the cap.
//
// Header parameters named Accept, Content-Type or Authorization, in any case,
// are left out with a "reserved-header" warning at the parameter; so is a
// reference to such a component, with no second warning. The blockers, each
// once with its code and place: composition, discriminator and not at the
// keyword; callbacks at an operation's "callbacks" and at each entry of
// components/callbacks; binary at a "format: binary" and at an
// application/octet-stream content entry, which no binding lifts; any-type
// at a schema with no type (CodeAnyType); keyword at a type that is no
// known type name (knownType); cookie-parameter at the parameter;
// get-body at a GET operation's requestBody; media-type at a request or
// response content entry that is neither supported nor mapped.
func commonPass(tree *Node, binding map[string]string, warnings []Note) *pass {
	p := &pass{
		recorder: newRecorder(),
		res:      resolver{root: tree, keys: make(map[*Node]map[string]int)},
		mapped:   make(map[string]bool),
		drop:     make(map[*Node]bool),
	}
	p.document = true
	p.adoptWarnings(warnings)
	for from, to := range binding {
		k, good := mediaKey(from), boundTargets[mediaKey(to)]
		if prev, seen := p.mapped[k]; seen {
			good = good && prev
		}
		p.mapped[k] = good
	}
	p.paths(lookup(tree, "paths"))
	p.components(lookup(tree, "components"))
	return p
}

// refuse records the blocker code at n and leaves n out of the document.
func (p *pass) refuse(code Code, n *Node) {
	p.blockAt(code, n)
	p.drop[n] = true
}

// paths checks each path item. Extensions are not looked into.
func (p *pass) paths(paths *Node) {
	if paths == nil || paths.Kind != KindMap {
		return
	}
	for i, k := range paths.Keys {
		if strings.HasPrefix(k, "/") {
			p.pathItem(paths.Values[i])
		}
	}
}

// pathItem checks the parameters and operations of a path item. A path item
// given by reference is checked where its target is.
func (p *pass) pathItem(item *Node) {
	if item.Kind != KindMap || lookup(item, "$ref") != nil {
		return
	}
	for i, k := range item.Keys {
		v := item.Values[i]
		switch {
		case k == "parameters":
			p.parameterList(v)
		case methods3[k]:
			p.operation(k, v)
		}
	}
}

// operation checks the operation op of the method.
func (p *pass) operation(method string, op *Node) {
	if op.Kind != KindMap {
		return
	}
	for i, k := range op.Keys {
		v := op.Values[i]
		switch k {
		case "parameters":
			p.parameterList(v)
		case "requestBody":
			if method == "get" {
				p.refuse(CodeGetBody, v)
			} else {
				p.requestBody(v)
			}
		case "responses":
			p.responses(v)
		case "callbacks":
			p.refuse(CodeCallback, v)
		}
	}
}

// parameterList checks each parameter of a list.
func (p *pass) parameterList(list *Node) {
	if list.Kind != KindArray {
		return
	}
	for _, item := range list.Items {
		p.parameter(item)
	}
}

// parameter checks one parameter. A reference is left out when its target is
// a parameter this pass leaves out; the target reports it.
func (p *pass) parameter(param *Node) {
	if param.Kind != KindMap {
		return
	}
	if ref, ok := stringAt(param, "$ref"); ok {
		if target, code := p.res.resolve(ref); code == "" && target != nil && target != param && refusedParameter(target) {
			p.drop[param] = true
		}
		return
	}
	in, _ := stringAt(param, "in")
	name, _ := stringAt(param, "name")
	switch {
	case in == "header" && reservedHeader(name):
		p.warnAt("reserved-header", param)
		p.drop[param] = true
		return
	case in == "cookie":
		p.refuse(CodeCookieParameter, param)
		return
	}
	if s := lookup(param, "schema"); s != nil {
		p.schema(s, true)
	}
}

// reservedHeader reports whether name is a header the callout sets itself.
func reservedHeader(name string) bool {
	return strings.EqualFold(name, "Accept") || strings.EqualFold(name, "Content-Type") ||
		strings.EqualFold(name, "Authorization")
}

// refusedParameter reports whether the parameter n is one the pass leaves
// out: a cookie or a reserved header.
func refusedParameter(n *Node) bool {
	in, _ := stringAt(n, "in")
	name, _ := stringAt(n, "name")
	return in == "cookie" || (in == "header" && reservedHeader(name))
}

// requestBody checks a request body's content. One given by reference is
// checked where its target is.
func (p *pass) requestBody(rb *Node) {
	if rb.Kind != KindMap || lookup(rb, "$ref") != nil {
		return
	}
	if c := lookup(rb, "content"); c != nil {
		p.content(c, true)
	}
}

// responses checks each response of an operation.
func (p *pass) responses(rs *Node) {
	if rs.Kind != KindMap {
		return
	}
	for i, k := range rs.Keys {
		if !isExtension(k) {
			p.response(rs.Values[i])
		}
	}
}

// response checks a response's headers and content. One given by reference
// is checked where its target is.
func (p *pass) response(r *Node) {
	if r.Kind != KindMap || lookup(r, "$ref") != nil {
		return
	}
	if hs := lookup(r, "headers"); hs != nil && hs.Kind == KindMap {
		for _, h := range hs.Values {
			p.header(h)
		}
	}
	if c := lookup(r, "content"); c != nil {
		p.content(c, true)
	}
}

// header checks the schemas of a header. Its content is not a body, so its
// media types are not checked.
func (p *pass) header(h *Node) {
	if h.Kind != KindMap || lookup(h, "$ref") != nil {
		return
	}
	if s := lookup(h, "schema"); s != nil {
		p.schema(s, true)
	}
	if c := lookup(h, "content"); c != nil {
		p.content(c, false)
	}
}

// content checks each media type of a content map and its schema. With body
// set it is a request or response body: application/octet-stream is refused
// as binary, and a media type neither supported nor mapped as media-type.
func (p *pass) content(c *Node, body bool) {
	if c.Kind != KindMap {
		return
	}
	for i, mt := range c.Keys {
		v := c.Values[i]
		if body {
			k := mediaKey(mt)
			if k == "application/octet-stream" {
				p.refuse(CodeBinary, v)
				continue
			}
			if !supportedMedia(k) && !p.mapped[k] {
				p.refuse(CodeMediaType, v)
				continue
			}
		}
		if s := lookup(v, "schema"); s != nil {
			p.schema(s, true)
		}
	}
}

// components checks the named objects of the components map.
func (p *pass) components(comp *Node) {
	if comp == nil || comp.Kind != KindMap {
		return
	}
	for i, k := range comp.Keys {
		v := comp.Values[i]
		if k == "callbacks" {
			if v.Kind != KindMap {
				p.refuse(CodeCallback, v)
				continue
			}
			for _, cb := range v.Values {
				p.refuse(CodeCallback, cb)
			}
			continue
		}
		if v.Kind != KindMap {
			continue
		}
		for _, item := range v.Values {
			switch k {
			case "schemas":
				p.schema(item, true)
			case "parameters":
				p.parameter(item)
			case "requestBodies":
				p.requestBody(item)
			case "responses":
				p.response(item)
			case "headers":
				p.header(item)
			}
		}
	}
}
