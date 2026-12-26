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
	if v.typ.Collection || v.typ.Kind == KRecord || v.typ.Kind == KApex {
		return nil
	}
	return v.data
}
func (v Value) Type() Type       { return v.typ }
func (v Value) Len() int         { return len(v.items()) }
func (v Value) Item(i int) Value { return v.items()[i] }

const valueSlotSize = 48

// maxItems bounds one collection operand so buffer sizes never overflow.
const maxItems = 1 << 28

// Size estimates the retained value including collection entries and record data.
func (v Value) Size() int {
	switch x := v.data.(type) {
	case string:
		return valueSlotSize + len(x)
	case *big.Rat:
		return valueSlotSize + (x.Num().BitLen()+x.Denom().BitLen()+7)/8
	case collection:
		return valueSlotSize + x.size
	case record:
		return valueSlotSize + x.size
	case *apexValue:
		// Each field's value, and the map field by its bytes.
		return valueSlotSize + x.size
	default:
		return valueSlotSize
	}
}

func jsonSize(raw any) int {
	switch x := raw.(type) {
	case string:
		return len(x) + 2
	case json.Number:
		return len(x)
	case map[string]any:
		n := 2
		for k, v := range x {
			n += len(k) + 4 + jsonSize(v)
		}
		return n
	case []any:
		n := 2
		for _, v := range x {
			n += 1 + jsonSize(v)
		}
		return n
	default:
		return 8
	}
}
