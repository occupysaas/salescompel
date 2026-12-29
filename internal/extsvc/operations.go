package extsvc

import (
	"strings"

	"salescompel/internal/openapi"
)

// formMedia is the media type whose body properties are separate inputs
// (S9).
const formMedia = "application/x-www-form-urlencoded"

// paramEntry is one parameter of an operation before it is typed.
type paramEntry struct {
	name, in string
	def      *node
}

// sameParam reports whether two parameters are the same: equal place and
// name, a header name ignoring case.
func sameParam(e paramEntry, name, in string) bool {
	if e.in != in {
		return false
	}
	if in == "header" {
		return strings.EqualFold(e.name, name)
	}
	return e.name == name
}

// parameters returns the path, query and header inputs of an operation: the
// path item's parameters, each replaced in its place by the operation's
// parameter of the same name and place, then the operation's others.
func (b *builder) parameters(item, opNode *node, opName string) []Param {
	var list []paramEntry
	add := func(src *node, override bool) {
		if !isArray(src) {
			return
		}
		for _, p := range src.Items {
			p = b.follow(p)
			if p == nil {
				continue
			}
			name, ok := str(p, "name")
			in, _ := str(p, "in")
			if !ok || (in != "path" && in != "query" && in != "header") {
				continue
			}
			replaced := false
			for i := range list {
				if override && sameParam(list[i], name, in) {
					list[i] = paramEntry{name, in, p}
					replaced = true
					break
				}
			}
			if !replaced {
				list = append(list, paramEntry{name, in, p})
			}
		}
	}
	add(get(item, "parameters"), false)
	add(get(opNode, "parameters"), true)
	var out []Param
	for _, e := range list {
		flow := encodeName(e.name)
		schema := get(e.def, "schema")
		dt, ok := b.dataType(schema, b.typeName(opName, "IN", flow), 0)
		if !ok {
			continue
		}
		if !b.takeInput(flow, e.def) {
			continue
		}
		style, explode := paramStyle(e.def, e.in)
		out = append(out, Param{
			Name: e.name, FlowName: flow, In: e.in, Type: dt,
			Required: isTrue(e.def, "required"), Default: b.defaultOf(schema, dt, nil),
			Style: style, Explode: explode,
		})
	}
	return out
}

// takeInput records the flow name of an input of the operation being built
// and reports whether it is free; a name another input has, ignoring case,
// blocks n (input-name).
func (b *builder) takeInput(flow string, n *node) bool {
	lower := strings.ToLower(flow)
	if b.inputs[lower] {
		b.block(openapi.CodeInputName, n)
		return false
	}
	b.inputs[lower] = true
	return true
}

// paramStyle returns the style and explode of a parameter, or of a form
// property's encoding, def placed in in: OpenAPI 3's defaults, form with
// explode for query and form, simple without explode otherwise, where def
// names none.
func paramStyle(def *node, in string) (string, bool) {
	style, _ := str(def, "style")
	if style == "" {
		style = "simple"
		if in == "query" || in == "form" {
			style = "form"
		}
	}
	if v := get(def, "explode"); v != nil && v.Kind == openapi.KindBool {
		return style, v.Text == "true"
	}
	return style, style == "form"
}

// requestBody adds the request body of an operation: its media types, and
// the input body, or one input per property of a form body.
func (b *builder) requestBody(o *Operation, opNode *node) {
	rb := b.follow(get(opNode, "requestBody"))
	content := get(rb, "content")
	if !isMap(content) {
		return
	}
	var schema, encoding *node
	mapped := ""
	for i, mt := range content.Keys {
		m := b.mapMedia(mt)
		o.RequestMediaSource = append(o.RequestMediaSource, mt)
		o.RequestMedia = append(o.RequestMedia, m)
		if schema == nil {
			if s := get(content.Values[i], "schema"); s != nil {
				schema, mapped = s, m
				encoding = get(content.Values[i], "encoding")
			}
		}
	}
	if schema == nil {
		return
	}
	if mediaBase(mapped) == formMedia {
		b.formInputs(o, schema, encoding)
		return
	}
	dt, ok := b.dataType(schema, b.typeName(o.Name, "IN", "body"), 0)
	if !ok || !b.takeInput("body", rb) {
		return
	}
	o.Inputs = append(o.Inputs, Param{
		Name: "body", FlowName: "body", In: "body", Type: dt, Required: isTrue(rb, "required"),
	})
}

// formInputs adds one input per property of the form body schema, written
// as its entry of encoding says.
func (b *builder) formInputs(o *Operation, schema, encoding *node) {
	obj := b.follow(schema)
	props := get(obj, "properties")
	if !isMap(props) {
		return
	}
	required := stringSet(get(obj, "required"))
	encodings := entries(encoding)
	for i, key := range props.Keys {
		flow := encodeName(key)
		ps := props.Values[i]
		dt, ok := b.dataType(ps, b.typeName(o.Name, "IN", "body", flow), 0)
		if !ok {
			continue
		}
		if !b.takeInput(flow, ps) {
			continue
		}
		style, explode := paramStyle(encodings[key], "form")
		o.Inputs = append(o.Inputs, Param{
			Name: key, FlowName: flow, In: "form", Type: dt,
			Required: required[key], Default: b.defaultOf(ps, dt, nil),
			Style: style, Explode: explode,
		})
	}
}

// responses adds the outputs of an operation (S6): responseCode, then one
// output per declared status, range or default, typed from its first schema
// (String when it has none), or default String when none is declared; and
// the media types of the responses, each once.
func (b *builder) responses(o *Operation, opNode *node) {
	o.Outputs = []Output{{Name: "responseCode", Type: DataType{Kind: KindNumber}}}
	declared := false
	seen := make(map[string]bool)
	if resps := get(opNode, "responses"); isMap(resps) {
		for i, status := range resps.Keys {
			r := b.follow(resps.Values[i])
			if strings.HasPrefix(status, "x-") || r == nil {
				continue
			}
			declared = true
			out := Output{Name: status, Type: DataType{Kind: KindString}}
			var schema *node
			if content := get(r, "content"); isMap(content) {
				for j, mt := range content.Keys {
					if !seen[mt] {
						seen[mt] = true
						o.ResponseMediaSource = append(o.ResponseMediaSource, mt)
						o.ResponseMedia = append(o.ResponseMedia, b.mapMedia(mt))
					}
					if schema == nil {
						schema = get(content.Values[j], "schema")
					}
				}
			}
			if dt, ok := b.dataType(schema, b.typeName(o.Name, "OUT", status), 0); ok {
				out.Type = dt
			}
			o.Outputs = append(o.Outputs, out)
		}
	}
	if !declared {
		o.Outputs = append(o.Outputs, Output{Name: "default", Type: DataType{Kind: KindString}})
	}
}
