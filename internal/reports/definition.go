// Package reports owns saved report definitions and catalog validation.
package reports

import (
	"sort"

	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
)

// Format identifies a report's presentation.
// spec: rpt-01
type Format string

type Grouping struct {
	Path            string `json:"path"`
	Order           string `json:"order"`
	DateGranularity string `json:"dateGranularity"`
}
type Measure struct {
	Function string `json:"function"`
	Path     string `json:"path"`
}
type Definition struct {
	Object        string             `json:"object"`
	Format        Format             `json:"format"`
	Columns       []string           `json:"columns"`
	Filters       []listviews.Filter `json:"filters"`
	Scope         string             `json:"scope"`
	Groupings     []Grouping         `json:"groupings"`
	Measures      []Measure          `json:"measures"`
	SortPath      string             `json:"sortPath"`
	SortDirection string             `json:"sortDirection"`
	ShowDetails   bool               `json:"showDetails"`
}

// Hop records the source object and reference field followed.
type Hop struct {
	Object metadata.Object
	Field  metadata.Field
}
type Path struct {
	Raw    string
	Hops   []Hop
	Field  metadata.Field
	Object metadata.Object
	SOQL   string
}

// ObjectIDs returns sorted, distinct catalog IDs, including the base object.
// spec: rpt-07
func (d Definition) ObjectIDs(paths []Path) []string {
	seen := map[string]bool{}
	for _, p := range paths {
		for _, h := range p.Hops {
			seen[h.Object.ID] = true
		}
		seen[p.Object.ID] = true
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		if id != "" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}
