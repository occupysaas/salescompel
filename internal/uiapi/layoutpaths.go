package uiapi

import (
	"strings"

	"salescompel/internal/layout"
	"salescompel/internal/records"
)

// LayoutPaths lists the fields a layout places in each mode, as names of the
// form object.Field for CheckPaths (D99-15). Each mode reads the sections
// ModeSections gives it; Create leaves out what RecordLayout leaves out
// there, a field catalog (the catalog's own object) marks as not createable.
// Modes are read in the order given; an unknown mode adds nothing. Names are
// deduplicated without regard to case, keeping the first. It returns nil
// when the layout places no field.
func LayoutPaths(l layout.DescribeLayout, object string, modes []string, catalog records.Object) []string {
	var out []string
	seen := map[string]bool{}
	for _, mode := range modes {
		sections, _ := ModeSections(l, mode)
		for _, s := range sections {
			for _, row := range s.LayoutRows {
				for _, item := range row.LayoutItems {
					for _, c := range item.LayoutComponents {
						if c.Type != "Field" || c.Value == "" || mode == "Create" && createSkips(catalog, c.Value) {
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
