package uiapi

import (
	"strings"

	"salescompel/internal/layout"
)

// LayoutPaths lists the fields a layout places in each mode, as names of the
// form object.Field for CheckPaths (D99-15). View reads the detail sections,
// Edit and Create the edit sections. Modes are read in the order given; an
// unknown mode adds nothing. Names are deduplicated without regard to case,
// keeping the first. It returns nil when the layout places no field.
func LayoutPaths(l layout.DescribeLayout, object string, modes []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, mode := range modes {
		var sections []layout.LayoutSection
		switch mode {
		case "View":
			sections = l.DetailLayoutSections
		case "Edit", "Create":
			sections = l.EditLayoutSections
		default:
			continue
		}
		for _, s := range sections {
			for _, row := range s.LayoutRows {
				for _, item := range row.LayoutItems {
					for _, c := range item.LayoutComponents {
						if c.Type != "Field" || c.Value == "" {
							continue
						}
						name := object + "." + c.Value
						if key := strings.ToLower(name); !seen[key] {
							seen[key] = true
							out = append(out, name)
						}
					}
				}
			}
		}
	}
	return out
}
