package extsvc

import (
	"bytes"
	"encoding/json"
	"io"
	"math/big"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// maxJSONDepth is the deepest nesting of objects and lists a request body
// or a response body may have (Review Focus 4).
const maxJSONDepth = 64

// buildBody returns the request body and its Content-Type: the form inputs
// as application/x-www-form-urlencoded, else the input body as JSON with
// wire names, or as text when it is a String sent as a media type that the
// service binding doesn't map to JSON. Content-Type is the document's own
// media type (S1); the mapped one decides the encoding. With none in the
// document, S9's defaults apply. No body is nil.
func buildBody(m *Model, op *Operation, in map[string]any) ([]byte, string, error) {
	var form []string
	var body *Param
	for i := range op.Inputs {
		p := &op.Inputs[i]
		switch {
		case p.In == "body":
			body = p
		case p.In == "form" && in[p.FlowName] != nil:
			pairs, ok := formPairs(m, p, in[p.FlowName], url.QueryEscape)
			if !ok {
				return nil, "", &ParamError{p.FlowName}
			}
			form = append(form, pairs...)
		}
	}
	if len(form) > 0 {
		contentType := formMedia
		if i := mediaIndex(op, true); i >= 0 {
			contentType = op.RequestMediaSource[i]
		}
		return []byte(strings.Join(form, "&")), contentType, nil
	}
	if body == nil || in[body.FlowName] == nil {
		return nil, "", nil
	}
	v := in[body.FlowName]
	text := !body.Type.List && body.Type.Kind == KindString
	mapped, contentType := "application/json", "application/json"
	if text {
		mapped, contentType = "text/plain", "text/plain"
	}
	if i := mediaIndex(op, false); i >= 0 {
		mapped, contentType = op.RequestMedia[i], op.RequestMediaSource[i]
	}
	if text && !isJSONMedia(mapped) {
		s, ok := v.(string)
		if !ok {
			return nil, "", &ParamError{body.FlowName}
		}
		return []byte(s), contentType, nil
	}
	var b bytes.Buffer
	if !writeJSON(&b, m, body.Type, v, 1) {
		return nil, "", &ParamError{body.FlowName}
	}
	return b.Bytes(), contentType, nil
}

// mediaIndex returns the index of op's first form media type (form) or
// first other one; -1 for none.
func mediaIndex(op *Operation, form bool) int {
	for i, mt := range op.RequestMedia {
		if (mediaBase(mt) == formMedia) == form {
			return i
		}
	}
	return -1
}

// isJSONMedia reports whether mt is JSON: application/json or a +json
// suffix (S9).
func isJSONMedia(mt string) bool {
	base := mediaBase(mt)
	return base == "application/json" || strings.HasSuffix(base, "+json")
}

// writeJSON writes v, at level depth (the body is level 1), as JSON of type
// dt: an object's declared properties by wire name in the type's order,
// then, when the type has a map field, the other members as they came;
// false when v doesn't fit dt or opens a list or object at a level over
// maxJSONDepth, as MapResponse counts levels.
func writeJSON(b *bytes.Buffer, m *Model, dt DataType, v any, depth int) bool {
	v, ok := normalize(v)
	if !ok {
		return false
	}
	if v == nil {
		b.WriteString("null")
		return true
	}
	if (dt.List || dt.Kind == KindObject) && depth > maxJSONDepth {
		return false
	}
	if dt.List {
		items, ok := v.([]any)
		if !ok || dt.Elem == nil {
			return false
		}
		b.WriteByte('[')
		for i, item := range items {
			if i > 0 {
				b.WriteByte(',')
			}
			if !writeJSON(b, m, *dt.Elem, item, depth+1) {
				return false
			}
		}
		b.WriteByte(']')
		return true
	}
	switch dt.Kind {
	case KindObject:
		props, ok := typedMembers(m, dt, v)
		if !ok {
			return false
		}
		b.WriteByte('{')
		for i, prop := range props {
			if i > 0 {
				b.WriteByte(',')
			}
			writeString(b, prop.key)
			b.WriteByte(':')
			if prop.field != nil {
				ok = writeJSON(b, m, prop.field.Type, prop.value, depth+1)
			} else {
				ok = writeAny(b, prop.value, depth+1)
			}
			if !ok {
				return false
			}
		}
		b.WriteByte('}')
		return true
	case KindString, KindDate, KindDateTime:
		s, ok := v.(string)
		if ok {
			writeString(b, s)
		}
		return ok
	case KindNumber:
		text, ok := numberText(v)
		b.WriteString(text)
		return ok
	case KindBoolean:
		x, ok := v.(bool)
		if ok {
			b.WriteString(map[bool]string{true: "true", false: "false"}[x])
		}
		return ok
	}
	return false
}

// writeAny writes a member of the map field, which has no declared type, at
// level depth, counted as writeJSON counts.
func writeAny(b *bytes.Buffer, v any, depth int) bool {
	v, ok := normalize(v)
	if !ok {
		return false
	}
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case string:
		writeString(b, x)
	case bool:
		b.WriteString(map[bool]string{true: "true", false: "false"}[x])
	case []any:
		if depth > maxJSONDepth {
			return false
		}
		b.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			if !writeAny(b, item, depth+1) {
				return false
			}
		}
		b.WriteByte(']')
	default:
		if text, ok := numberText(v); ok {
			b.WriteString(text)
			return true
		}
		members, ok := inputMembers(v)
		if !ok || depth > maxJSONDepth {
			return false
		}
		b.WriteByte('{')
		for i, mem := range members {
			if i > 0 {
				b.WriteByte(',')
			}
			writeString(b, mem.key)
			b.WriteByte(':')
			if !writeAny(b, mem.value, depth+1) {
				return false
			}
		}
		b.WriteByte('}')
	}
	return true
}

