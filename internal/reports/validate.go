package reports

import (
	"strings"

	"salescompel/internal/fieldtype"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
)

// Validate checks catalog existence and types, never the saving user's access.
// Date grouping defaults are written into the supplied Groupings slice.
// Setup objects and the flow views are not reportable.
// spec: rpt-01, rpt-02, rpt-05
func Validate(snap metadata.Snapshot, d Definition) ([]Path, error) {
	base, e := snap.Object(d.Object)
	if e != nil || !base.Queryable || metadata.IsSetupObject(base.Name) || base.Schema == metadata.SetupSchema || metadata.IsFlowView(base.Name) {
		return nil, integrity("object")
	}
	if d.Format != "Tabular" && d.Format != "Summary" {
		return nil, integrity("format")
	}
	if len(d.Columns) < 1 || len(d.Columns) > 30 {
		return nil, integrity("columns")
	}
	if len(d.Filters) > 10 {
		return nil, integrity("filters")
	}
	if len(d.Measures) > 5 {
		return nil, integrity("measures")
	}
	if (d.Format == "Tabular" && (len(d.Groupings) > 0 || d.ShowDetails)) || (d.Format == "Summary" && (len(d.Groupings) < 1 || len(d.Groupings) > 2)) {
		return nil, integrity("groupings")
	}
	if d.Scope != "Everything" && d.Scope != "Mine" {
		return nil, integrity("scope")
	}
	if _, ok := listviews.Field(base, "OwnerId"); d.Scope == "Mine" && !ok {
		return nil, integrity("scope")
	}
	paths := []Path{}
	seen := map[string]bool{}
	resolve := func(raw, part string) (Path, error) {
		p, e := ResolvePath(snap, base, raw)
		if e != nil {
			return Path{}, integrity(part)
		}
		key := strings.ToLower(p.SOQL)
		if !seen[key] {
			paths = append(paths, p)
			seen[key] = true
		}
		return p, nil
	}
	columns := map[string]bool{}
	for _, raw := range d.Columns {
		p, e := resolve(raw, "columns")
		if e != nil {
			return nil, e
		}
		key := strings.ToLower(p.SOQL)
		if columns[key] || p.Field.Type == "address" || p.Field.Type == "location" || p.Field.Kind() == fieldtype.Address || p.Field.Kind() == fieldtype.Geolocation {
			return nil, integrity("columns")
		}
		columns[key] = true
	}
	for _, f := range d.Filters {
		p, e := resolve(f.Field, "filter")
		if e != nil {
			return nil, e
		}
		if !listviews.ValidFilter(p.Field, f.Operation, f.Value) {
			return nil, integrity("filter")
		}
	}
	groups := map[string]bool{}
	for i, g := range d.Groupings {
		p, e := resolve(g.Path, "grouping")
		if e != nil {
			return nil, e
		}
		date := p.Field.Kind() == fieldtype.Date || p.Field.Kind() == fieldtype.DateTime
		if (!p.Field.Groupable && !date) || groups[p.SOQL] || (g.Order != "ASC" && g.Order != "DESC") {
			return nil, integrity("grouping")
		}
		groups[p.SOQL] = true
		if !date && g.DateGranularity != "" {
			return nil, integrity("date granularity")
		}
		if date {
			switch g.DateGranularity {
			case "":
				d.Groupings[i].DateGranularity = "Day"
			case "Day", "Month", "Quarter", "Year":
			default:
				return nil, integrity("date granularity")
			}
		}
	}
	for _, m := range d.Measures {
		p, e := resolve(m.Path, "measure")
		if e != nil {
			return nil, e
		}
		if !validMeasure(m.Function, p.Field.Kind()) {
			return nil, integrity("measure")
		}
	}
	if d.SortPath != "" {
		p, e := resolve(d.SortPath, "sort")
		if e != nil {
			return nil, e
		}
		if !columns[strings.ToLower(p.SOQL)] || !p.Field.Sortable {
			return nil, integrity("sort")
		}
		if d.SortDirection != "ASC" && d.SortDirection != "DESC" {
			return nil, integrity("sort direction")
		}
	} else if d.SortDirection != "" {
		return nil, integrity("sort")
	}
	return paths, nil
}

// Keep the MIN/MAX allowlist aligned with soql.checkAggKind/minMaxKind.
// spec: rpt-01
func validMeasure(fn string, k fieldtype.Kind) bool {
	switch fn {
	case "SUM", "AVG":
		return k.Numeric()
	case "MIN", "MAX":
		switch k {
		case fieldtype.Number, fieldtype.Currency, fieldtype.Percent, fieldtype.Date, fieldtype.DateTime, fieldtype.Text, fieldtype.TextArea, fieldtype.Email, fieldtype.Phone, fieldtype.Url, fieldtype.AutoNumber, fieldtype.PersonName, fieldtype.Picklist:
			return true
		}
	}
	return false
}
