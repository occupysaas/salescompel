package layout

import (
	"fmt"
	"strings"

	"salescompel/internal/contract"
	"salescompel/internal/metadata"
)

// Validate checks placement against the complete catalog, never caller access.
// Fields may occur once in detail and once in edit; these are separate views.
func Validate(s metadata.Snapshot, object string, b Body) error {
	invalid := func(message string) error { return contract.Invalid("INVALID_LAYOUT", message) }
	o, e := s.Object(object)
	if e != nil {
		return invalid("Unknown layout object")
	}
	if b.Version != 1 {
		return invalid("Layout version must be 1")
	}
	for _, sections := range [][]Section{b.Detail, b.Edit} {
		seen := map[string]bool{}
		for _, section := range sections {
			if section.Columns != 1 && section.Columns != 2 {
				return invalid("Sections must have one or two columns")
			}
			for _, row := range section.Rows {
				if len(row) > section.Columns {
					return invalid("Row exceeds section columns")
				}
				for _, name := range row {
					if _, e = s.Field(o.Name, name); e != nil {
						return invalid(fmt.Sprintf("Unknown field %q", name))
					}
					key := strings.ToLower(name)
					if seen[key] {
						return invalid(fmt.Sprintf("Duplicate field %q", name))
					}
					seen[key] = true
				}
			}
		}
	}
	for _, related := range b.Related {
		var child string
		for _, r := range s.ChildRelationships(o.Name) {
			if strings.EqualFold(r.RelationshipName, related.Relationship) {
				child = r.ChildSObject
				break
			}
		}
		if child == "" {
			return invalid(fmt.Sprintf("Unknown relationship %q", related.Relationship))
		}
		if related.Limit < 1 || related.Limit > 50 {
			return invalid("Related list limit must be between 1 and 50")
		}
		childObject, _ := s.Object(child)
		for _, name := range related.Columns {
			if _, ok := relatedField(childObject, name, func(target string) (metadata.Object, bool) { o, err := s.Object(target); return o, err == nil }); !ok {
				return invalid(fmt.Sprintf("Unknown related column %q", name))
			}
		}
		if _, e = s.Field(child, related.Sort); e != nil {
			return invalid(fmt.Sprintf("Unknown related sort field %q", related.Sort))
		}
	}
	return nil
}
