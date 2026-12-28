package extsvc

import (
	"errors"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"salescompel/internal/openapi"
)

// inferred is the schema inferred for one value of a sample.
type inferred struct {
	typ, format string
	props       []inferredProp
	items       *inferred
}

// inferredProp is one property of an inferred object.
type inferredProp struct {
	name   string
	schema *inferred
}

// calloutScalar returns a new schema of the type name an HTTP Callout
// offers, or false.
func calloutScalar(name string) (*inferred, bool) {
	switch name {
	case CalloutString:
		return &inferred{typ: "string"}, true
	case CalloutInteger:
		return &inferred{typ: "integer", format: "int32"}, true
	case CalloutDouble:
		return &inferred{typ: "number", format: "double"}, true
	case CalloutBoolean:
		return &inferred{typ: "boolean"}, true
	}
	return nil, false
}

// numberSchema returns the schema of the JSON number text: number double
// with a fraction or exponent, else integer int32 when it fits, else number
// with no format (assumed).
func numberSchema(text string) *inferred {
	if strings.ContainsAny(text, ".eE") {
		return &inferred{typ: "number", format: "double"}
	}
	if _, err := strconv.ParseInt(text, 10, 32); err == nil {
		return &inferred{typ: "integer", format: "int32"}
	}
	return &inferred{typ: "number"}
}

// inferrer infers the schemas of the samples of one form.
type inferrer struct {
	// places holds the schema of each scalar an override may name, by its
	// override key.
	places map[string]*inferred
}

// sample infers the schema of the sample src of side ("request" or
// "response").
func (in *inferrer) sample(side string, src []byte) (*inferred, error) {
	lim := openapi.DefaultLimits()
	lim.Depth = maxCalloutDepth
	if !utf8.Valid(src) {
		return nil, inferErr(InferJSON, side, "")
	}
	if utf8.RuneCount(src) > lim.JSONChars {
		return nil, inferErr(InferSize, side, "")
	}
	root, err := openapi.DecodeJSON(src, lim)
	if err != nil {
		code, ptr := InferJSON, ""
		var oe *openapi.Error
		if errors.As(err, &oe) {
			ptr = oe.Pointer
			switch oe.Code {
			case openapi.CodeDepth:
				code = InferDepth
			case openapi.CodeNodes:
				code = InferSize
			}
		}
		return nil, inferErr(code, side, ptr)
	}
	if root.Kind == openapi.KindString && root.Text == "" {
		return nil, inferErr(InferBodyEmpty, side, "")
	}
	return in.value(side, root, true)
}

// value infers the schema of n, a value of the sample of side. With record
// set, each scalar's schema is a place an override may name. The recursion
// is bounded by maxCalloutDepth.
func (in *inferrer) value(side string, n *openapi.Node, record bool) (*inferred, error) {
	var s *inferred
	switch n.Kind {
	case openapi.KindMap:
		s = &inferred{typ: "object"}
		seen := make(map[string]bool, len(n.Keys))
		for i, k := range n.Keys {
			flow := strings.ToLower(encodeName(k))
			if k == "" || seen[flow] {
				return nil, inferErr(InferPropertyName, side, n.Values[i].Pointer())
			}
			seen[flow] = true
			c, err := in.value(side, n.Values[i], record)
			if err != nil {
				return nil, err
			}
			s.props = append(s.props, inferredProp{name: k, schema: c})
		}
		return s, nil
	case openapi.KindArray:
		if len(n.Items) == 0 {
			return &inferred{typ: "array", items: &inferred{typ: "string"}}, nil
		}
		first, err := in.value(side, n.Items[0], record)
		if err != nil {
			return nil, err
		}
		for _, item := range n.Items[1:] {
			e, err := in.value(side, item, false)
			if err != nil {
				return nil, err
			}
			if e.typ != first.typ || e.format != first.format {
				return nil, inferErr(InferMixedArray, side, item.Pointer())
			}
		}
		return &inferred{typ: "array", items: first}, nil
	case openapi.KindString, openapi.KindNull:
		s = &inferred{typ: "string"}
	case openapi.KindBool:
		s = &inferred{typ: "boolean"}
	case openapi.KindNumber:
		s = numberSchema(n.Text)
	default:
		return nil, inferErr(InferJSON, side, n.Pointer())
	}
	if record {
		in.places[side+n.Pointer()] = s
	}
	return s, nil
}

// override applies the overrides in key order, refusing the first key that
// names no place or a value that is not an offered type.
func (in *inferrer) override(overrides map[string]string) error {
	keys := make([]string, 0, len(overrides))
	for k := range overrides {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		place, ok := in.places[k]
		s, known := calloutScalar(overrides[k])
		if !ok || !known {
			return inferErr(InferOverride, k, "")
		}
		*place = *s
	}
	return nil
}
