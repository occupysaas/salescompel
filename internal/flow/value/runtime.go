package value

import (
	"encoding/json"
	"math/big"
)

// Param returns a scalar suitable for a bound formula parameter, preserving decimal precision.
func (v Value) Param() any {
	if n, ok := v.data.(*big.Rat); ok {
		precision, _ := n.FloatPrec()
		return n.FloatString(precision)
	}
	if v.typ.Collection || v.typ.Kind == KRecord {
		return nil
	}
	return v.data
}
func (v Value) Type() Type       { return v.typ }
func (v Value) Len() int         { return len(v.items()) }
func (v Value) Item(i int) Value { return v.items()[i] }

// Size estimates the retained value including collection entries and record data.
func (v Value) Size() int {
	const slot = 48
	switch x := v.data.(type) {
	case string:
		return slot + len(x)
	case *big.Rat:
		return slot + (x.Num().BitLen()+x.Denom().BitLen()+7)/8
	case []Value:
		n := slot
		for _, item := range x {
			n += item.Size()
		}
		return n
	case map[string]any:
		b, _ := json.Marshal(x)
		return slot + len(b)
	default:
		return slot
	}
}
