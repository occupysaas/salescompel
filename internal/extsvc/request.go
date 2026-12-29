package extsvc

import (
	"fmt"
	"net/http"
	"strings"

	"salescompel/internal/calloutpath"
)

// The fault codes of an External Service request and response (D105-04).
const (
	CodeInvalidParameter = "CALLOUT_INVALID_PARAMETER"
	CodeUnexpectedStatus = "CALLOUT_UNEXPECTED_STATUS"
	CodeInvalidResponse  = "CALLOUT_INVALID_RESPONSE"
	CodeFailed           = "CALLOUT_FAILED"
)

// Request is a callout built from an operation (spec "Running an action" 5).
// Path follows callout:<NamedCredential>: the server's path, the operation's
// path and the query, starting with "/" (or "?" when both paths are empty);
// calloutpath.CheckRest accepts it. Header holds the header parameters and
// Accept, and Content-Type when there is a body. A GET has no body.
type Request struct {
	Method, Path string
	Header       http.Header
	Body         []byte
}

// ParamError is an input that can't be sent: a path parameter that is
// missing, empty or that would leave its segment once encoded, a header
// parameter whose name or value Plan 104's header rules refuse, or a value
// whose shape doesn't fit the input's type. Name is the input's flow name;
// the error never holds the value. Its fault code is CodeInvalidParameter.
type ParamError struct{ Name string }

func (e *ParamError) Error() string {
	return fmt.Sprintf("The input %s can't be sent: its value is missing or isn't allowed in its place.", e.Name)
}

// Code returns CodeInvalidParameter.
func (e *ParamError) Code() string { return CodeInvalidParameter }

// CallError is any other fault of a request or a response, with its code.
// Message names the operation, a status or a property path of the model,
// never a value, header or body.
type CallError struct{ Code, Message string }

func (e *CallError) Error() string { return e.Message }

// BuildRequest builds the request of operation op of m from the inputs in,
// keyed by each input's flow name (Param.FlowName).
//
// The input form is the wire form of flow values (D105-01): nil, a string
// (also for a Date or DateTime, as the flow wire writes it), a bool, a number
// as json.Number or *big.Rat, a list as []any, and an object as a
// map[string]any keyed by wire name (Field.Name), the map field's members
// merged in as further keys, or as any json.Marshaler that writes a JSON
// object, such as the flow value package's Object. MapResponse returns
// objects in the same form, so the flow converts both ways with its
// FromWire and Wire.
//
// An input left out or nil is not sent; no default is applied (S10 names the
// default of an Apex-defined field, not a request rule). A path parameter is
// always needed. Query parameters follow their style and explode (form,
// spaceDelimited, pipeDelimited, deepObject); path and header parameters
// the simple style (label and matrix for a path too).
//
// Content-Type is set from the operation's request media type, which comes
// from the model, not from a value; headerValueOK does not check it.
func BuildRequest(m *Model, op *Operation, in map[string]any) (Request, error) {
	if m == nil || op == nil {
		return Request{}, &CallError{CodeFailed, "The operation can't be called."}
	}
	path, err := buildPath(m, op, in)
	if err != nil {
		return Request{}, err
	}
	query, err := buildQuery(m, op, in)
	if err != nil {
		return Request{}, err
	}
	rest := m.Server + path
	if query != "" {
		rest += "?" + query
	}
	if !calloutpath.CheckRest(rest) {
		return Request{}, pathError(op)
	}
	header, err := buildHeader(m, op, in)
	if err != nil {
		return Request{}, err
	}
	req := Request{Method: op.Method, Path: rest, Header: header}
	if op.Method != http.MethodGet {
		body, contentType, err := buildBody(m, op, in)
		if err != nil {
			return Request{}, err
		}
		if body != nil {
			req.Body = body
			header.Set("Content-Type", contentType)
		}
	}
	return req, nil
}

// pathError is the fault of an operation whose own URL path can't be used.
func pathError(op *Operation) error {
	return &CallError{CodeFailed, fmt.Sprintf("The URL path of the operation %s can't be used.", op.Name)}
}

// buildPath returns the operation's path with each {name} replaced by its
// encoded value. Each segment must pass calloutpath.CheckRest on its own, so
// a value can't add a segment, a . or .. segment, or an encoded /, @ or %.
func buildPath(m *Model, op *Operation, in map[string]any) (string, error) {
	segs := strings.Split(op.Path, "/")
	for i, seg := range segs {
		out, first, err := fillSegment(m, op, seg, in)
		if err != nil {
			return "", err
		}
		if !calloutpath.CheckRest("/" + out) {
			if first != "" {
				return "", &ParamError{first}
			}
			return "", pathError(op)
		}
		segs[i] = out
	}
	return strings.Join(segs, "/"), nil
}

