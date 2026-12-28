package value

// Accepts reports whether two flow types have compatible representations.
func (t Type) Accepts(u Type) bool { return t.accepts(u) }

// CanAssign checks operand types without evaluating data-dependent operations
// such as removing an item at a particular position.
func (t Type) CanAssign(op string, u Type) bool {
	if t.Kind == KApex || u.Kind == KApex {
		return t.apexCanAssign(op, u)
	}
	if op == "Assign" {
		return t.accepts(u) || !t.Collection && t.textual() && !u.Collection
	}
	if t.Collection {
		switch op {
		case "Add", "AddItem", "AddAtStart", "RemoveAll":
			return t.accepts(u) || t.element().accepts(u)
		case "RemoveUncommon":
			return t.accepts(u)
		case "RemovePosition":
			return !u.Collection && u.numeric()
		case "RemoveFirst", "RemoveBeforeFirst", "RemoveAfterFirst":
			return t.element().accepts(u)
		}
		return false
	}
	switch op {
	case "AssignCount":
		return t.numeric() && u.Collection
	case "Add", "Subtract":
		return !u.Collection && ((t.numeric() || t.Kind == KDate) && u.numeric() || op == "Add" && t.textual())
	case "AddItem":
		return t.Kind == KMultipicklist && !u.Collection && u.textual()
	}
	return false
}
func (t Type) CanCompare(op string, u Type) bool {
	if t.Kind == KApex || u.Kind == KApex {
		return t.apexCanCompare(op, u)
	}
	switch op {
	case "EqualTo", "NotEqualTo":
		return t.accepts(u)
	case "GreaterThan", "LessThan", "LessThanOrEqualTo", "GreaterThanOrEqualTo":
		return !t.Collection && t.Kind != KBoolean && t.Kind != KRecord && t.accepts(u)
	case "In", "NotIn":
		return u.Collection && u.element().accepts(t)
	case "Contains":
		if t.Collection {
			return t.element().accepts(u)
		}
		fallthrough
	case "StartsWith", "EndsWith":
		return !t.Collection && !u.Collection && t.textual() && u.textual()
	case "IsNull", "IsBlank", "IsEmpty":
		return !u.Collection && u.Kind == KBoolean && (op == "IsNull" || op == "IsEmpty" && t.Collection || op == "IsBlank" && !t.Collection && t.textual())
	}
	return false
}
