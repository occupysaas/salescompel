package value

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// ApexClass is an Apex-defined type: its fields in class order.
type ApexClass struct {
	Name   string
	Fields []ApexField
}

// ApexField is one field of an ApexClass. Name is the flow name, Wire the
// JSON property name (empty means Name). A nested class is a field of Kind
// KApex whose Object names it, and a list of them also sets Collection.
//
// Map marks the map field of an object with additionalProperties (S10): a
// flow can't read it, but it is carried unchanged. Its value is the JSON
// object of the properties that arrived beside the declared fields, kept
// byte for byte as raw JSON, or null. On the wire its members follow the
// declared fields in the same object, so its Wire name and Type are unused
// and its members aren't checked against a type. A class has at most one.
type ApexField struct {
	Name, Wire string
	Type       Type
	Map        bool
}

// Classes looks up an Apex-defined type by its class name.
type Classes func(name string) (*ApexClass, bool)

// MaxApexDepth is how many levels an Apex-defined value may nest, counting
// the value itself, through fields and lists of a self-referencing class.
// Encoding, the wire and saved state recurse through every level.
const MaxApexDepth = 64

// apexValue is a non-null Apex-defined value. It is never changed once
// built; WithMember returns a copy.
type apexValue struct {
	fields []apexEntry
	size   int
	// depth is 1 plus the deepest Apex-defined value in a field.
	depth int
}

type apexEntry struct {
	name, wire string
	isMap      bool
	// value is a declared field's value; extra the map field's JSON object,
	// nil for null.
	value Value
	extra json.RawMessage
}

func (a *apexValue) measure() int {
	n := 0
	for _, f := range a.fields {
		if f.isMap {
			n += valueSlotSize + len(f.extra)
		} else {
			n += f.value.Size()
		}
	}
	return n
}

// setDepth sets a.depth from its fields and refuses one over MaxApexDepth.
func (a *apexValue) setDepth() error {
	deepest := 0
	for _, f := range a.fields {
		if !f.isMap {
			deepest = max(deepest, apexDepth(f.value))
		}
	}
	a.depth = deepest + 1
	if a.depth > MaxApexDepth {
		return fmt.Errorf("an Apex-defined value can nest at most %d levels", MaxApexDepth)
	}
	return nil
}

// apexDepth is the depth of an Apex-defined value, the deepest item of a
// collection of them, and 0 for null and every other kind.
func apexDepth(v Value) int {
	switch x := v.data.(type) {
	case *apexValue:
		return x.depth
	case collection:
		if v.typ.Kind != KApex {
			return 0
		}
		deepest := 0
		for _, item := range x.items() {
			deepest = max(deepest, apexDepth(item))
		}
		return deepest
	}
	return 0
}

// find returns the index of the field with flow name name: the exact name
// first, else one equal ignoring case, as flow names are matched; -1 for none.
func (a *apexValue) find(name string) int {
	fold := -1
	for i, f := range a.fields {
		if f.name == name {
			return i
		}
		if fold < 0 && strings.EqualFold(f.name, name) {
			fold = i
		}
	}
	return fold
}

// newApex returns a value of class c with every field null, or an error
// naming what is wrong with the class.
func newApex(c *ApexClass) (*apexValue, error) {
	if c == nil || c.Name == "" {
		return nil, fmt.Errorf("an Apex-defined type has no name")
	}
	a := &apexValue{fields: make([]apexEntry, len(c.Fields))}
	names := make(map[string]bool, len(c.Fields))
	wires := make(map[string]bool, len(c.Fields))
	maps := 0
	for i, f := range c.Fields {
		lower := strings.ToLower(f.Name)
		if f.Name == "" || names[lower] {
			return nil, fmt.Errorf("the Apex-defined type %q has an empty or repeated field name", c.Name)
		}
		names[lower] = true
		e := apexEntry{name: f.Name, wire: f.Wire, isMap: f.Map}
		switch {
		case f.Map:
			e.wire = ""
			maps++
		case f.Type.Kind == KApex && f.Type.Object == "":
			return nil, fmt.Errorf("the field %q of the Apex-defined type %q names no class", f.Name, c.Name)
		default:
			if e.wire == "" {
				e.wire = f.Name
			}
			if wires[e.wire] {
				return nil, fmt.Errorf("the Apex-defined type %q repeats the property %q", c.Name, e.wire)
			}
			wires[e.wire] = true
			e.value = Null(f.Type)
		}
		a.fields[i] = e
	}
	if maps > 1 {
		return nil, fmt.Errorf("the Apex-defined type %q has more than one map field", c.Name)
	}
	a.size, a.depth = a.measure(), 1
	return a, nil
}

