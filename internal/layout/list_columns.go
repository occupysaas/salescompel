package layout

import "salescompel/internal/metadata"

// ListColumns mirrors web/src/records/columns.ts: name first, then eligible
// fields from the first detail section, up to five with a name or four without.
func ListColumns(o metadata.Object, b Body) []string {
	columns := []string{}
	seen := map[string]bool{}
	limit := 4
	for _, f := range o.Fields {
		if f.NameField {
			columns = append(columns, f.Name)
			seen[f.Name] = true
			limit = 5
			break
		}
	}
	if len(b.Detail) == 0 {
		return columns
	}
	for _, row := range b.Detail[0].Rows {
		for _, name := range row {
			for _, f := range o.Fields {
				if f.Name != name || seen[name] || f.Type == "textarea" || f.Type == "address" || f.Type == "location" || f.CompoundFieldName != nil || (f.Type == "reference" && f.RelationshipName == nil) {
					continue
				}
				seen[name] = true
				columns = append(columns, name)
				if len(columns) >= limit {
					return columns
				}
			}
		}
	}
	return columns
}
