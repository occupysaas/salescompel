package graphql

import (
	"fmt"
	"strconv"
	"strings"
)

// ensureIntrospection registers the __Schema types and the __schema/__type
// root fields once per schema. A cached schema is shared by concurrent
// requests, so the registration runs under a Once.
func (s *Schema) ensureIntrospection() {
	s.introOnce.Do(s.addIntrospection)
}

func (s *Schema) addIntrospection() {
	if s.Type("__Schema") != nil {
		return
	}
	for _, t := range introspectionTypes() {
		s.AddType(t)
	}
	s.Query.AddField(&FieldDef{Name: "__schema", Type: NonNull(Named(s.Type("__Schema").(*Object))),
		Resolve: func(ctx *Context, _ any, _ map[string]any, selections []Selection) (any, error) {
			return ctx.Schema, nil
		}})
	s.Query.AddField(&FieldDef{Name: "__type", Type: Named(s.Type("__Type").(*Object)),
		Args: []*InputValueDef{argDef("name", NonNull(Named(StringScalar)))},
		Resolve: func(ctx *Context, _ any, args map[string]any, selections []Selection) (any, error) {
			t, _ := args["name"].(string)
			if ctx.Schema.Type(t) == nil {
				return nil, nil
			}
			return Named(ctx.Schema.Type(t)), nil
		}})
}

// kindOf reports the introspection kind of a type reference.
func kindOf(ref *TypeRef) TypeKind {
	if ref.NonNull {
		return NonNullKind
	}
	if ref.Elem != nil {
		return ListKind
	}
	return ref.Named.Kind()
}

func describeNamed(t Type) string {
	switch x := t.(type) {
	case *Scalar:
		return x.Description
	case *Object:
		return x.Description
	case *Enum:
		return x.Description
	case *InputObject:
		return x.Description
	}
	return ""
}

// printValue renders a default value in GraphQL literal syntax.
func printValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return strconv.Quote(x)
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			parts[i] = printValue(item)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sortStrings(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = k + ": " + printValue(x[k])
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return fmt.Sprint(v)
}

func sortStrings(items []string) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j] < items[j-1]; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

