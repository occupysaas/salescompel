package openapi

import "strings"

// schema checks the schema s. With typed set, s must have a type
// (hasType), or it is refused as any-type and not looked into; an
// additionalProperties schema need not have one. A reference is followed
// (reference) rather than walked: its target is checked where it is.
//
// Composition, not and discriminator are refused at the keyword, a "format"
// of binary at "format", a type outside knownType at "type" (CodeKeyword),
// and the schemas inside a refused keyword are not walked. Properties, items and additionalProperties are walked.
func (p *pass) schema(s *Node, typed bool) {
	if s.Kind != KindMap {
		return
	}
	if ref, ok := stringAt(s, "$ref"); ok {
		p.reference(ref)
		return
	}
	if typed && !hasType(s) {
		p.refuse(CodeAnyType, s)
		return
	}
	for i, k := range s.Keys {
		v := s.Values[i]
		switch k {
		case "allOf", "oneOf", "anyOf":
			p.refuse(CodeComposition, v)
		case "not":
			p.refuse(CodeNot, v)
		case "discriminator":
			p.refuse(CodeDiscriminator, v)
		case "type":
			if !knownType(v) {
				p.refuse(CodeKeyword, v)
			}
		case "format":
			if v.Kind == KindString && v.Text == "binary" {
				p.refuse(CodeBinary, v)
			}
		case "properties":
			if v.Kind == KindMap {
				for _, prop := range v.Values {
					p.schema(prop, true)
				}
			}
		case "items":
			switch v.Kind {
			case KindMap:
				p.schema(v, true)
			case KindArray:
				for _, item := range v.Items {
					p.schema(item, true)
				}
			}
		case "additionalProperties":
			p.schema(v, false)
		}
	}
}

// hasType reports whether the schema s has a type, or a composition or not
// keyword, which is refused under its own code instead.
func hasType(s *Node) bool {
	for _, k := range []string{"type", "allOf", "oneOf", "anyOf", "not"} {
		if lookup(s, k) != nil {
			return true
		}
	}
	return false
}

// typeNames are the JSON Schema type names External Services takes.
var typeNames = map[string]bool{
	"string": true, "integer": true, "number": true, "boolean": true, "array": true, "object": true,
}

// knownType reports whether v, the value of a converted schema's type, is one
// of typeNames, or an array of one of them and "null". Any other value (a
// misspelt name, a 2.0 "file" outside a response, two names) has no field
// type, and the model would leave its parameter or property out.
func knownType(v *Node) bool {
	switch v.Kind {
	case KindString:
		return typeNames[v.Text]
	case KindArray:
		if len(v.Items) == 1 {
			return knownType(v.Items[0])
		}
		if len(v.Items) != 2 || v.Items[0].Kind != KindString || v.Items[1].Kind != KindString {
			return false
		}
		a, b := v.Items[0].Text, v.Items[1].Text
		return (typeNames[a] && b == "null") || (a == "null" && typeNames[b])
	}
	return false
}

// reference follows ref, through any schemas that are references themselves,
// to a schema that is not, and refuses that schema as any-type when it has no
// type. The refusal is at the target, so many references to one untyped
// schema report it once, and a referring schema is never any-type itself.
// The walk stops at a target it has seen, so it ends on every loop; it does
// not look into the target, which the pass checks where it is.
func (p *pass) reference(ref string) {
	seen := make(map[*Node]bool)
	for {
		target, code := p.res.resolve(ref)
		if code != "" || target == nil || target.parent == nil || target.Kind != KindMap || seen[target] {
			return
		}
		seen[target] = true
		next, ok := stringAt(target, "$ref")
		if !ok {
			if !hasType(target) {
				p.refuse(CodeAnyType, target)
			}
			return
		}
		ref = next
	}
}

// boundTargets are the media types a service binding may map to.
var boundTargets = map[string]bool{
	"application/json":                  true,
	"text/plain":                        true,
	"application/x-www-form-urlencoded": true,
}

// mediaKey returns the type and subtype of the media type mt in lower case,
// without parameters or surrounding spaces.
func mediaKey(mt string) string {
	if i := strings.IndexByte(mt, ';'); i >= 0 {
		mt = mt[:i]
	}
	return strings.ToLower(strings.TrimSpace(mt))
}

// supportedMedia reports whether the media type key k (mediaKey) is one
// External Services sends and reads: application/json, text/plain,
// application/x-www-form-urlencoded, or a type whose subtype has a +json
// suffix, with no wildcard.
func supportedMedia(k string) bool {
	if boundTargets[k] {
		return true
	}
	typ, sub, ok := strings.Cut(k, "/")
	return ok && typ != "" && !strings.Contains(typ, "*") && len(sub) > len("+json") &&
		strings.HasSuffix(sub, "+json") && !strings.ContainsAny(sub, "/*")
}
