package graphql

// Static validation of an executable document against a schema.

import "fmt"

// gqlMaxValidationNodes bounds how many selections static validation may
// expand for one request. Fragments are validated once per type they apply
// to, so repeating a fragment costs one visit, not a power of two.
const gqlMaxValidationNodes = 20000

// validateSelections is the light static validation the executor needs:
// known fields, leaf/object selection shapes and known fragments. It runs
// before execution so a bad document never half-runs.
func validateSelections(schema *Schema, object *Object, selections []Selection, doc *Document) *Error {
	v := &validator{schema: schema, doc: doc, seen: map[string]bool{}, done: map[string]bool{}, limit: gqlMaxValidationNodes}
	return v.selections(object, selections)
}

// validator is one request's static validation walk. done memoizes a fragment
// per type it applies to, so spreading the same fragment twice at each of N
// levels costs N walks, not 2^N. seen is the current path, which still catches
// a fragment that spreads itself.
type validator struct {
	schema *Schema
	doc    *Document
	seen   map[string]bool
	done   map[string]bool
	nodes  int
	limit  int
}

func selectionPos(sel Selection) Pos {
	switch x := sel.(type) {
	case *Field:
		return x.Pos
	case *InlineFragment:
		return x.Pos
	case *FragmentSpread:
		return x.Pos
	}
	return Pos{}
}

// tooComplex is the error for a document over the engine's expansion ceiling.
// The code matches the API layer's QUERY_TOO_COMPLEX.
func tooComplex(pos Pos) *Error {
	return &Error{
		Message:    "The query is too complex",
		Locations:  []Location{{Line: pos.Line, Column: pos.Column}},
		Extensions: map[string]any{"code": "QUERY_TOO_COMPLEX"},
	}
}

func (v *validator) selections(object *Object, selections []Selection) *Error {
	for _, sel := range selections {
		v.nodes++
		if v.nodes > v.limit {
			return tooComplex(selectionPos(sel))
		}
		switch x := sel.(type) {
		case *Field:
			if x.Name == "__typename" {
				continue
			}
			def := object.Field(x.Name)
			if def == nil {
				return errorAt(x.Pos, fmt.Sprintf("the field %q does not exist on %s", x.Name, object.Name()))
			}
			if def.Type.namedType() != nil {
				if _, isScalar := def.Type.namedType().(*Scalar); isScalar {
					if len(x.Selections) > 0 {
						return errorAt(x.Pos, fmt.Sprintf("the field %q is a leaf and has no sub-fields", x.Name))
					}
					continue
				}
				if _, isEnum := def.Type.namedType().(*Enum); isEnum {
					if len(x.Selections) > 0 {
						return errorAt(x.Pos, fmt.Sprintf("the field %q is a leaf and has no sub-fields", x.Name))
					}
					continue
				}
			}
			if len(x.Selections) == 0 {
				return errorAt(x.Pos, fmt.Sprintf("the field %q needs a selection set", x.Name))
			}
			if child, ok := def.Type.namedType().(*Object); ok {
				if err := v.selections(child, x.Selections); err != nil {
					return err
				}
			}
		case *InlineFragment:
			target := object
			if x.TypeCondition != "" {
				t, ok := v.schema.Type(x.TypeCondition).(*Object)
				if !ok {
					return errorAt(x.Pos, fmt.Sprintf("unknown type %q", x.TypeCondition))
				}
				target = t
			}
			if err := v.selections(target, x.Selections); err != nil {
				return err
			}
		case *FragmentSpread:
			frag, ok := v.doc.Fragments[x.Name]
			if !ok {
				return errorAt(x.Pos, fmt.Sprintf("unknown fragment %q", x.Name))
			}
			if v.seen[x.Name] {
				return errorAt(x.Pos, fmt.Sprintf("fragment %q spreads itself", x.Name))
			}
			target := object
			if frag.TypeCondition != "" {
				t, ok := v.schema.Type(frag.TypeCondition).(*Object)
				if !ok {
					return errorAt(frag.Pos, fmt.Sprintf("unknown type %q", frag.TypeCondition))
				}
				target = t
			}
			key := target.Name() + "\x00" + x.Name
			if v.done[key] {
				continue
			}
			v.seen[x.Name] = true
			err := v.selections(target, frag.Selections)
			delete(v.seen, x.Name)
			if err != nil {
				return err
			}
			v.done[key] = true
		}
	}
	return nil
}
