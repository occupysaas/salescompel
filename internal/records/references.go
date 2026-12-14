package records

import (
	"salescompel/internal/recordid"
)

func normalizeReferences(p Principal, object string, data map[string]any) (map[string]any, error) {
	// Activity errors echo the ID exactly as the caller supplied it.
	if object == "Task" || object == "Event" {
		who, _ := data["WhoId"].(string)
		what, _ := data["WhatId"].(string)
		if err := checkWhoWhat(p, object, who, what); err != nil {
			return nil, err
		}
	}
	if object == "Note" {
		parent, _ := data["ParentId"].(string)
		if err := checkNoteParent(p, parent); err != nil {
			return nil, err
		}
	}
	out := make(map[string]any, len(data))
	for k, v := range data {
		f, err := field(p, object, k)
		if err != nil {
			return nil, err
		}
		if s, ok := v.(string); ok && s != "" && f.Type == "reference" {
			target := f.ReferenceTo[0]
			if o, found := p.Catalog.ReferenceTarget(f, s); found {
				target = o.Name // a polymorphic lookup takes its ID's object
			}
			normalized, err := normalizeID(p, target, s)
			if err != nil {
				return nil, &APIError{Status: 400, Code: "MALFORMED_ID", Message: "Invalid reference ID", Fields: []string{f.Name}}
			}
			v = normalized
		}
		out[k] = v
	}
	return out, nil
}

func normalizeID(p Principal, object, input string) (string, error) {
	if p.Catalog == nil {
		return "", recordid.ErrMalformedID
	}
	o, e := p.Catalog.Object(object)
	if e != nil {
		return "", e
	}
	return recordid.Normalize(o.Prefix, input)
}
