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

// apexCanAssign is CanAssign when either side is Apex-defined. A flow can
// assign a whole value of the same class, add a value or a collection of the
// class to a collection of it, and count such a collection. Nothing else
// applies: an Apex-defined value has no text form to assign and no equality
// the removing operators could use.
func (t Type) apexCanAssign(op string, u Type) bool {
	switch op {
	case "Assign":
		return t.accepts(u)
	case "Add":
		return t.Kind == KApex && t.Collection && (t.accepts(u) || t.element().accepts(u))
	case "AssignCount":
		return !t.Collection && t.numeric() && u.Collection
	}
	return false
}

// apexCanCompare is CanCompare when either side is Apex-defined: only
// IsNull, IsBlank on a single value (true when it is null, as Compare
// finds) and IsEmpty on a collection, each against a Boolean.
func (t Type) apexCanCompare(op string, u Type) bool {
	if t.Kind != KApex || u.Kind != KBoolean || u.Collection {
		return false
	}
	switch op {
	case "IsNull":
		return true
	case "IsBlank":
		return !t.Collection
	case "IsEmpty":
		return t.Collection
	}
	return false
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
	if err := b.setDepth(); err != nil {
		return v, err
	}
	return Value{v.typ, b}, nil
}
