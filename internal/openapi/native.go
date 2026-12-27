package openapi

// schema32 checks the native 3.2 schema src against the vocabulary and adds
// it to out at key, leaving out each keyword it blocks.
//
// A schema with "$ref" keeps the reference and blocks every sibling, as JSON
// Schema 2020-12 would apply them. Otherwise "type" must pass nativeType,
// exclusive bounds must be numbers, "nullable" and any keyword outside
// schemaKeys are blocked, extensions are copied, and the schema-valued
// keywords are walked the same way.
func (c *conv3) schema32(out *Node, key string, src *Node) {
	if src.Kind != KindMap {
		c.copy(out, key, src)
		return
	}
	m := c.b.addMap(out, key, src.Line)
	if lookup(src, "$ref") != nil {
		for i, k := range src.Keys {
			if k == "$ref" {
				if c.walkedRef(src, refSchema) {
					c.copy(m, k, src.Values[i])
				}
			} else {
				c.block(CodeKeyword, src, k)
			}
		}
		return
	}
	for i, k := range src.Keys {
		v := src.Values[i]
		switch {
		case isExtension(k):
			c.copy(m, k, v)
		case k == "nullable" || !schemaKeys[k]:
			c.block(CodeKeyword, src, k)
		case k == "type" && !nativeType(v):
			c.block(CodeKeyword, src, k)
		case (k == "exclusiveMaximum" || k == "exclusiveMinimum") && v.Kind == KindBool:
			c.block(CodeKeyword, src, k)
		default:
			c.keyword(m, k, v)
		}
	}
}

// nativeType reports whether v is a type External Services takes in a native
// document: a type name other than "null", or an array of one such name and,
// optionally, "null", each once.
func nativeType(v *Node) bool {
	switch v.Kind {
	case KindString:
		return v.Text != "null"
	case KindArray:
		if len(v.Items) == 0 || len(v.Items) > 2 {
			return false
		}
		named, null := 0, 0
		for _, item := range v.Items {
			switch {
			case item.Kind != KindString:
				return false
			case item.Text == "null":
				null++
			default:
				named++
			}
		}
		return named == 1 && null <= 1
	}
	return false
}
