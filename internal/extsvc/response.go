package extsvc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MapResponse returns the outputs of a response of op (spec "Running an
// action" 6): responseCode, as a json.Number, and the one output the status
// selects: the declared status, else its range (2XX), else default. The
// output holds the body read into its declared type, in BuildRequest's input
// form: a JSON body as encoding/json data with numbers as json.Number, an
// object as a map[string]any keyed by wire name with the map field's members
// as json.RawMessage under their own keys; a text body as a string for a
// String output. Undeclared properties of an object without a map field are
// left out. An empty body leaves the output nil.
//
// MapResponse has no size bound of its own: the caller passes a body that
// the callout runtime has already bounded by its response limit
// (callout.Limits.MaxResponseBytes). What it keeps is at most that size.
//
// Errors are *CallError: CodeUnexpectedStatus for a status no output
// selects and for any status of 300 or more of a SchemaInferred registration
// (S14); CodeInvalidResponse for a body that isn't valid JSON, nests more
// than 64 levels or doesn't fit the type, naming the property by its wire
// path. No error holds a value, a header or the body.
func MapResponse(m *Model, op *Operation, status int, header http.Header, body []byte) (map[string]any, error) {
	if m == nil || op == nil {
		return nil, &CallError{CodeFailed, "The operation can't be called."}
	}
	if strings.EqualFold(m.ProviderType, ProviderSchemaInferred) && status >= 300 {
		return nil, &CallError{CodeUnexpectedStatus,
			fmt.Sprintf("The operation %s answered with the status %d.", op.Name, status)}
	}
	out := selectOutput(op, status)
	if out == nil {
		return nil, &CallError{CodeUnexpectedStatus,
			fmt.Sprintf("The operation %s answered with the status %d, which it doesn't declare.", op.Name, status)}
	}
	value, err := readBody(m, op, out.Type, header, body)
	if err != nil {
		return nil, err
	}
	return map[string]any{"responseCode": json.Number(strconv.Itoa(status)), out.Name: value}, nil
}

// selectOutput returns the output of op for status: the exact code, then
// its range, then default; nil for none.
func selectOutput(op *Operation, status int) *Output {
	code := strconv.Itoa(status)
	var byRange, byDefault *Output
	for i := range op.Outputs {
		o := &op.Outputs[i]
		switch {
		case o.Name == "responseCode":
		case o.Name == code:
			return o
		case len(o.Name) == 3 && len(code) == 3 && o.Name[0] == code[0] && strings.EqualFold(o.Name[1:], "XX"):
			if byRange == nil {
				byRange = o
			}
		case o.Name == "default":
			byDefault = o
		}
	}
	if byRange != nil {
		return byRange
	}
	return byDefault
}

// readBody reads body into dt. A String output takes the body as text,
// unless the response is JSON (its media type, mapped by the service
// binding) and the body a JSON string.
func readBody(m *Model, op *Operation, dt DataType, header http.Header, body []byte) (any, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, nil
	}
	contentType := mediaBase(header.Get("Content-Type"))
	mapped := contentType
	for i, src := range op.ResponseMediaSource {
		if mediaBase(src) == contentType && i < len(op.ResponseMedia) {
			mapped = op.ResponseMedia[i]
			break
		}
	}
	if !dt.List && dt.Kind == KindString && !(isJSONMedia(mapped) && trimmed[0] == '"') {
		if !utf8.Valid(body) {
			return nil, invalidResponse(op, "isn't valid text")
		}
		return string(body), nil
	}
	d := &responseDecoder{m: m, op: op, body: body, dec: json.NewDecoder(bytes.NewReader(body)),
		fields: map[*Type]map[string]*Field{}}
	d.dec.UseNumber()
	v, err := d.value(dt, nil, 1)
	if err != nil {
		return nil, err
	}
	if _, err := d.dec.Token(); err != io.EOF {
		return nil, invalidResponse(op, "isn't valid JSON")
	}
	return v, nil
}

// invalidResponse is a CodeInvalidResponse fault of op.
func invalidResponse(op *Operation, what string) error {
	return &CallError{CodeInvalidResponse, fmt.Sprintf("The response of the operation %s %s.", op.Name, what)}
}

// responseDecoder reads a JSON body token by token into the declared type
// only, so what it keeps is bounded by the body's size.
type responseDecoder struct {
	m    *Model
	op   *Operation
	body []byte
	dec  *json.Decoder
	// fields indexes the fields of each type read so far by wire name.
	fields map[*Type]map[string]*Field
}

// wirePath is the place of a value: nil for the body, else its parent and a
// property's wire name or an item's index. It is written out only for an
// error, so reading a body formats no path. A list or an object keeps one
// wirePath for its items or members and moves it along.
type wirePath struct {
	parent  *wirePath
	isIndex bool
	key     string
	index   int
}

