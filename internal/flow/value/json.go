package value

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"slices"
	"strconv"
	"time"
	"unsafe"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

type InputError struct{ Message string }

func (e *InputError) Error() string { return e.Message }
func FromJSON(t Type, name string, raw json.RawMessage) (Value, *InputError) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var data any
	if !json.Valid(raw) || dec.Decode(&data) != nil {
		return Null(t), &InputError{fmt.Sprintf("The input parameter %q isn't valid JSON.", name)}
	}
	return input(t, name, data)
}

// FromScreenJSON also accepts scalar URL parameter text for numbers and booleans.
func FromScreenJSON(t Type, name string, raw json.RawMessage) (Value, *InputError) {
	if !t.Collection && (t.numeric() || t.Kind == KBoolean) {
		var text string
		if json.Unmarshal(raw, &text) == nil && text != "" {
			if t.numeric() {
				return input(t, name, json.Number(text))
			}
			if text == "true" || text == "false" {
				return input(t, name, text == "true")
			}
		}
	}
	return FromJSON(t, name, raw)
}

func input(t Type, name string, raw any) (Value, *InputError) {
	var kind string
	switch x := raw.(type) {
	case nil:
		return Null(t), nil
	case []any:
		kind = "Array"
		if t.Collection {
			items := make([]Value, len(x))
			for i, elem := range x {
				v, err := input(t.element(), name, elem)
				if err != nil {
					return Null(t), err
				}
				items[i] = v
			}
			return List(t, items), nil
		}
	case map[string]any:
		kind = "Object"
		if !t.Collection && t.Kind == KRecord {
			return Rec(t.Object, x), nil
		}
	case json.Number:
		kind = "Number"
		if !t.Collection && t.numeric() {
			if n, ok := decimal(string(x)); ok {
				return Value{t, n}, nil
			}
		}
	case bool:
		kind = "Boolean"
		if !t.Collection && t.Kind == KBoolean {
			return Value{t, x}, nil
		}
	case string:
		kind = "String"
		if !t.Collection {
			switch {
			case t.textual():
				return Value{t, x}, nil
			case t.Kind == KDate:
				if d, err := fieldtype.ParseDate(x); err == nil {
					return Date(d), nil
				}
			case t.Kind == KDateTime:
				if d, err := fieldtype.ParseDateTime(x); err == nil {
					return DateTime(d), nil
				}
			}
		}
	}
	return Null(t), &InputError{fmt.Sprintf("The input parameter %q can't accept values of type %s.", name, kind)}
}
func FieldType(f metadata.Field) Type {
	var k Kind
	switch f.Type {
	case "int", "long", "double", "percent", "number":
		k = KNumber
	case "currency":
		k = KCurrency
	case "boolean":
		k = KBoolean
	case "date":
		k = KDate
	case "datetime":
		k = KDateTime
	case "picklist":
		k = KPicklist
	case "multipicklist":
		k = KMultipicklist
	default:
		k = KString
	}
	return Type{Kind: k, Scale: f.Scale}
}
func FromField(f metadata.Field, raw any) (Value, error) {
	t := FieldType(f)
	if raw == nil {
		return Null(t), nil
	}
	if t.numeric() {
		if n, ok := decimal(fmt.Sprint(raw)); ok {
			return Value{t, n}, nil
		}
		return Null(t), fmt.Errorf("field %q requires a valid number", f.Name)
	}
	if d, ok := raw.(time.Time); ok {
		switch t.Kind {
		case KDate:
			return Date(d.Format(time.DateOnly)), nil
		case KDateTime:
			return DateTime(d), nil
		}
	}
	v, err := input(t, f.Name, raw)
	if err != nil {
		return v, err
	}
	return v, nil
}
func (v Value) Field(f metadata.Field) any { return v.Wire(FieldType(f)) }

// WireError refuses JSON received on a callout that doesn't fit the type it
// is read into. Path names the property by its wire names, with [i] for an
// item ("a.b[2].c"; empty for the value itself). It never holds the value.
type WireError struct {
	Path string
	// Kind is the JSON type that arrived; empty when the text isn't JSON.
	Kind string
}

