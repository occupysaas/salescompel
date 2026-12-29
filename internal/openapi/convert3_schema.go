package openapi

// schemaKeys are the keywords of a 3.0 schema besides "$ref" and extensions:
// the vocabulary of both convert3 and native ("nullable" is 3.0's only).
var schemaKeys = map[string]bool{
	"title": true, "multipleOf": true, "maximum": true, "exclusiveMaximum": true,
	"minimum": true, "exclusiveMinimum": true, "maxLength": true, "minLength": true,
	"pattern": true, "maxItems": true, "minItems": true, "uniqueItems": true,
	"maxProperties": true, "minProperties": true, "required": true, "enum": true,
	"type": true, "allOf": true, "oneOf": true, "anyOf": true, "not": true,
	"items": true, "properties": true, "additionalProperties": true,
	"description": true, "format": true, "default": true, "nullable": true,
	"discriminator": true, "readOnly": true, "writeOnly": true, "xml": true,
	"externalDocs": true, "example": true, "deprecated": true,
}

// schema walks the schema src into out at key by the document's family.
func (c *conv3) schema(out *Node, key string, src *Node) {
	if c.is32 {
		c.schema32(out, key, src)
	} else {
		c.schema30(out, key, src)
	}
}

// schema30 adds the 3.2 form of the 3.0 schema src to out at key.
//
// A schema with "$ref" keeps only the reference, noting its siblings.
// "nullable: true" makes the type an array of the type and "null" and adds
// null to an enum; without a type it is only removed. "nullable: false" is
// removed. Boolean exclusive bounds become numbers or are removed
// (boundKeyword). The schema-valued keywords are walked the same way; the
// other keywords of the vocabulary and extensions are copied; any other key
// is blocked.
func (c *conv3) schema30(out *Node, key string, src *Node) {
	if src.Kind != KindMap {
		c.copy(out, key, src)
		return
	}
	if ref := lookup(src, "$ref"); ref != nil {
		m := c.b.addMap(out, key, src.Line)
		if c.walkedRef(src, refSchema) {
			c.copy(m, "$ref", ref)
		}
		if len(src.Keys) > 1 {
			c.noteAt("ref-siblings", src)
		}
		return
	}
	typeText, _ := stringAt(src, "type")
	nullable := false
	if isTrue(lookup(src, "nullable")) {
		if typeText != "" {
			nullable = true
			c.note("nullable-keyword", src, "nullable")
		} else {
			c.note("nullable-no-type", src, "nullable")
		}
	}
	has := func(k string) *Node { return lookup(src, k) }
	m := c.b.addMap(out, key, src.Line)
	for i, k := range src.Keys {
		v := src.Values[i]
		if boundKeyword(c.b, &c.recorder, m, src, k, v, has) {
			continue
		}
		switch {
		case k == "nullable":
			if v.Kind != KindBool {
				c.block(CodeKeyword, src, k)
			}
		case k == "type" && nullable:
			c.b.nullableType(m, v, typeText)
		case k == "enum" && nullable && v.Kind == KindArray:
			c.b.nullableEnum(m, v)
		case schemaKeys[k] || isExtension(k):
			c.keyword(m, k, v)
		default:
			c.block(CodeKeyword, src, k)
		}
	}
}

// keyword adds the keyword k of value v to the schema m, walking the schemas
// it holds: each property, items, additionalProperties, not, and each schema
// of allOf, anyOf and oneOf. Anything else is copied as it is.
func (c *conv3) keyword(m *Node, k string, v *Node) {
	switch {
	case k == "properties" && v.Kind == KindMap:
		pm := c.b.addMap(m, k, v.Line)
		for j, name := range v.Keys {
			c.schema(pm, name, v.Values[j])
		}
	case (k == "items" || k == "additionalProperties" || k == "not") && v.Kind == KindMap:
		c.schema(m, k, v)
	case (k == "allOf" || k == "anyOf" || k == "oneOf") && v.Kind == KindArray:
		arr := c.b.addArray(m, k, v.Line)
		for _, item := range v.Items {
			c.schema(arr, "", item)
		}
	default:
		c.copy(m, k, v)
	}
}