// String writes the path as "a.b[2].c"; "" for the body.
func (p *wirePath) String() string {
	if p == nil {
		return ""
	}
	if p.isIndex {
		return fmt.Sprintf("%s[%d]", p.parent.String(), p.index)
	}
	return joinWire(p.parent.String(), p.key)
}

// mismatch is the fault of a value at at that doesn't fit its type.
func (d *responseDecoder) mismatch(at *wirePath) error {
	path := at.String()
	if path == "" {
		return invalidResponse(d.op, "doesn't match its declared type")
	}
	return invalidResponse(d.op, fmt.Sprintf("doesn't match its declared type at the property %q", path))
}

// token reads the next token; a syntax error is a fault.
func (d *responseDecoder) token() (json.Token, error) {
	tok, err := d.dec.Token()
	if err != nil {
		return nil, invalidResponse(d.op, "isn't valid JSON")
	}
	return tok, nil
}

// value reads the value at path, depth levels deep, as dt.
func (d *responseDecoder) value(dt DataType, path *wirePath, depth int) (any, error) {
	tok, err := d.token()
	if err != nil {
		return nil, err
	}
	switch x := tok.(type) {
	case nil:
		return nil, nil
	case json.Delim:
		if depth > maxJSONDepth {
			return nil, invalidResponse(d.op, "is nested too deeply")
		}
		if x == '[' && dt.List && dt.Elem != nil {
			return d.list(*dt.Elem, path, depth)
		}
		if x == '{' && !dt.List && dt.Kind == KindObject {
			return d.object(dt, path, depth)
		}
	case string:
		if !dt.List && (dt.Kind == KindString || dt.Kind == KindDate || dt.Kind == KindDateTime) {
			return x, nil
		}
	case json.Number:
		if !dt.List && dt.Kind == KindNumber {
			// parseNumber bounds the exponent, so the flow's decimal can't
			// grow without bound.
			if r := parseNumber(string(x)); r != nil && (dt.Scale != 0 || r.IsInt()) {
				return x, nil
			}
		}
	case bool:
		if !dt.List && dt.Kind == KindBoolean {
			return x, nil
		}
	}
	return nil, d.mismatch(path)
}

// list reads the items of a list whose [ was read.
func (d *responseDecoder) list(elem DataType, path *wirePath, depth int) (any, error) {
	items := []any{}
	at := &wirePath{parent: path, isIndex: true}
	for i := 0; d.dec.More(); i++ {
		at.index = i
		v, err := d.value(elem, at, depth+1)
		if err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	if _, err := d.token(); err != nil {
		return nil, err
	}
	return items, nil
}

// object reads the members of an object whose { was read: declared ones
// into their types, the others into the map field as raw JSON when the type
// has one, else skipped.
func (d *responseDecoder) object(dt DataType, path *wirePath, depth int) (any, error) {
	ty := d.m.Types[dt.Object]
	if ty == nil {
		return nil, d.mismatch(path)
	}
	fields := d.fieldsOf(ty)
	out := make(map[string]any)
	at := &wirePath{parent: path}
	for d.dec.More() {
		tok, err := d.token()
		if err != nil {
			return nil, err
		}
		key, _ := tok.(string)
		if f := fields[key]; f != nil {
			at.key = f.Name
			v, err := d.value(f.Type, at, depth+1)
			if err != nil {
				return nil, err
			}
			out[f.Name] = v
			continue
		}
		start := d.dec.InputOffset()
		if err := d.skip(depth + 1); err != nil {
			return nil, err
		}
		if ty.Map != nil {
			raw := bytes.TrimLeft(d.body[start:d.dec.InputOffset()], " \t\r\n:")
			out[key] = json.RawMessage(bytes.Clone(raw))
		}
	}
	if _, err := d.token(); err != nil {
		return nil, err
	}
	return out, nil
}

// skip reads past one value, depth levels deep, keeping nothing.
func (d *responseDecoder) skip(depth int) error {
	tok, err := d.token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	if depth > maxJSONDepth {
		return invalidResponse(d.op, "is nested too deeply")
	}
	for d.dec.More() {
		if delim == '{' {
			if _, err := d.token(); err != nil {
				return err
			}
		}
		if err := d.skip(depth + 1); err != nil {
			return err
		}
	}
	_, err = d.token()
	return err
}

// fieldsOf returns the fields of ty by wire name, indexed once per response.
func (d *responseDecoder) fieldsOf(ty *Type) map[string]*Field {
	if fields, ok := d.fields[ty]; ok {
		return fields
	}
	fields := make(map[string]*Field, len(ty.Fields))
	for i := range ty.Fields {
		fields[ty.Fields[i].Name] = &ty.Fields[i]
	}
	d.fields[ty] = fields
	return fields
}

// joinWire appends the property name to a wire path.
func joinWire(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}