// fillSegment replaces each {name} of seg and returns the result and the
// flow name of the segment's first parameter ("" for none).
func fillSegment(m *Model, op *Operation, seg string, in map[string]any) (string, string, error) {
	var b strings.Builder
	first := ""
	for {
		i := strings.IndexByte(seg, '{')
		j := strings.IndexByte(seg[max(i, 0):], '}')
		if i < 0 || j < 0 {
			b.WriteString(seg)
			return b.String(), first, nil
		}
		b.WriteString(seg[:i])
		p := findParam(op, seg[i+1:i+j], "path")
		if p == nil {
			return "", "", pathError(op)
		}
		if first == "" {
			first = p.FlowName
		}
		text, ok := pathValue(m, p, in[p.FlowName])
		if !ok {
			return "", "", &ParamError{p.FlowName}
		}
		b.WriteString(text)
		seg = seg[i+j+1:]
	}
}

// findParam returns the input of op with the wire name name placed in in.
func findParam(op *Operation, name, in string) *Param {
	for i := range op.Inputs {
		if p := &op.Inputs[i]; p.In == in && p.Name == name {
			return p
		}
	}
	return nil
}

// pathValue returns the encoded text of a path parameter in its style;
// false for a missing or empty value or one of the wrong shape.
func pathValue(m *Model, p *Param, v any) (string, bool) {
	if v == nil {
		return "", false
	}
	s, ok := flatten(m, p, v, escape)
	if !ok {
		return "", false
	}
	style, explode := styleOf(p)
	name := escape(p.Name)
	var text string
	switch style {
	case "label":
		sep := ","
		if explode {
			sep = "."
		}
		text = "." + s.join(sep, explode)
	case "matrix":
		switch {
		case s.kind == shapeObject && explode:
			text = ";" + s.join(";", true)
		case s.kind == shapeList && explode:
			for _, item := range s.items {
				text += ";" + name + "=" + item
			}
		default:
			text = ";" + name + "=" + s.join(",", false)
		}
	default:
		text = s.join(",", explode)
	}
	// An empty value is refused in every style, also where the style would
	// still write something (";id=" in matrix, "." in label).
	return text, s.join(",", false) != ""
}

// buildQuery returns the query of the query parameters, in their order.
func buildQuery(m *Model, op *Operation, in map[string]any) (string, error) {
	var parts []string
	for i := range op.Inputs {
		p := &op.Inputs[i]
		if p.In != "query" || in[p.FlowName] == nil {
			continue
		}
		pairs, ok := formPairs(m, p, in[p.FlowName], escape)
		if !ok {
			return "", &ParamError{p.FlowName}
		}
		parts = append(parts, pairs...)
	}
	return strings.Join(parts, "&"), nil
}

// formPairs returns the name=value pairs of a query or form value in its
// style, names and values escaped by esc.
func formPairs(m *Model, p *Param, v any, esc func(string) string) ([]string, bool) {
	s, ok := flatten(m, p, v, esc)
	if !ok {
		return nil, false
	}
	style, explode := styleOf(p)
	name := esc(p.Name)
	delim := ","
	switch style {
	case "spaceDelimited":
		delim = esc(" ")
	case "pipeDelimited":
		delim = "|"
	}
	switch {
	case s.kind == shapeScalar:
		return []string{name + "=" + s.items[0]}, true
	case s.kind == shapeObject && style == "deepObject":
		out := make([]string, len(s.keys))
		for i, k := range s.keys {
			out[i] = name + "[" + k + "]=" + s.items[i]
		}
		return out, true
	case s.kind == shapeObject && explode:
		out := make([]string, len(s.keys))
		for i, k := range s.keys {
			out[i] = k + "=" + s.items[i]
		}
		return out, true
	case s.kind == shapeList && explode:
		out := make([]string, len(s.items))
		for i, item := range s.items {
			out[i] = name + "=" + item
		}
		return out, true
	}
	return []string{name + "=" + s.join(delim, false)}, true
}

// styleOf returns the style and explode of p, its In's defaults when the
// model names no style.
func styleOf(p *Param) (string, bool) {
	if p.Style == "" {
		return paramStyle(nil, p.In)
	}
	return p.Style, p.Explode
}

// shape is the shape of a styled value.
type shape int

const (
	shapeScalar shape = iota
	shapeList
	shapeObject
)