func (e *WireError) Error() string {
	at := "the value"
	if e.Path != "" {
		at = fmt.Sprintf("the property %q", e.Path)
	}
	if e.Kind == "" {
		return at + " isn't valid JSON"
	}
	return fmt.Sprintf("%s can't accept values of type %s", at, e.Kind)
}

var errWireText = errors.New("invalid JSON")

// FromWire reads a value of type t from JSON received on a callout: data as
// encoding/json decodes it into any with UseNumber (a float64 is also
// taken), or JSON text as a json.RawMessage, at the top or at any place
// inside it. Apex-defined types come from classes. A property a class
// doesn't declare is ignored or, when the class has a map field, kept there:
// byte for byte from JSON text, encoded again from decoded data. null fits
// every type. A mismatch is a *WireError.
func FromWire(t Type, classes Classes, raw any) (Value, error) {
	return FromWireWithin(t, classes, raw, math.MaxInt)
}

// ErrWireLimit is the error of FromWireWithin for a value over its limit.
var ErrWireLimit = errors.New("the value received is too large")

// FromWireWithin is FromWire for a value that takes at most limit bytes of
// memory to hold, else ErrWireLimit. Each part is charged before it is
// allocated: an object of the wire takes room for every field its class
// declares, however few it names, so a small response can ask for a value
// hundreds of times its size.
func FromWireWithin(t Type, classes Classes, raw any, limit int) (Value, error) {
	r := wireReader{classes: classes, left: limit}
	return r.value(t, raw, "")
}

// The memory a value received takes, beside the text it shares with the
// response: a Value, a field of an Apex-defined value with the value it
// holds, the Apex-defined value itself, and a small number.
const (
	wireValueBytes  = int(unsafe.Sizeof(Value{}))
	wireFieldBytes  = int(unsafe.Sizeof(apexEntry{}))
	wireApexBytes   = int(unsafe.Sizeof(apexValue{}))
	wireNumberBytes = int(unsafe.Sizeof(big.Rat{})) + 2*8
)

// wireReader reads one value received, charging left for what it allocates.
type wireReader struct {
	classes Classes
	left    int
}

// charge takes n*size bytes of what is left.
func (r *wireReader) charge(n, size int) error {
	if n > r.left/size {
		return ErrWireLimit
	}
	r.left -= n * size
	return nil
}

func (r *wireReader) value(t Type, raw any, path string) (Value, error) {
	raw, err := openWire(raw)
	if err != nil {
		return Null(t), &WireError{Path: path}
	}
	if raw == nil {
		return Null(t), nil
	}
	if t.Collection {
		items, ok := raw.([]any)
		if !ok {
			return Null(t), &WireError{path, wireKind(raw)}
		}
		// List keeps a copy of the values, and both are held for a moment.
		if err := r.charge(len(items), 2*wireValueBytes); err != nil {
			return Null(t), err
		}
		values := make([]Value, len(items))
		for i, item := range items {
			v, err := r.value(t.element(), item, fmt.Sprintf("%s[%d]", path, i))
			if err != nil {
				return Null(t), err
			}
			values[i] = v
		}
		return List(t, values), nil
	}
	if t.Kind == KApex {
		members, ok := wireMembers(raw)
		if !ok {
			return Null(t), &WireError{path, wireKind(raw)}
		}
		return r.apex(t, members, path)
	}
	if f, ok := raw.(float64); ok {
		raw = json.Number(strconv.FormatFloat(f, 'g', -1, 64))
	}
	if _, ok := raw.(json.Number); ok {
		if err := r.charge(1, wireNumberBytes); err != nil {
			return Null(t), err
		}
	}
	v, problem := input(t, path, raw)
	if problem != nil {
		return Null(t), &WireError{path, wireKind(raw)}
	}
	v.typ = t
	return v, nil
}

