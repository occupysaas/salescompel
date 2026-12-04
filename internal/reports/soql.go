package reports

import (
	"fmt"
	"strings"

	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
)

func resolved(s metadata.Snapshot, d Definition, raw string) Path {
	base, _ := s.Object(d.Object)
	// The saved path is limited to two hops. Its generated lookup label may
	// need one extra hop; this private expansion does not widen Validate.
	parts := strings.Split(raw, ".")
	if len(parts) == 4 {
		head, e := ResolvePath(s, base, strings.Join(parts[:2], ".")+".Id")
		if e != nil {
			return Path{}
		}
		tail, e := ResolvePath(s, head.Object, strings.Join(parts[2:], "."))
		if e != nil {
			return Path{}
		}
		tail.Hops = append(head.Hops, tail.Hops...)
		tail.Raw = raw
		tail.SOQL = strings.TrimSuffix(head.SOQL, ".Id") + "." + tail.SOQL
		return tail
	}
	p, _ := ResolvePath(s, base, raw)
	return p
}
func quote(s string) string { return "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(s) + "'" }
func conditions(s metadata.Snapshot, d Definition, user string) (string, error) {
	parts := []string{}
	for _, f := range d.Filters {
		p := resolved(s, d, f.Field)
		q, e := listviews.FilterSOQL(p.SOQL, p.Field, f)
		if e != nil {
			return "", integrity("filter")
		}
		parts = append(parts, q)
	}
	if d.Scope == "Mine" {
		parts = append(parts, "OwnerId = "+quote(user))
	}
	if len(parts) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(parts, " AND "), nil
}

// groupExpressions also supplies the keys needed for exact aggregate decoding.
// OwnerId deliberately remains an identity-only grouping (rpt-03 setup rule).
func groupExpressions(s metadata.Snapshot, d Definition, g Grouping) []string {
	p := resolved(s, d, g.Path)
	path := p.SOQL
	switch g.DateGranularity {
	case "Day":
		return []string{"DAY_ONLY(" + path + ")"}
	case "Month":
		return []string{"CALENDAR_YEAR(" + path + ")", "CALENDAR_MONTH(" + path + ")"}
	case "Quarter":
		return []string{"CALENDAR_YEAR(" + path + ")", "CALENDAR_QUARTER(" + path + ")"}
	case "Year":
		return []string{"CALENDAR_YEAR(" + path + ")"}
	}
	if p.Field.Kind().Reference() && !strings.EqualFold(p.Field.Name, "OwnerId") && p.Field.RelationshipName != nil {
		prefix := strings.TrimSuffix(path, p.Field.Name) + *p.Field.RelationshipName
		return []string{prefix + ".Id", prefix + ".Name"}
	}
	return []string{path}
}
func aggregateSelect(s metadata.Snapshot, d Definition) ([]string, []string) {
	cols := []string{"COUNT(Id) n"}
	groups := []string{}
	for i, g := range d.Groupings {
		for j, expr := range groupExpressions(s, d, g) {
			groups = append(groups, expr)
			if strings.Contains(expr, "(") {
				cols = append(cols, fmt.Sprintf("%s g%d_%d", expr, i, j))
			} else {
				cols = append(cols, expr)
			}
		}
	}
	sums := map[string]string{}
	for i, m := range d.Measures {
		p := resolved(s, d, m.Path)
		fn := m.Function
		if fn == "AVG" {
			fn = "SUM"
		}
		expr := fn + "(" + p.SOQL + ")"
		if _, ok := sums[expr]; !ok {
			sums[expr] = fmt.Sprintf("m%d", i)
			cols = append(cols, expr+" "+sums[expr])
		}
		if m.Function == "AVG" {
			cols = append(cols, fmt.Sprintf("COUNT(%s) c%d", p.SOQL, i))
		}
	}
	return cols, groups
}

// spec: rpt-04, rpt-05
func totalsSOQL(s metadata.Snapshot, d Definition, user string) (string, error) {
	cols, groups := aggregateSelect(s, d)
	where, e := conditions(s, d, user)
	if e != nil {
		return "", e
	}
	q := "SELECT " + strings.Join(cols, ", ") + " FROM " + d.Object + where
	if len(groups) > 0 {
		q += " GROUP BY " + strings.Join(groups, ", ")
	}
	return q, nil
}

// spec: rpt-06
func detailSOQL(s metadata.Snapshot, d Definition, user string, limit int) (string, error) {
	cols := []string{}
	seen := map[string]bool{}
	add := func(path string) {
		if !seen[path] {
			cols = append(cols, path)
			seen[path] = true
		}
	}
	for _, raw := range d.Columns {
		p := resolved(s, d, raw)
		add(p.SOQL)
		for _, dependency := range referencePaths(p) {
			add(dependency)
		}
	}
	orders := []string{}
	for _, g := range d.Groupings {
		p := resolved(s, d, g.Path)
		add(p.SOQL)
		orders = append(orders, p.SOQL+" "+g.Order+" NULLS LAST")
		for _, expr := range groupExpressions(s, d, g) {
			if !strings.Contains(expr, "(") {
				add(expr)
			}
		}
	}
	if d.SortPath != "" {
		orders = append(orders, resolved(s, d, d.SortPath).SOQL+" "+d.SortDirection+" NULLS LAST")
	}
	if len(cols) == 0 {
		add("Id")
	}
	if len(orders) == 0 {
		orders = append(orders, "Id ASC NULLS LAST")
	}
	where, e := conditions(s, d, user)
	if e != nil {
		return "", e
	}
	return "SELECT " + strings.Join(cols, ", ") + " FROM " + d.Object + where + " ORDER BY " + strings.Join(orders, ", ") + fmt.Sprintf(" LIMIT %d", limit+1), nil
}
