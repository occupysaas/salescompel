package graphql

import (
	"fmt"
	"strings"
	"sync"
)

// TypeKind is one of the introspection kinds, including the wrappers.
type TypeKind string

const (
	ScalarKind      TypeKind = "SCALAR"
	ObjectKind      TypeKind = "OBJECT"
	InterfaceKind   TypeKind = "INTERFACE"
	UnionKind       TypeKind = "UNION"
	EnumKind        TypeKind = "ENUM"
	InputObjectKind TypeKind = "INPUT_OBJECT"
	ListKind        TypeKind = "LIST"
	NonNullKind     TypeKind = "NON_NULL"
)

// Type is a named type in a schema.
type Type interface {
	Name() string
	Kind() TypeKind
}

// TypeRef is a written type: a named type, a list of another ref, or a
// non-null wrapper. Exactly one of Named and Elem is set.
type TypeRef struct {
	Named   Type
	Elem    *TypeRef
	NonNull bool
}

func Named(t Type) *TypeRef        { return &TypeRef{Named: t} }
func NonNull(t *TypeRef) *TypeRef  { return &TypeRef{Elem: t.Elem, Named: t.Named, NonNull: true} }
func ListOf(t *TypeRef) *TypeRef   { return &TypeRef{Elem: t} }
func (r *TypeRef) IsList() bool    { return r.Elem != nil }
func (r *TypeRef) IsNonNull() bool { return r.NonNull }
func (r *TypeRef) nullable() *TypeRef {
	c := *r
	c.NonNull = false
	return &c
}

func (r *TypeRef) String() string {
	inner := ""
	if r.Elem != nil {
		inner = "[" + r.Elem.String() + "]"
	} else if r.Named != nil {
		inner = r.Named.Name()
	}
	if r.NonNull {
		return inner + "!"
	}
	return inner
}

// namedType returns the innermost named type.
func (r *TypeRef) namedType() Type {
	for r.Elem != nil {
		r = r.Elem
	}
	return r.Named
}

// Resolver computes one field. source is the parent value (nil at the root,
// a map for object results). args are coerced input arguments.
type Resolver func(ctx *Context, source any, args map[string]any, selections []Selection) (any, error)

// FieldDef is one field of an object or interface.
type FieldDef struct {
	Name        string
	Description string
	Type        *TypeRef
	Args        []*InputValueDef
	Resolve     Resolver
	Deprecated  bool
}

// Arg returns the argument definition with the given name, or nil.
func (f *FieldDef) Arg(name string) *InputValueDef {
	for _, a := range f.Args {
		if a.Name == name {
			return a
		}
	}
	return nil
}

// InputValueDef is an argument or input-object field.
type InputValueDef struct {
	Name        string
	Description string
	Type        *TypeRef
	Default     any
	HasDefault  bool
	Deprecated  bool
}

// Scalar is a leaf type with its value conversion.
type Scalar struct {
	Named       string
	Description string
	Serialize   func(any) any
	Parse       func(any) (any, error)
}

func (s *Scalar) Name() string   { return s.Named }
func (s *Scalar) Kind() TypeKind { return ScalarKind }

// Object is an object type with ordered fields.
type Object struct {
	Named       string
	Description string
	Fields      []*FieldDef
	FieldIndex  map[string]*FieldDef
}

func (o *Object) Name() string   { return o.Named }
func (o *Object) Kind() TypeKind { return ObjectKind }