func (r *wireReader) apex(t Type, members []wireMember, path string) (Value, error) {
	var class *ApexClass
	if r.classes != nil {
		class, _ = r.classes(t.Object)
	}
	if class == nil {
		return Null(t), fmt.Errorf("the Apex-defined type %q is unknown", t.Object)
	}
	if err := r.charge(1, wireApexBytes); err != nil {
		return Null(t), err
	}
	if err := r.charge(len(class.Fields), wireFieldBytes); err != nil {
		return Null(t), err
	}
	a, err := newApex(class)
	if err != nil {
		return Null(t), err
	}
	declared := make(map[string]int, len(a.fields))
	mapField := -1
	for i, f := range a.fields {
		if f.isMap {
			mapField = i
		} else {
			declared[f.wire] = i
		}
	}
	var extra []wireMember
	for _, m := range members {
		i, ok := declared[m.key]
		if !ok {
			if mapField >= 0 {
				extra = append(extra, m)
			}
			continue
		}
		f := &a.fields[i]
		v, err := r.value(f.value.typ, m.raw, joinPath(path, f.wire))
		if err != nil {
			return Null(t), err
		}
		f.value = v
	}
	if len(extra) > 0 {
		object, ok := joinMembers(extra)
		if !ok {
			return Null(t), &WireError{Path: path}
		}
		a.fields[mapField].extra = object
	}
	if a.setDepth() != nil {
		// A response from a remote service: refused as one that doesn't fit.
		return Null(t), &WireError{path, fmt.Sprintf("object nested over %d levels", MaxApexDepth)}
	}
	a.size = a.measure()
	return Value{t, a}, nil
}

func joinPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// wireMember is one property of a JSON object: raw is JSON text
// (json.RawMessage) or decoded data.
type wireMember struct {
	key string
	raw any
}

// wireObject is a JSON object read from text, its members in order.
type wireObject []wireMember

// openWire reads one level of JSON text: an object to its members in order
// and an array to its items, each still JSON text, anything else in full.
// Data that isn't a json.RawMessage is returned as it is.
func openWire(raw any) (any, error) {
	text, ok := raw.(json.RawMessage)
	if !ok {
		return raw, nil
	}
	text = bytes.TrimSpace(text)
	if !json.Valid(text) {
		return nil, errWireText
	}
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.UseNumber()
	switch text[0] {
	case '{':
		return readObject(dec)
	case '[':
		var items []json.RawMessage
		if err := dec.Decode(&items); err != nil {
			return nil, err
		}
		out := make([]any, len(items))
		for i, item := range items {
			out[i] = item
		}
		return out, nil
	}
	var v any
	err := dec.Decode(&v)
	return v, err
}

func readObject(dec *json.Decoder) (wireObject, error) {
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	members := wireObject{}
	at := make(map[string]int)
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := tok.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		// A repeated property keeps its first place and its last value, as
		// decoding into a map keeps the last value.
		if i, seen := at[key]; seen {
			members[i].raw = value
			continue
		}
		at[key] = len(members)
		members = append(members, wireMember{key, value})
	}
	return members, nil
}

// wireMembers returns the members of a JSON object, those of decoded data
// sorted by name; false for anything else.
func wireMembers(raw any) ([]wireMember, bool) {
	switch x := raw.(type) {
	case wireObject:
		return x, true
	case map[string]any:
		members := make([]wireMember, 0, len(x))
		for _, key := range slices.Sorted(maps.Keys(x)) {
			members = append(members, wireMember{key, x[key]})
		}
		return members, true
	}
	return nil, false
}

// joinMembers writes members as one JSON object, JSON text as it is and
// decoded data encoded again; false when the result isn't valid JSON.
func joinMembers(members []wireMember) (json.RawMessage, bool) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range members {
		if i > 0 {
			b.WriteByte(',')
		}
		key, err := marshalPlain(m.key)
		if err != nil {
			return nil, false
		}
		b.Write(key)
		b.WriteByte(':')
		text, ok := m.raw.(json.RawMessage)
		if !ok {
			if text, err = marshalPlain(m.raw); err != nil {
				return nil, false
			}
		}
		b.Write(text)
	}
	b.WriteByte('}')
	if !json.Valid(b.Bytes()) {
		return nil, false
	}
	return b.Bytes(), true
}

// wireKind names the JSON type of decoded data as input does.
func wireKind(raw any) string {
	switch raw.(type) {
	case wireObject, map[string]any:
		return "Object"
	case []any:
		return "Array"
	case json.Number, float64:
		return "Number"
	case bool:
		return "Boolean"
	case string:
		return "String"
	}
	return "unknown"
}