// NewApex returns a value of class c with every field null.
func NewApex(c *ApexClass) (Value, error) {
	a, err := newApex(c)
	if err != nil {
		return Value{}, err
	}
	return Value{Type{Kind: KApex, Object: c.Name}, a}, nil
}

// storedApexField is one field in the interview representation. Extra is
// stored as bytes (base64), so the map field comes back byte for byte.
type storedApexField struct {
	Name  string
	Wire  string          `json:",omitempty"`
	Map   bool            `json:",omitempty"`
	Value json.RawMessage `json:",omitempty"`
	Extra []byte          `json:",omitempty"`
}

func (a *apexValue) encode() ([]storedApexField, error) {
	out := make([]storedApexField, len(a.fields))
	for j, f := range a.fields {
		s := storedApexField{Name: f.name, Wire: f.wire, Map: f.isMap, Extra: f.extra}
		if !f.isMap {
			raw, err := f.value.Encode()
			if err != nil {
				return nil, err
			}
			s.Value = raw
		}
		out[j] = s
	}
	return out, nil
}

func decodeApex(t Type, data json.RawMessage) (Value, error) {
	invalid := fmt.Errorf("invalid stored Apex-defined value")
	if t.Object == "" {
		return Value{}, invalid
	}
	var stored []storedApexField
	if err := json.Unmarshal(data, &stored); err != nil {
		return Value{}, err
	}
	a := &apexValue{fields: make([]apexEntry, len(stored))}
	maps := 0
	for j, s := range stored {
		e := apexEntry{name: s.Name, wire: s.Wire, isMap: s.Map}
		switch {
		case s.Name == "":
			return Value{}, invalid
		case s.Map:
			maps++
			if s.Extra != nil {
				if !isJSONObject(s.Extra) {
					return Value{}, invalid
				}
				e.extra = json.RawMessage(s.Extra)
			}
		case s.Value == nil:
			return Value{}, invalid
		default:
			v, err := Decode(s.Value)
			if err != nil {
				return Value{}, err
			}
			e.value = v
		}
		a.fields[j] = e
	}
	if maps > 1 {
		return Value{}, invalid
	}
	if err := a.setDepth(); err != nil {
		return Value{}, err
	}
	a.size = a.measure()
	return Value{t, a}, nil
}

func isJSONObject(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return json.Valid(trimmed) && len(trimmed) > 0 && trimmed[0] == '{'
}

// Object is an Apex-defined value on the wire. It marshals as one JSON
// object: Members under their wire names in class order, null ones
// included, then the members of Extra, the map field, as they were stored.
type Object struct {
	Members []Member
	Extra   json.RawMessage
}

// Member is one declared field of an Object, Value as Value.Wire gives it.
type Member struct {
	Name  string
	Value any
}

func (a *apexValue) wire() Object {
	o := Object{Members: make([]Member, 0, len(a.fields))}
	for _, f := range a.fields {
		if f.isMap {
			o.Extra = bytes.Clone(f.extra)
			continue
		}
		o.Members = append(o.Members, Member{f.wire, f.value.Wire(f.value.typ)})
	}
	return o
}

// MarshalJSON writes the map field's members as they were stored; an
// enclosing json.Marshal may still compact them and escape HTML characters.
func (o Object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range o.Members {
		if i > 0 {
			b.WriteByte(',')
		}
		key, err := marshalPlain(m.Name)
		if err != nil {
			return nil, err
		}
		val, err := marshalPlain(m.Value)
		if err != nil {
			return nil, err
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(val)
	}
	if inner := objectMembers(o.Extra); len(inner) > 0 {
		if len(o.Members) > 0 {
			b.WriteByte(',')
		}
		b.Write(inner)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// objectMembers returns the text between the braces of a JSON object.
func objectMembers(raw json.RawMessage) []byte {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) < 2 {
		return nil
	}
	return bytes.TrimSpace(trimmed[1 : len(trimmed)-1])
}

// marshalPlain writes v as JSON without escaping HTML characters.
func marshalPlain(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}
