package extsvc

import (
	"math/big"
	"strconv"
	"strings"

	"salescompel/internal/openapi"
)

// Kind is the flow kind of a value.
type Kind string

// The kinds of the spec's data type table.
const (
	KindString   Kind = "String"
	KindDate     Kind = "Date"
	KindDateTime Kind = "DateTime"
	KindNumber   Kind = "Number"
	KindBoolean  Kind = "Boolean"
	KindObject   Kind = "Object"
)

// ScaleAny is the Scale of a Number of any scale (OpenAPI number); an
// integer is a Number of scale 0.
const ScaleAny = -1

// DataType is the flow type of an input, output or field. A list sets only
// List and Elem; every other type sets Kind, and Scale for a Number or
// Object for an Apex-defined type.
type DataType struct {
	Kind Kind
	// Scale is 0 for an integer and ScaleAny for a number.
	Scale int
	// Object is the Apex-defined type name of an object.
	Object string
	// List marks a collection of Elem.
	List bool
	Elem *DataType
	// NestedArray marks a list whose element is a list, which a flow can't
	// hold as a field (S5): kept, never a blocker (D105-04).
	NestedArray bool
}

// nested reports whether d holds a list of lists anywhere.
func (d DataType) nested() bool {
	return d.NestedArray || (d.Elem != nil && d.Elem.nested())
}

// Type is an Apex-defined type: the fields of an object schema, and the map
// field "properties" when the schema has typed additionalProperties (S10).
type Type struct {
	Name   string
	Fields []Field
	// Map is the type of the values of the map field "properties"; nil when
	// the schema has none.
	Map *DataType
	// NestedArray marks a type with a field of a nested anonymous array type.
	NestedArray bool
}

// Field is one property of a Type.
type Field struct {
	// Name is the wire name, FlowName the encoded name (S8).
	Name, FlowName string
	Type           DataType
	Required       bool
	// Default is a string, a *big.Rat, a bool or nil (S10).
	Default any
}

// maxSchemaDepth bounds the nesting the model follows into a schema; a
// deeper place is treated as untyped.
const maxSchemaDepth = 128

// maxRefHops bounds a chain of references.
const maxRefHops = 64

// schemaType returns the type of a schema: its "type", or the one type
// besides "null" of a type array; "" for none.
func schemaType(s *node) string {
	t := get(s, "type")
	if t == nil {
		return ""
	}
	switch t.Kind {
	case openapi.KindString:
		return t.Text
	case openapi.KindArray:
		found := ""
		for _, item := range t.Items {
			switch {
			case item.Kind != openapi.KindString:
				return ""
			case item.Text == "null":
			case found != "":
				return ""
			default:
				found = item.Text
			}
		}
		return found
	}
	return ""
}

// follow returns the schema a reference chain from s ends at, or nil.
func (b *builder) follow(s *node) *node {
	for hops := 0; isMap(s); hops++ {
		ref, ok := str(s, "$ref")
		if !ok {
			return s
		}
		if hops == maxRefHops {
			return nil
		}
		s = b.res.Resolve(ref)
	}
	return nil
}

// dataType returns the flow type of schema s, whose inline object, if any,
// takes the type name name; false when s has no type the model knows.
func (b *builder) dataType(s *node, name string, depth int) (DataType, bool) {
	if !isMap(s) || depth > maxSchemaDepth {
		return DataType{}, false
	}
	if b.budget <= 0 {
		b.exhausted = true
		return DataType{}, false
	}
	b.budget--
	if ref, ok := str(s, "$ref"); ok {
		target := b.res.Resolve(ref)
		if !isMap(target) {
			return DataType{}, false
		}
		if x, ok := b.named[target]; ok {
			if schemaType(target) == "object" {
				return DataType{Kind: KindObject, Object: b.namedType(x, target)}, true
			}
			if b.visiting[target] {
				return DataType{}, false
			}
			b.visiting[target] = true
			defer delete(b.visiting, target)
			return b.dataType(target, b.typeName(encodeName(x)), depth+1)
		}
		return b.dataType(target, name, depth+1)
	}
	switch schemaType(s) {
	case "string":
		switch f, _ := str(s, "format"); f {
		case "date":
			return DataType{Kind: KindDate}, true
		case "date-time":
			return DataType{Kind: KindDateTime}, true
		}
		return DataType{Kind: KindString}, true
	case "integer":
		return DataType{Kind: KindNumber}, true
	case "number":
		return DataType{Kind: KindNumber, Scale: ScaleAny}, true
	case "boolean":
		return DataType{Kind: KindBoolean}, true
	case "array":
		elem, ok := b.dataType(get(s, "items"), name, depth+1)
		if !ok {
			return DataType{}, false
		}
		return DataType{List: true, Elem: &elem, NestedArray: elem.List}, true
	case "object":
		return DataType{Kind: KindObject, Object: b.objectType(s, name, depth)}, true
	}
	return DataType{}, false
}

// namedType returns the type name of the named object schema x, building
// its type once.
func (b *builder) namedType(x string, s *node) string {
	return b.objectType(s, b.typeName(encodeName(x)), 0)
}

