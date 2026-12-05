package reports

import (
	"strings"

	"salescompel/internal/metadata"
)

// referencePaths supplies the visible target identity and display name.
func referencePaths(p Path) []string {
	if !p.Field.Kind().Reference() || p.Field.RelationshipName == nil {
		return nil
	}
	prefix := strings.TrimSuffix(p.SOQL, p.Field.Name) + *p.Field.RelationshipName
	return []string{prefix + ".Id", prefix + ".Name"}
}

// spec: rpt-03, rpt-05, rpt-06
func detailCell(record map[string]any, p Path) any {
	if paths := referencePaths(p); len(paths) > 0 {
		id := pathValue(record, paths[0])
		if id == nil {
			return nil
		}
		return map[string]any{"id": id, "name": pathValue(record, paths[1])}
	}
	value := pathValue(record, p.SOQL)
	if text, ok := value.(string); ok {
		for _, item := range p.Field.PicklistValues {
			if item.Value == text {
				return item.Label
			}
		}
	}
	return value
}

// attachDetails leaves aggregate groups and totals unchanged.
// spec: rpt-06
func attachDetails(out *Result, snap metadata.Snapshot, d Definition, rows []map[string]any) {
records:
	for _, record := range rows {
		row := make([]any, len(d.Columns))
		for i, raw := range d.Columns {
			row[i] = detailCell(record, resolved(snap, d, raw))
		}
		if d.Format == "Tabular" {
			out.Rows = append(out.Rows, row)
			continue
		}
		groups := out.Groups
		for level, g := range d.Groupings {
			key, _ := groupParts(snap, d, g, level, record, true)
			matched := false
			for i := range groups {
				if groups[i].Key[level] == key {
					matched = true
					if level == len(d.Groupings)-1 {
						groups[i].Rows = append(groups[i].Rows, row)
					} else {
						groups = groups[i].Groups
					}
					break
				}
			}
			// A READ COMMITTED detail query may observe a newly created group.
			// Its totals are absent from this result, so omit that detail row.
			if !matched {
				continue records
			}
		}
	}
}
