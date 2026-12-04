// Package jsonstrict decodes request structs using exact JSON tag names.
package jsonstrict

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
)

// Decode rejects unknown or wrong-case keys, including nested struct members,
// and requires a single JSON value. Diagnostics never include submitted values.
func Decode(raw []byte, target any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if e := dec.Decode(target); e != nil {
		return errors.New("Invalid JSON object")
	}
	if e := dec.Decode(new(any)); e != io.EOF {
		return errors.New("Invalid JSON object")
	}
	return checkKeys(raw, reflect.TypeOf(target).Elem())
}

func checkKeys(raw []byte, typ reflect.Type) error {
	switch typ.Kind() {
	case reflect.Struct:
		var members map[string]json.RawMessage
		if e := json.Unmarshal(raw, &members); e != nil {
			return errors.New("Invalid JSON object")
		}
		fields := map[string]reflect.Type{}
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			name := strings.Split(field.Tag.Get("json"), ",")[0]
			if name != "" && name != "-" {
				fields[name] = field.Type
			}
		}
		for key, value := range members {
			field, ok := fields[key]
			if !ok {
				return errors.New("Invalid JSON property")
			}
			if e := checkKeys(value, field); e != nil {
				return e
			}
		}
	case reflect.Slice:
		if typ.Elem().Kind() != reflect.Struct {
			return nil
		}
		var items []json.RawMessage
		if e := json.Unmarshal(raw, &items); e != nil {
			return errors.New("Invalid JSON array")
		}
		for _, item := range items {
			if e := checkKeys(item, typ.Elem()); e != nil {
				return e
			}
		}
	}
	return nil
}