// objectType builds the type name of the object schema s once and returns
// the name. One schema reached again under the same name is the same type.
// A name over 255 characters blocks s (type-name-length); a name that equals
// another schema's ignoring case, as Apex class names do, blocks s once
// (type-name) and builds nothing.
func (b *builder) objectType(s *node, name string, depth int) string {
	lower := strings.ToLower(name)
	if owner, ok := b.owners[lower]; ok {
		if owner != s && !b.clashed[s] {
			b.clashed[s] = true
			b.block(openapi.CodeTypeName, s)
		}
		return name
	}
	b.owners[lower] = s
	ty := &Type{Name: name}
	b.m.Types[name] = ty
	if tooLong(name) {
		b.block(openapi.CodeTypeNameLength, s)
	}
	required := stringSet(get(s, "required"))
	if props := get(s, "properties"); isMap(props) {
		outer := entries(get(s, "default"))
		names := make(map[string]bool, len(props.Keys))
		for i, key := range props.Keys {
			flow := encodeName(key)
			ps := props.Values[i]
			dt, ok := b.dataType(ps, name+"_"+flow, depth+1)
			if !ok {
				continue
			}
			if lower := strings.ToLower(flow); names[lower] {
				b.block(openapi.CodePropertyName, ps)
				continue
			} else {
				names[lower] = true
			}
			ty.Fields = append(ty.Fields, Field{
				Name: key, FlowName: flow, Type: dt, Required: required[key],
				Default: b.defaultOf(ps, dt, outer[key]),
			})
			if dt.nested() {
				ty.NestedArray = true
			}
		}
	}
	switch ap := get(s, "additionalProperties"); {
	case ap == nil, ap.Kind == openapi.KindBool && ap.Text == "false":
	case isMap(ap):
		if dt, ok := b.dataType(ap, name+"_properties", depth+1); ok {
			ty.Map = &dt
			if dt.nested() {
				ty.NestedArray = true
			}
			break
		}
		b.warn("additional-properties", ap)
	default:
		b.warn("additional-properties", ap)
	}
	return name
}

// entries returns the values of the map n by key, the first of each: a
// lookup for each property of a schema would scan n each time. Nil for
// anything but a map.
func entries(n *node) map[string]*node {
	if !isMap(n) {
		return nil
	}
	out := make(map[string]*node, len(n.Keys))
	for i, key := range n.Keys {
		if _, ok := out[key]; !ok {
			out[key] = n.Values[i]
		}
	}
	return out
}

// stringSet returns the strings of the array n as a set.
func stringSet(n *node) map[string]bool {
	set := make(map[string]bool)
	if isArray(n) {
		for _, item := range n.Items {
			if item.Kind == openapi.KindString {
				set[item.Text] = true
			}
		}
	}
	return set
}

// defaultOf returns the default of a property or parameter schema s of type
// dt (S10): for 3.0 the outermost default (outer, the enclosing object's
// default for this property, when there is one), for 2.0 the property's
// own; a default whose JSON type doesn't match dt is dropped, and an integer
// default counts only when the schema has format int32 or int64.
func (b *builder) defaultOf(s *node, dt DataType, outer *node) any {
	if dt.List || dt.Kind == KindObject || dt.Kind == "" {
		return nil
	}
	prim := b.follow(s)
	v := outer
	if b.v2 || v == nil {
		v = get(prim, "default")
	}
	if v == nil {
		return nil
	}
	switch dt.Kind {
	case KindString, KindDate, KindDateTime:
		if v.Kind == openapi.KindString {
			return v.Text
		}
	case KindBoolean:
		if v.Kind == openapi.KindBool {
			return v.Text == "true"
		}
	case KindNumber:
		if v.Kind != openapi.KindNumber {
			return nil
		}
		r := parseNumber(v.Text)
		if r == nil {
			return nil
		}
		if dt.Scale == 0 {
			if f, _ := str(prim, "format"); (f != "int32" && f != "int64") || !r.IsInt() {
				return nil
			}
		}
		return r
	}
	return nil
}

// maxExponent bounds the exponent of a default number, so a damaged document
// can't make parsing it allocate without bound.
const maxExponent = 400

// maxDigits bounds the digits of a number before its exponent, leading and
// trailing zeros included, as each one grows the fraction.
const maxDigits = 100

// parseNumber returns the JSON number text as a fraction, or nil. The
// exponent and the digits are bounded first: big.Rat's parsing time grows
// with the square of the digits, and a default is parsed on every build.
func parseNumber(text string) *big.Rat {
	mantissa := text
	if i := strings.IndexAny(text, "eE"); i >= 0 {
		exp, err := strconv.Atoi(strings.TrimPrefix(text[i+1:], "+"))
		if err != nil || exp > maxExponent || exp < -maxExponent {
			return nil
		}
		mantissa = text[:i]
	}
	if digits := len(mantissa) - strings.Count(mantissa, ".") - strings.Count(mantissa, "-") - strings.Count(mantissa, "+"); digits > maxDigits {
		return nil
	}
	r, ok := new(big.Rat).SetString(text)
	if !ok {
		return nil
	}
	return r
}
