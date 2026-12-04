package dashboards

import (
	"regexp"
	"salescompel/internal/contract"
	"salescompel/internal/reports"
	"strings"
	"unicode/utf8"
)

var developerName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,79}$`)

func integrity(part string) error {
	return contract.Invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid dashboard "+part)
}

// Validate checks components against viewable, unredacted source reports.
// spec: dsh-01, dsh-02
func Validate(d Dashboard, sources map[string]reports.Report) error {
	if !developerName.MatchString(d.DeveloperName) || strings.TrimSpace(d.Label) == "" || utf8.RuneCountInString(d.Label) > 80 || strings.ContainsRune(d.Label, 0) || strings.ContainsRune(d.Description, 0) {
		return integrity("name or label")
	}
	if d.Folder != "Private" && d.Folder != "Public" {
		return integrity("folder")
	}
	if len(d.Components) < 1 || len(d.Components) > 12 {
		return integrity("components")
	}
	for i, c := range d.Components {
		r, ok := sources[c.ReportID]
		if !ok {
			return integrity("report")
		}
		if e := validateComponent(c, r.Definition); e != nil {
			return e
		}
		if d.Folder == "Public" && r.Folder != "Public" {
			return integrity("private source report")
		}
		if strings.ContainsRune(c.Title, 0) {
			return integrity("component title")
		}
		if c.SortDir == "" {
			d.Components[i].SortDir = "DESC"
		} else if c.SortDir != "ASC" && c.SortDir != "DESC" {
			return integrity("sort direction")
		}
	}
	return nil
}
func validateComponent(c Component, d reports.Definition) error {
	switch c.Type {
	case "Metric":
	case "Table", "BarChart":
		if d.Format != "Summary" {
			return integrity("component source format")
		}
	default:
		return integrity("component type")
	}
	if c.Measure < -1 || c.Measure >= len(d.Measures) {
		return integrity("measure")
	}
	return nil
}