// introspectionTypes builds the standard introspection type definitions.
// Resolvers receive *TypeRef, *fieldValue, *inputValue or *enumValue as
// source values.
func introspectionTypes() []Type {
	typeKind := &Enum{Named: "__TypeKind", Values: []*EnumValueDef{
		{Name: "SCALAR"}, {Name: "OBJECT"}, {Name: "INTERFACE"}, {Name: "UNION"},
		{Name: "ENUM"}, {Name: "INPUT_OBJECT"}, {Name: "LIST"}, {Name: "NON_NULL"},
	}}
	dirLoc := &Enum{Named: "__DirectiveLocation", Values: []*EnumValueDef{
		{Name: "QUERY"}, {Name: "MUTATION"}, {Name: "SUBSCRIPTION"}, {Name: "FIELD"},
		{Name: "FRAGMENT_DEFINITION"}, {Name: "FRAGMENT_SPREAD"}, {Name: "INLINE_FRAGMENT"},
		{Name: "VARIABLE_DEFINITION"}, {Name: "SCHEMA"}, {Name: "SCALAR"}, {Name: "OBJECT"},
		{Name: "FIELD_DEFINITION"}, {Name: "ARGUMENT_DEFINITION"}, {Name: "INTERFACE"},
		{Name: "UNION"}, {Name: "ENUM"}, {Name: "ENUM_VALUE"}, {Name: "INPUT_OBJECT"},
		{Name: "INPUT_FIELD_DEFINITION"},
	}}
	boolArg := func(name string, def bool) *InputValueDef {
		return &InputValueDef{Name: name, Type: Named(BooleanScalar), Default: def, HasDefault: true}
	}
	typeType := &Object{Named: "__Type"}
	fieldType := &Object{Named: "__Field"}
	inputValueType := &Object{Named: "__InputValue"}
	enumValueType := &Object{Named: "__EnumValue"}
	directiveType := &Object{Named: "__Directive"}
	schemaType := &Object{Named: "__Schema"}

	schemaType.Fields = []*FieldDef{
		{Name: "description", Type: Named(StringScalar), Resolve: func(*Context, any, map[string]any, []Selection) (any, error) { return nil, nil }},
		{Name: "types", Type: NonNull(ListOf(NonNull(Named(typeType)))), Resolve: func(ctx *Context, _ any, _ map[string]any, selections []Selection) (any, error) {
			out := make([]any, len(ctx.Schema.Types()))
			for i, t := range ctx.Schema.Types() {
				out[i] = Named(t)
			}
			return out, nil
		}},
		{Name: "queryType", Type: NonNull(Named(typeType)), Resolve: func(ctx *Context, _ any, _ map[string]any, selections []Selection) (any, error) {
			return Named(ctx.Schema.Query), nil
		}},
		{Name: "mutationType", Type: Named(typeType), Resolve: func(ctx *Context, _ any, _ map[string]any, selections []Selection) (any, error) {
			if ctx.Schema.Mutation == nil {
				return nil, nil
			}
			return Named(ctx.Schema.Mutation), nil
		}},
		{Name: "subscriptionType", Type: Named(typeType), Resolve: func(*Context, any, map[string]any, []Selection) (any, error) { return nil, nil }},
		{Name: "directives", Type: NonNull(ListOf(NonNull(Named(directiveType)))), Resolve: func(ctx *Context, _ any, _ map[string]any, selections []Selection) (any, error) {
			out := make([]any, len(ctx.Schema.Directives()))
			for i, d := range ctx.Schema.Directives() {
				out[i] = d
			}
			return out, nil
		}},
	}

	typeType.Fields = []*FieldDef{
		{Name: "kind", Type: NonNull(Named(typeKind)), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			return string(kindOf(src.(*TypeRef))), nil
		}},
		{Name: "name", Type: Named(StringScalar), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			ref := src.(*TypeRef)
			if ref.NonNull || ref.Elem != nil {
				return nil, nil
			}
			return ref.Named.Name(), nil
		}},
		{Name: "description", Type: Named(StringScalar), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			ref := src.(*TypeRef)
			if ref.NonNull || ref.Elem != nil {
				return nil, nil
			}
			return describeNamed(ref.Named), nil
		}},
		{Name: "specifiedByURL", Type: Named(StringScalar), Resolve: func(*Context, any, map[string]any, []Selection) (any, error) { return nil, nil }},
		{Name: "fields", Type: ListOf(NonNull(Named(fieldType))), Args: []*InputValueDef{boolArg("includeDeprecated", false)},
			Resolve: func(_ *Context, src any, args map[string]any, selections []Selection) (any, error) {
				ref := src.(*TypeRef)
				if ref.NonNull || ref.Elem != nil {
					return nil, nil
				}
				obj, ok := ref.Named.(*Object)
				if !ok {
					return nil, nil
				}
				include := args["includeDeprecated"] == true
				var out []any
				for _, f := range obj.Fields {
					if f.Deprecated && !include {
						continue
					}
					out = append(out, &fieldValue{field: f})
				}
				return out, nil
			}},
		{Name: "interfaces", Type: ListOf(NonNull(Named(typeType))), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			ref := src.(*TypeRef)
			if ref.NonNull || ref.Elem != nil {
				return nil, nil
			}
			if _, ok := ref.Named.(*Object); ok {
				return []any{}, nil
			}
			return nil, nil
		}},
		{Name: "possibleTypes", Type: ListOf(NonNull(Named(typeType))), Resolve: func(*Context, any, map[string]any, []Selection) (any, error) { return nil, nil }},
		{Name: "enumValues", Type: ListOf(NonNull(Named(enumValueType))), Args: []*InputValueDef{boolArg("includeDeprecated", false)},
			Resolve: func(_ *Context, src any, args map[string]any, selections []Selection) (any, error) {
				ref := src.(*TypeRef)
				if ref.NonNull || ref.Elem != nil {
					return nil, nil
				}
				enum, ok := ref.Named.(*Enum)
				if !ok {
					return nil, nil
				}
				include := args["includeDeprecated"] == true
				var out []any
				for _, v := range enum.Values {
					if v.Deprecated && !include {
						continue
					}
					out = append(out, v)
				}
				return out, nil
			}},
		{Name: "inputFields", Type: ListOf(NonNull(Named(inputValueType))),
			Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
				ref := src.(*TypeRef)
				if ref.NonNull || ref.Elem != nil {
					return nil, nil
				}
				in, ok := ref.Named.(*InputObject)
				if !ok {
					return nil, nil
				}
				out := make([]any, len(in.Fields))
				for i, f := range in.Fields {
					out[i] = &inputValue{def: f}
				}
				return out, nil
			}},
		{Name: "ofType", Type: Named(typeType), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			ref := src.(*TypeRef)
			if !ref.NonNull && ref.Elem == nil {
				return nil, nil
			}
			if ref.NonNull {
				return ref.nullable(), nil
			}
			return ref.Elem, nil
		}},
	}

	fieldType.Fields = []*FieldDef{
		{Name: "name", Type: NonNull(Named(StringScalar)), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			return src.(*fieldValue).field.Name, nil
		}},
		{Name: "description", Type: Named(StringScalar), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			return src.(*fieldValue).field.Description, nil
		}},
		{Name: "args", Type: NonNull(ListOf(NonNull(Named(inputValueType)))), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			args := src.(*fieldValue).field.Args
			out := make([]any, len(args))
			for i, a := range args {
				out[i] = &inputValue{def: a}
			}
			return out, nil
		}},
		{Name: "type", Type: NonNull(Named(typeType)), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			return src.(*fieldValue).field.Type, nil
		}},
		{Name: "isDeprecated", Type: NonNull(Named(BooleanScalar)), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			return src.(*fieldValue).field.Deprecated, nil
		}},
		{Name: "deprecationReason", Type: Named(StringScalar), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			if src.(*fieldValue).field.Deprecated {
				return "No longer supported", nil
			}
			return nil, nil
		}},
	}

	inputValueType.Fields = []*FieldDef{
		{Name: "name", Type: NonNull(Named(StringScalar)), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			return src.(*inputValue).def.Name, nil
		}},
		{Name: "description", Type: Named(StringScalar), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			return src.(*inputValue).def.Description, nil
		}},
		{Name: "type", Type: NonNull(Named(typeType)), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			return src.(*inputValue).def.Type, nil
		}},
		{Name: "defaultValue", Type: Named(StringScalar), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			d := src.(*inputValue).def
			if !d.HasDefault {
				return nil, nil
			}
			return printValue(d.Default), nil
		}},
	}

	enumValueType.Fields = []*FieldDef{
		{Name: "name", Type: NonNull(Named(StringScalar)), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			return src.(*EnumValueDef).Name, nil
		}},
		{Name: "description", Type: Named(StringScalar), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			return src.(*EnumValueDef).Description, nil
		}},
		{Name: "isDeprecated", Type: NonNull(Named(BooleanScalar)), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			return src.(*EnumValueDef).Deprecated, nil
		}},
		{Name: "deprecationReason", Type: Named(StringScalar), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			if src.(*EnumValueDef).Deprecated {
				return "No longer supported", nil
			}
			return nil, nil
		}},
	}

	directiveType.Fields = []*FieldDef{
		{Name: "name", Type: NonNull(Named(StringScalar)), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			return src.(*DirectiveDef).Name, nil
		}},
		{Name: "description", Type: Named(StringScalar), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			return src.(*DirectiveDef).Description, nil
		}},
		{Name: "isRepeatable", Type: NonNull(Named(BooleanScalar)), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			return src.(*DirectiveDef).Repeatable, nil
		}},
		{Name: "locations", Type: NonNull(ListOf(NonNull(Named(dirLoc)))), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			out := make([]any, len(src.(*DirectiveDef).Locations))
			for i, l := range src.(*DirectiveDef).Locations {
				out[i] = l
			}
			return out, nil
		}},
		{Name: "args", Type: NonNull(ListOf(NonNull(Named(inputValueType)))), Resolve: func(_ *Context, src any, _ map[string]any, selections []Selection) (any, error) {
			args := src.(*DirectiveDef).Args
			out := make([]any, len(args))
			for i, a := range args {
				out[i] = &inputValue{def: a}
			}
			return out, nil
		}},
	}

	return []Type{typeKind, dirLoc, schemaType, typeType, fieldType, inputValueType, enumValueType, directiveType}
}

type fieldValue struct {
	field *FieldDef
}

type inputValue struct {
	def *InputValueDef
}
