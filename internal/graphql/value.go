package graphql

import (
	"fmt"
	"math"
	"strconv"
)

// enumLiteral is a bare name used where an enum is expected.
type enumLiteral string

// literalValue evaluates a written value. Variables are replaced with their
// coerced values. A variable that was not provided returns provided=false.
func literalValue(v Value, variables map[string]any) (out any, provided bool, err error) {
	switch x := v.(type) {
	case *Variable:
		val, ok := variables[x.Name]
		return val, ok, nil
	case *IntValue:
		n, err := strconv.ParseInt(x.Raw, 10, 64)
		if err != nil {
			return nil, false, fmt.Errorf("invalid Int value %q", x.Raw)
		}
		return n, true, nil
	case *FloatValue:
		f, err := strconv.ParseFloat(x.Raw, 64)
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return nil, false, fmt.Errorf("invalid Float value %q", x.Raw)
		}
		return f, true, nil
	case *StringValue:
		return x.Text, true, nil
	case *BooleanValue:
		return x.Value, true, nil
	case *NullValue:
		return nil, true, nil
	case *EnumValue:
		return enumLiteral(x.Name), true, nil
	case *ListValue:
		out := make([]any, 0, len(x.Values))
		for _, item := range x.Values {
			val, _, err := literalValue(item, variables)
			if err != nil {
				return nil, false, err
			}
			out = append(out, val)
		}
		return out, true, nil
	case *ObjectValue:
		obj := make(map[string]any, len(x.Fields))
		for _, f := range x.Fields {
			val, _, err := literalValue(f.Value, variables)
			if err != nil {
				return nil, false, err
			}
			obj[f.Name] = val
		}
		return obj, true, nil
	}
	return nil, false, fmt.Errorf("unsupported value")
}

// coerceInput converts a raw value (from a literal or a JSON variable) to the
// Go shape the type declares.
func coerceInput(ref *TypeRef, v any) (any, error) {
	if v == nil {
		if ref.NonNull {
			return nil, fmt.Errorf("expected a non-null value")
		}
		return nil, nil
	}
	if ref.NonNull {
		return coerceInput(ref.nullable(), v)
	}
	if ref.Elem != nil {
		if list, ok := v.([]any); ok {
			out := make([]any, len(list))
			for i, item := range list {
				coerced, err := coerceInput(ref.Elem, item)
				if err != nil {
					return nil, err
				}
				out[i] = coerced
			}
			return out, nil
		}
		// A single value is a one-item list.
		item, err := coerceInput(ref.Elem, v)
		if err != nil {
			return nil, err
		}
		return []any{item}, nil
	}
	switch t := ref.Named.(type) {
	case *Scalar:
		return t.Parse(v)
	case *Enum:
		var name string
		switch x := v.(type) {
		case enumLiteral:
			name = string(x)
		case string:
			name = x
		default:
			return nil, fmt.Errorf("%s cannot represent %v", t.Name(), v)
		}
		for _, val := range t.Values {
			if val.Name == name {
				return name, nil
			}
		}
		return nil, fmt.Errorf("%s has no value %q", t.Name(), name)
	case *InputObject:
		obj, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s expects an input object", t.Name())
		}
		for key := range obj {
			if t.Field(key) == nil {
				return nil, fmt.Errorf("unknown field %q on %s", key, t.Name())
			}
		}
		out := make(map[string]any, len(t.Fields))
		for _, f := range t.Fields {
			val, ok := obj[f.Name]
			if !ok {
				if f.HasDefault {
					out[f.Name] = f.Default
					continue
				}
				if f.Type.NonNull {
					return nil, fmt.Errorf("missing required field %q on %s", f.Name, t.Name())
				}
				continue
			}
			coerced, err := coerceInput(f.Type, val)
			if err != nil {
				return nil, err
			}
			out[f.Name] = coerced
		}
		return out, nil
	}
	return nil, fmt.Errorf("unsupported input type %s", ref.String())
}

// coerceArgument evaluates a written argument list against a field's
// definitions, applying defaults.
func coerceArgument(defs []*InputValueDef, written []*Argument, variables map[string]any) (map[string]any, error) {
	byName := make(map[string]*Argument, len(written))
	for _, a := range written {
		if _, dup := byName[a.Name]; dup {
			return nil, fmt.Errorf("duplicate argument %q", a.Name)
		}
		byName[a.Name] = a
	}
	for name := range byName {
		known := false
		for _, d := range defs {
			if d.Name == name {
				known = true
				break
			}
		}
		if !known {
			return nil, fmt.Errorf("unknown argument %q", name)
		}
	}
	out := make(map[string]any, len(defs))
	for _, d := range defs {
		arg, ok := byName[d.Name]
		if !ok {
			if d.HasDefault {
				out[d.Name] = d.Default
			} else if d.Type.NonNull {
				return nil, fmt.Errorf("missing required argument %q", d.Name)
			}
			continue
		}
		raw, provided, err := literalValue(arg.Value, variables)
		if err != nil {
			return nil, err
		}
		if !provided {
			if d.HasDefault {
				out[d.Name] = d.Default
				continue
			}
			if d.Type.NonNull {
				return nil, fmt.Errorf("argument %q has no value", d.Name)
			}
			continue
		}
		coerced, err := coerceInput(d.Type, raw)
		if err != nil {
			return nil, fmt.Errorf("argument %q: %w", d.Name, err)
		}
		out[d.Name] = coerced
	}
	return out, nil
}

// CoerceArguments is coerceArgument for the API layer: it reads the arguments
// of a selection the layer compiles before the executor reaches it.
func CoerceArguments(defs []*InputValueDef, written []*Argument, variables map[string]any) (map[string]any, error) {
	return coerceArgument(defs, written, variables)
}

func parseInt(v any) (any, error) {
	switch x := v.(type) {
	case int64:
		if x > math.MaxInt32 || x < math.MinInt32 {
			return nil, fmt.Errorf("Int out of range: %d", x)
		}
		return int(x), nil
	case int:
		return x, nil
	case float64:
		if x != math.Trunc(x) || x > math.MaxInt32 || x < math.MinInt32 {
			return nil, fmt.Errorf("Int cannot represent %v", v)
		}
		return int(x), nil
	}
	return nil, fmt.Errorf("Int cannot represent %v", v)
}

func parseFloat(v any) (any, error) {
	switch x := v.(type) {
	case float64:
		return x, nil
	case int64:
		return float64(x), nil
	case int:
		return float64(x), nil
	}
	return nil, fmt.Errorf("Float cannot represent %v", v)
}