// writeString writes s as a JSON string without escaping HTML characters.
func writeString(b *bytes.Buffer, s string) {
	enc := json.NewEncoder(b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a string always encodes
	b.Truncate(b.Len() - 1)
}

// jsonNumber is the syntax of a JSON number.
var jsonNumber = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?$`)

// numberText returns the JSON text of a number input.
func numberText(v any) (string, bool) {
	switch x := v.(type) {
	case json.Number:
		return string(x), jsonNumber.MatchString(string(x))
	case *big.Rat:
		if x == nil {
			return "", false
		}
		text := ratText(x)
		return text, jsonNumber.MatchString(text)
	}
	return "", false
}

// ratText writes r as a decimal: exactly when it has a finite decimal form
// of at most 40 fraction digits, else rounded to 18, without trailing zeros
// or a trailing point, and "-0" as "0".
func ratText(r *big.Rat) string {
	if r.IsInt() {
		return r.Num().String()
	}
	for digits := 1; digits <= 40; digits++ {
		s := r.FloatString(digits)
		if back, ok := new(big.Rat).SetString(s); ok && back.Cmp(r) == 0 {
			return s
		}
	}
	s := strings.TrimSuffix(strings.TrimRight(r.FloatString(18), "0"), ".")
	if s == "-0" {
		return "0"
	}
	return s
}

// scalarText returns the text of a scalar input for a path, query, header
// or form value.
func scalarText(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case bool:
		return map[bool]string{true: "true", false: "false"}[x], true
	}
	return numberText(v)
}

// inMember is one member of an object input, in order.
type inMember struct {
	key   string
	value any
}

// inObject is an object input read from a json.Marshaler, its members in
// order.
type inObject []inMember

// normalize reads a json.Marshaler input (such as the flow value package's
// Object) as JSON data: objects as inObject, lists as []any, numbers as
// json.Number; any other value is returned as it is.
func normalize(v any) (any, bool) {
	mj, ok := v.(json.Marshaler)
	if !ok {
		return v, true
	}
	data, err := mj.MarshalJSON()
	if err != nil {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	out, ok := readInput(dec, 0)
	if !ok {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, false
	}
	return out, true
}

// readInput reads one JSON value, at most maxJSONDepth levels deep.
func readInput(dec *json.Decoder, depth int) (any, bool) {
	tok, err := dec.Token()
	if err != nil {
		return nil, false
	}
	delim, isDelim := tok.(json.Delim)
	if !isDelim {
		return tok, true
	}
	if depth >= maxJSONDepth {
		return nil, false
	}
	var out any
	if delim == '[' {
		items := []any{}
		for dec.More() {
			item, ok := readInput(dec, depth+1)
			if !ok {
				return nil, false
			}
			items = append(items, item)
		}
		out = items
	} else {
		obj := inObject{}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, false
			}
			value, ok := readInput(dec, depth+1)
			if !ok {
				return nil, false
			}
			obj = append(obj, inMember{key.(string), value})
		}
		out = obj
	}
	if _, err := dec.Token(); err != nil {
		return nil, false
	}
	return out, true
}

// inputMembers returns the members of an object input: an inObject in its
// order, a map[string]any sorted by key.
func inputMembers(v any) ([]inMember, bool) {
	switch x := v.(type) {
	case inObject:
		return x, true
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make([]inMember, len(keys))
		for i, k := range keys {
			out[i] = inMember{k, x[k]}
		}
		return out, true
	}
	return nil, false
}

// typedMember is a member of an object input with its declared field; field
// is nil for a member of the map field.
type typedMember struct {
	key   string
	field *Field
	value any
}

// typedMembers returns the members of the object v of type dt: the declared
// fields it holds in the type's order, then, when the type has a map field,
// the other members in their order; members the type doesn't know are left
// out.
func typedMembers(m *Model, dt DataType, v any) ([]typedMember, bool) {
	ty := m.Types[dt.Object]
	members, ok := inputMembers(v)
	if ty == nil || !ok {
		return nil, false
	}
	at := make(map[string]int, len(members))
	for i, mem := range members {
		at[mem.key] = i
	}
	var out []typedMember
	declared := make(map[string]bool, len(ty.Fields))
	for i := range ty.Fields {
		f := &ty.Fields[i]
		declared[f.Name] = true
		if j, ok := at[f.Name]; ok {
			out = append(out, typedMember{f.Name, f, members[j].value})
		}
	}
	if ty.Map != nil {
		for _, mem := range members {
			if !declared[mem.key] {
				out = append(out, typedMember{mem.key, nil, mem.value})
			}
		}
	}
	return out, true
}
