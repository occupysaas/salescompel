package value

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"reflect"
	"time"
)

// Encode writes the interview representation. Unlike Wire, it preserves a
// number's exact fraction and a timestamp's fractional seconds.
func (v Value) Encode() ([]byte, error) {
	data := v.data
	switch x := data.(type) {
	case *big.Rat:
		data = x.RatString()
	case record:
		data = encodeRecordField(x.fields)
	case *apexValue:
		fields, err := x.encode()
		if err != nil {
			return nil, err
		}
		data = fields
	case collection:
		items := make([]json.RawMessage, len(x.items()))
		for j, item := range x.items() {
			raw, err := item.Encode()
			if err != nil {
				return nil, err
			}
			items[j] = raw
		}
		data = items
	}
	return json.Marshal(struct {
		Type Type
		Data any
	}{v.typ, data})
}

func Decode(raw []byte) (Value, error) {
	var stored struct {
		Type *Type
		Data json.RawMessage
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return Value{}, err
	}
	if stored.Type == nil || stored.Type.Kind < KString || stored.Type.Kind > KApex || stored.Data == nil {
		return Value{}, fmt.Errorf("invalid stored flow value")
	}
	t, data := *stored.Type, stored.Data
	if bytes.Equal(data, []byte("null")) {
		return Null(t), nil
	}
	if t.Collection {
		var encoded []json.RawMessage
		if err := json.Unmarshal(data, &encoded); err != nil {
			return Value{}, err
		}
		items := make([]Value, len(encoded))
		for j, raw := range encoded {
			item, err := Decode(raw)
			if err != nil {
				return Value{}, err
			}
			items[j] = item
		}
		return List(t, items), nil
	}
	switch {
	case t.Kind == KApex:
		return decodeApex(t, data)
	case t.Kind == KRecord:
		var fields map[string]any
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		if err := dec.Decode(&fields); err != nil {
			return Value{}, err
		}
		if _, err := decodeRecordField(fields); err != nil {
			return Value{}, err
		}
		return Value{t, record{fields, jsonSize(fields)}}, nil
	case t.numeric():
		var fraction string
		if err := json.Unmarshal(data, &fraction); err != nil {
			return Value{}, err
		}
		n, ok := new(big.Rat).SetString(fraction)
		if !ok {
			return Value{}, fmt.Errorf("invalid stored fraction")
		}
		return Value{t, n}, nil
	case t.Kind == KDate:
		// Date arithmetic can produce calendar dates outside the input range.
		var date string
		if err := json.Unmarshal(data, &date); err != nil {
			return Value{}, err
		}
		return Value{t, date}, nil
	case t.Kind == KDateTime:
		var instant time.Time
		if err := json.Unmarshal(data, &instant); err != nil {
			return Value{}, err
		}
		return Value{t, instant.UTC()}, nil
	default:
		v, problem := FromJSON(t, "stored value", data)
		if problem != nil {
			return Value{}, problem
		}
		v.typ = t
		return v, nil
	}
}

// A record's fields are JSON, but record equality also observes the concrete
// type of each number. Tag numeric leaves and arrays to keep them distinct.
// Ordinary object keys and text are always data, including tag-like strings.
func encodeRecordField(field any) any {
	switch x := field.(type) {
	case map[string]any:
		fields := make(map[string]any, len(x))
		for key, v := range x {
			fields[key] = encodeRecordField(v)
		}
		return fields
	case []any:
		items := []any{"array"}
		for _, v := range x {
			items = append(items, encodeRecordField(v))
		}
		return items
	case json.Number:
		return [2]any{"decimal", string(x)}
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return [2]any{reflect.TypeOf(x).Name(), x}
	default:
		return x
	}
}

var recordNumberTypes = map[string]any{
	"int": int(0), "int8": int8(0), "int16": int16(0), "int32": int32(0), "int64": int64(0),
	"uint": uint(0), "uint8": uint8(0), "uint16": uint16(0), "uint32": uint32(0), "uint64": uint64(0),
	"float32": float32(0), "float64": float64(0),
}

func decodeRecordField(field any) (any, error) {
	switch x := field.(type) {
	case map[string]any:
		for key, raw := range x {
			v, err := decodeRecordField(raw)
			if err != nil {
				return nil, err
			}
			x[key] = v
		}
	case []any:
		if len(x) == 0 {
			break
		}
		tag, _ := x[0].(string)
		if tag == "array" {
			items := x[1:]
			for j, raw := range items {
				v, err := decodeRecordField(raw)
				if err != nil {
					return nil, err
				}
				items[j] = v
			}
			return items, nil
		}
		if len(x) == 2 {
			if s, ok := x[1].(string); tag == "decimal" && ok {
				return json.Number(s), nil
			}
			if n, ok := x[1].(json.Number); ok && recordNumberTypes[tag] != nil {
				ptr := reflect.New(reflect.TypeOf(recordNumberTypes[tag]))
				if err := json.Unmarshal([]byte(n), ptr.Interface()); err != nil {
					return nil, err
				}
				return ptr.Elem().Interface(), nil
			}
		}
		return nil, fmt.Errorf("invalid stored record field")
	}
	return field, nil
}