// Field looks up a field by name.
func (o *Object) Field(name string) *FieldDef {
	if o.FieldIndex != nil {
		return o.FieldIndex[name]
	}
	for _, f := range o.Fields {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// AddField appends a field, replacing one with the same name.
func (o *Object) AddField(f *FieldDef) {
	if o.FieldIndex == nil {
		o.FieldIndex = map[string]*FieldDef{}
		for i, old := range o.Fields {
			o.FieldIndex[old.Name] = old
			_ = i
		}
	}
	if old, ok := o.FieldIndex[f.Name]; ok {
		for i := range o.Fields {
			if o.Fields[i] == old {
				o.Fields[i] = f
				break
			}
		}
	} else {
		o.Fields = append(o.Fields, f)
	}
	o.FieldIndex[f.Name] = f
}

// Enum is a leaf type with a fixed set of names.
type Enum struct {
	Named       string
	Description string
	Values      []*EnumValueDef
}

func (e *Enum) Name() string   { return e.Named }
func (e *Enum) Kind() TypeKind { return EnumKind }

// EnumValueDef is one enum member.
type EnumValueDef struct {
	Name        string
	Description string
	Deprecated  bool
}

// InputObject is an input type with ordered fields.
type InputObject struct {
	Named       string
	Description string
	Fields      []*InputValueDef
	FieldIndex  map[string]*InputValueDef
}

func (o *InputObject) Name() string   { return o.Named }
func (o *InputObject) Kind() TypeKind { return InputObjectKind }

// Field looks up an input field by name.
func (o *InputObject) Field(name string) *InputValueDef {
	if o.FieldIndex != nil {
		return o.FieldIndex[name]
	}
	for _, f := range o.Fields {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// DirectiveDef is one directive the schema declares.
type DirectiveDef struct {
	Name        string
	Description string
	Locations   []string
	Args        []*InputValueDef
	Repeatable  bool
}

// Schema is one executable schema.
type Schema struct {
	Query        *Object
	Mutation     *Object
	Subscription *Object
	types        map[string]Type
	order        []Type
	directives   []*DirectiveDef
	// introOnce registers the introspection types once, even when concurrent
	// requests share a cached schema.
	introOnce sync.Once
}

// NewSchema starts an empty schema with the built-in scalars and directives.
func NewSchema() *Schema {
	s := &Schema{types: map[string]Type{}}
	for _, t := range []Type{StringScalar, IntScalar, FloatScalar, BooleanScalar, IDScalar} {
		s.AddType(t)
	}
	s.directives = []*DirectiveDef{
		{Name: "skip", Description: "Skips this field when if is true.",
			Locations: []string{"FIELD", "FRAGMENT_SPREAD", "INLINE_FRAGMENT"},
			Args:      []*InputValueDef{argDef("if", NonNull(Named(BooleanScalar)))}},
		{Name: "include", Description: "Includes this field only when if is true.",
			Locations: []string{"FIELD", "FRAGMENT_SPREAD", "INLINE_FRAGMENT"},
			Args:      []*InputValueDef{argDef("if", NonNull(Named(BooleanScalar)))}},
		{Name: "deprecated", Description: "Marks a field or enum value deprecated.",
			Locations: []string{"FIELD_DEFINITION", "ENUM_VALUE"},
			Args:      []*InputValueDef{{Name: "reason", Type: Named(StringScalar), Default: "No longer supported", HasDefault: true}}},
	}
	return s
}

func argDef(name string, ref *TypeRef) *InputValueDef {
	return &InputValueDef{Name: name, Type: ref}
}

// AddType registers a named type.
func (s *Schema) AddType(t Type) {
	if _, ok := s.types[t.Name()]; ok {
		return
	}
	s.types[t.Name()] = t
	s.order = append(s.order, t)
}

// Type looks a named type up.
func (s *Schema) Type(name string) Type { return s.types[name] }

// Types returns every named type in registration order.
func (s *Schema) Types() []Type { return s.order }

// Directives returns the declared directives.
func (s *Schema) Directives() []*DirectiveDef { return s.directives }

// SetQuery sets the root query type.
func (s *Schema) SetQuery(o *Object) {
	s.Query = o
	s.AddType(o)
}

var (
	// StringScalar is GraphQL's String.
	StringScalar = &Scalar{Named: "String", Description: "A UTF-8 text value.",
		Serialize: func(v any) any { return fmt.Sprint(v) },
		Parse:     parseString}
	// IntScalar is GraphQL's Int (a 32-bit signed integer).
	IntScalar = &Scalar{Named: "Int", Description: "A signed 32-bit integer.",
		Serialize: func(v any) any { return v },
		Parse:     parseInt}
	// FloatScalar is GraphQL's Float.
	FloatScalar = &Scalar{Named: "Float", Description: "A double-precision number.",
		Serialize: func(v any) any { return v },
		Parse:     parseFloat}
	// BooleanScalar is GraphQL's Boolean.
	BooleanScalar = &Scalar{Named: "Boolean", Description: "true or false.",
		Serialize: func(v any) any { return v },
		Parse:     parseBoolean}
	// IDScalar is GraphQL's ID, a string or integer identifier.
	IDScalar = &Scalar{Named: "ID", Description: "A unique identifier.",
		Serialize: func(v any) any { return fmt.Sprint(v) },
		Parse:     parseID}
)

func parseString(v any) (any, error) {
	s, ok := v.(string)
	if !ok {
		return nil, fmt.Errorf("String cannot represent %v", v)
	}
	return s, nil
}

func parseID(v any) (any, error) {
	switch x := v.(type) {
	case string:
		return x, nil
	case int, int64, float64:
		return fmt.Sprint(x), nil
	}
	return nil, fmt.Errorf("ID cannot represent %v", v)
}

func parseBoolean(v any) (any, error) {
	b, ok := v.(bool)
	if !ok {
		return nil, fmt.Errorf("Boolean cannot represent %v", v)
	}
	return b, nil
}

// TypeName renders a schema type name for tests and messages.
func TypeName(t Type) string {
	if t == nil {
		return ""
	}
	return strings.TrimSpace(t.Name())
}