// styled is a value flattened for a style: a scalar's text in items[0], a
// list's item texts, or an object's property names in keys and texts in
// items, each escaped. Null items and properties are left out.
type styled struct {
	kind  shape
	items []string
	keys  []string
}

// join writes s with sep between items; an object's pairs as k=v when
// explode, else as k,v.
func (s styled) join(sep string, explode bool) string {
	if s.kind != shapeObject {
		return strings.Join(s.items, sep)
	}
	parts := make([]string, 0, 2*len(s.keys))
	for i, k := range s.keys {
		if explode {
			parts = append(parts, k+"="+s.items[i])
		} else {
			parts = append(parts, k, s.items[i])
		}
	}
	if explode {
		return strings.Join(parts, sep)
	}
	return strings.Join(parts, ",")
}

// flatten reads v, the value of p, by p's type: a scalar, a list of scalars
// or an object of scalar properties; false for another shape.
func flatten(m *Model, p *Param, v any, esc func(string) string) (styled, bool) {
	v, ok := normalize(v)
	if !ok {
		return styled{}, false
	}
	switch {
	case p.Type.List:
		list, ok := v.([]any)
		if !ok {
			return styled{}, false
		}
		s := styled{kind: shapeList}
		for _, item := range list {
			if item, ok = normalize(item); !ok {
				return styled{}, false
			}
			if item == nil {
				continue
			}
			text, ok := scalarText(item)
			if !ok {
				return styled{}, false
			}
			s.items = append(s.items, esc(text))
		}
		return s, true
	case p.Type.Kind == KindObject:
		props, ok := typedMembers(m, p.Type, v)
		if !ok {
			return styled{}, false
		}
		s := styled{kind: shapeObject}
		for _, prop := range props {
			val, ok := normalize(prop.value)
			if !ok {
				return styled{}, false
			}
			if val == nil {
				continue
			}
			text, ok := scalarText(val)
			if !ok {
				return styled{}, false
			}
			s.keys = append(s.keys, esc(prop.key))
			s.items = append(s.items, esc(text))
		}
		return s, true
	}
	text, ok := scalarText(v)
	if !ok {
		return styled{}, false
	}
	return styled{kind: shapeScalar, items: []string{esc(text)}}, true
}

// escape percent-encodes every byte but the unreserved characters of RFC
// 3986 (letters, digits, -, ., _ and ~), for a path segment or a query.
func escape(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isLetter(c) || isDigit(c) || c == '-' || c == '.' || c == '_' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}

// refusedHeaders are the header names Plan 104's rules refuse to a caller
// (callout's headerNameAllowed), and the three the model reserves; the
// runtime checks again.
var refusedHeaders = map[string]bool{
	"host": true, "content-length": true, "transfer-encoding": true,
	"connection": true, "te": true, "upgrade": true,
	"accept": true, "content-type": true, "authorization": true,
}

// headerNameOK reports whether name is an HTTP token (RFC 9110 5.6.2) that
// no rule refuses, Proxy-* included.
func headerNameOK(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if isLetter(c) || isDigit(c) || strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0 {
			continue
		}
		return false
	}
	lower := strings.ToLower(name)
	return !refusedHeaders[lower] && !strings.HasPrefix(lower, "proxy-")
}

// headerValueOK refuses CR, LF, NUL and every other control character but
// horizontal tab, as callout's headerValueAllowed does.
func headerValueOK(v string) bool {
	for i := 0; i < len(v); i++ {
		if c := v[i]; (c < 0x20 && c != '\t') || c == 0x7f {
			return false
		}
	}
	return true
}

// buildHeader returns the header parameters in the simple style, and Accept
// with the document's response media types (the service binding maps how a
// response is read, not what is asked for, S1).
func buildHeader(m *Model, op *Operation, in map[string]any) (http.Header, error) {
	h := http.Header{}
	for i := range op.Inputs {
		p := &op.Inputs[i]
		if p.In != "header" || in[p.FlowName] == nil {
			continue
		}
		s, ok := flatten(m, p, in[p.FlowName], func(s string) string { return s })
		_, explode := styleOf(p)
		text := s.join(",", explode)
		if !ok || !headerNameOK(p.Name) || !headerValueOK(text) {
			return nil, &ParamError{p.FlowName}
		}
		h.Add(p.Name, text)
	}
	if accept := strings.Join(op.ResponseMediaSource, ", "); accept != "" && headerValueOK(accept) {
		h.Set("Accept", accept)
	}
	return h, nil
}
