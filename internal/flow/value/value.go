// Package value represents typed resources and operands in a flow interview.
package value

import (
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"time"

	"salescompel/internal/fieldtype"
)

type Kind int

const (
	KString Kind = iota
	KNumber
	KCurrency
	KBoolean
	KDate
	KDateTime
	KPicklist
	KMultipicklist
	KRecord
	// KApex is an Apex-defined value (apex.go); Type.Object is its class name.
	KApex
)

type Type struct {
	Kind       Kind
	Collection bool
	Object     string
	Scale      int
}

func (t Type) element() Type { t.Collection = false; return t }
func (t Type) numeric() bool { return t.Kind == KNumber || t.Kind == KCurrency }
func (t Type) textual() bool {
	return t.Kind == KString || t.Kind == KPicklist || t.Kind == KMultipicklist
}
func (t Type) accepts(u Type) bool {
	if t.Collection != u.Collection {
		return false
	}
	if t.Kind == KRecord && u.Kind == KRecord {
		return t.Object == u.Object
	}
	// Apex class names are unique ignoring case.
	if t.Kind == KApex && u.Kind == KApex {
		return strings.EqualFold(t.Object, u.Object)
	}
	return t.Kind == u.Kind || t.numeric() && u.numeric() || t.textual() && u.textual()
}

type Value struct {
	typ  Type
	data any
}

func Null(t Type) Value          { return Value{typ: t} }
func (v Value) IsNull() bool     { return v.data == nil }
func Text(s string) Value        { return Value{Type{Kind: KString}, s} }
func Bool(b bool) Value          { return Value{Type{Kind: KBoolean}, b} }
func Date(s string) Value        { return Value{Type{Kind: KDate}, s} }
func DateTime(t time.Time) Value { return Value{Type{Kind: KDateTime}, t.UTC()} }

var decimalSyntax = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

func decimal(s string) (*big.Rat, bool) {
	if !decimalSyntax.MatchString(s) {
		return nil, false
	}
	return new(big.Rat).SetString(s)
}

// ParseNumber reads a flow decimal literal without rounding it.
func ParseNumber(s string) (Value, bool) {
	n, ok := decimal(s)
	if !ok {
		return Value{}, false
	}
	return Value{Type{Kind: KNumber}, n}, true
}

// Num constructs a decimal literal. Invalid literals are programmer errors.
func Num(s string) Value {
	v, ok := ParseNumber(s)
	if !ok {
		panic("invalid decimal: " + s)
	}
	return v
}
func Rec(object string, fields map[string]any) Value {
	return Value{Type{Kind: KRecord, Object: object}, record{copyJSON(fields).(map[string]any), jsonSize(fields)}}
}
func copyJSON(raw any) any {
	switch x := raw.(type) {
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, v := range x {
			m[k] = copyJSON(v)
		}
		return m
	case []any:
		a := make([]any, len(x))
		for i, v := range x {
			a[i] = copyJSON(v)
		}
		return a
	default:
		return raw
	}
}

type record struct {
	fields map[string]any
	size   int
}

// front reserves room for successive prepends. size counts the live elements.
type collection struct {
	buffer      []Value
	front, size int
}

func (c collection) items() []Value { return c.buffer[c.front:] }
func List(t Type, items []Value) Value {
	t.Collection = true
	c := collection{buffer: slices.Clone(items)}
	for _, v := range items {
		c.size += v.Size()
	}
	return Value{t, c}
}
func (v Value) Wire(t Type) any {
	switch x := v.data.(type) {
	case collection:
		items := x.items()
		out := make([]any, len(items))
		for i, item := range items {
			out[i] = item.Wire(t.element())
		}
		return out
	case *big.Rat:
		return fieldtype.DecimalJSON(x.FloatString(t.Scale))
	case time.Time:
		return fieldtype.FormatDateTime(x)
	case record:
		return copyJSON(x.fields)
	case *apexValue:
		return x.wire()
	default:
		return x
	}
}
func (v Value) Text(t Type) string {
	if v.IsNull() {
		return ""
	}
	if n, ok := v.data.(*big.Rat); ok {
		return n.FloatString(t.Scale)
	}
	wire := v.Wire(t)
	if t.Collection || t.Kind == KRecord || t.Kind == KApex {
		raw, _ := json.Marshal(wire)
		return string(raw)
	}
	return fmt.Sprint(wire)
}
