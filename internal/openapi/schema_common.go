package openapi

// The schema rewrites that the 2.0 and 3.0 conversions share.

// nullableType adds "type" to m as an array of the type name and "null"; v is
// the source's type.
func (b *builder) nullableType(m, v *Node, name string) {
	arr := b.addArray(m, "type", v.Line)
	b.addString(arr, "", name, v.Line)
	b.addString(arr, "", "null", 0)
}

// nullableEnum copies the enum v into m and adds null when it does not hold
// one.
func (b *builder) nullableEnum(m, v *Node) {
	arr := b.addArray(m, "enum", v.Line)
	hasNull := false
	for _, item := range v.Items {
		b.copyTree(arr, "", item)
		hasNull = hasNull || item.Kind == KindNull
	}
	if !hasNull {
		b.add(arr, "", KindNull, "", 0)
	}
}

// boundKeyword adds to m the 3.2 form of the keyword k, of value v, of the
// schema src, when k is one of the four bound keywords, and reports whether
// it was. A boolean exclusive bound becomes the number of its bound when
// true and is left out when false, with a note at it; a bound that a true
// exclusive bound took is left out; anything else is copied. has looks up a
// keyword of src.
func boundKeyword(b *builder, r *recorder, m, src *Node, k string, v *Node, has func(string) *Node) bool {
	switch k {
	case "maximum", "minimum":
		if !isTrue(has(exclusiveOf[k])) {
			b.copyTree(m, k, v)
		}
	case "exclusiveMaximum", "exclusiveMinimum":
		if v.Kind != KindBool {
			b.copyTree(m, k, v)
			break
		}
		r.note("exclusive-bound", src, k)
		if bound := has(boundOf[k]); isTrue(v) && bound != nil {
			b.copyTree(m, k, bound)
		}
	default:
		return false
	}
	return true
}
