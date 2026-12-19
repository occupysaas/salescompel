package value

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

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
