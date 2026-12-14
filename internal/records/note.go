package records

import (
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// Check the caller's ID before reference normalization can replace a type
// mismatch with MALFORMED_ID. Ordinary lookup checks handle missing rows.
func checkNoteParent(p Principal, id string) error {
	normalized, err := recordid.Normalize("", id)
	if err != nil {
		return nil
	}
	target, found := p.Catalog.ObjectByPrefix(normalized[:3])
	if !found || !metadata.NoteParent(target) {
		return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Parent ID: id value of incorrect type: "+id, "ParentId")
	}
	return nil
}

func noteValidationError(_ map[string]any, err error) error {
	if api, ok := err.(*APIError); ok && api.Code == "REQUIRED_FIELD_MISSING" && len(api.Fields) == 1 && api.Fields[0] == "Title" {
		return fieldProblem(api.Code, "Required fields are missing: [Title]", "Title")
	}
	return err
}
