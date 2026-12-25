package duplicates

import (
	"strconv"
	"strings"
	"time"

	"salescompel/internal/metadata"
)

var timeLayouts = []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999Z0700"}

// canonical writes a value of a field of object, or of a parent path, in one
// form, so that a caller's "1000.00" equals the stored 1000 and two ways of
// writing one moment are equal. A value it can't read is only trimmed.
func canonical(catalog *metadata.Snapshot, object metadata.Object, path, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	switch fieldType(catalog, object, path) {
	case "int", "double", "currency", "percent":
		if n, err := strconv.ParseFloat(value, 64); err == nil {
			return strconv.FormatFloat(n, 'f', -1, 64)
		}
	case "datetime":
		for _, layout := range timeLayouts {
			if t, err := time.Parse(layout, value); err == nil {
				return t.UTC().Format(time.RFC3339Nano)
			}
		}
	}
	return value
}

func fieldType(catalog *metadata.Snapshot, object metadata.Object, path string) string {
	relation, rest, isPath := strings.Cut(path, ".")
	for _, f := range object.Fields {
		if !isPath {
			if strings.EqualFold(f.Name, path) {
				return f.Type
			}
			continue
		}
		if f.RelationshipName != nil && strings.EqualFold(*f.RelationshipName, relation) && len(f.ReferenceTo) == 1 {
			if parent, err := catalog.Field(f.ReferenceTo[0], rest); err == nil {
				return parent.Type
			}
		}
	}
	return ""
}
