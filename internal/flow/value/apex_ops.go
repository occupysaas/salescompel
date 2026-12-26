package value

import (
	"fmt"
	"slices"
)

// Member returns the declared field name of an Apex-defined value, matched
// as flow names are: exactly first, else ignoring case. It is false for
// another kind, a null value, an unknown name and the map field, which a
// flow can't read (S10). The result shares storage with v: copy it with
// Assign before changing it in place.
func (v Value) Member(name string) (Value, bool) {
	a, ok := v.data.(*apexValue)
	if !ok {
		return Value{}, false
	}
	i := a.find(name)
	if i < 0 || a.fields[i].isMap {
		return Value{}, false
	}
	return a.fields[i].value, true
}

// WithMember returns a copy of the Apex-defined value v whose declared field
// name holds x, converted as an "Assign" to a variable of the field's type
// would convert it. v itself is unchanged. A null v, an unknown name, the
// map field and an operand the field can't take are refused.
func (v Value) WithMember(name string, x Value) (Value, error) {
	a, ok := v.data.(*apexValue)
	if !ok {
		return v, fmt.Errorf("a field can only be set on a non-null Apex-defined value")
	}
	i := a.find(name)
	if i < 0 || a.fields[i].isMap {
		return v, fmt.Errorf("the Apex-defined type %q has no field %q a flow can set", v.typ.Object, name)
	}
	old := a.fields[i].value
	set, err := Assign("Assign", Null(old.typ), x)
	if err != nil {
		return v, err
	}
	b := &apexValue{fields: slices.Clone(a.fields), size: a.size - old.Size() + set.Size()}
	b.fields[i].value = set
	return Value{v.typ, b}, nil
}
