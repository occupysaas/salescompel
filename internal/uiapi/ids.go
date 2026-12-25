package uiapi

import (
	"strings"

	"salescompel/internal/recordid"
)

// ParseIDs splits a comma list of record ids of 15 or 18 characters and
// returns their 18-character form in request order, duplicates kept. More
// than limit ids are refused before any is read; a malformed or empty id
// answers 400 ILLEGAL_QUERY_PARAMETER_VALUE with a fixed message that never
// repeats the id (D99-04, D99-07). With limit 1, a resource of one record,
// a comma makes the id malformed rather than one too many.
func ParseIDs(raw string, limit int) ([]string, error) {
	if raw == "" || limit == 1 && strings.Contains(raw, ",") {
		return nil, malformedID()
	}
	if strings.Count(raw, ",")+1 > limit {
		return nil, tooMany()
	}
	parts := strings.Split(raw, ",")
	ids := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			return nil, malformedID()
		}
		id, err := recordid.Normalize("", part)
		if err != nil {
			return nil, malformedID()
		}
		ids = append(ids, id)
	}
	return ids, nil
}
