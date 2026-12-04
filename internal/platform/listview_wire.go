package platform

import (
	"fmt"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"strconv"
	"strings"
	"time"
)

func listViewEntry(v listviews.View) map[string]any {
	url := apiBase + "sobjects/" + v.Object + "/listviews/" + v.ID
	return map[string]any{"describeUrl": url + "/describe", "developerName": v.DeveloperName, "id": v.ID, "label": v.Label, "resultsUrl": url + "/results", "soqlCompatible": true, "url": url}
}
func listViewColumns(p Principal, o metadata.Object, v listviews.View) []map[string]any {
	out := []map[string]any{}
	names := []string{}
	seen := map[string]bool{}
	hidden := map[string]bool{"Id": true, "CreatedDate": true, "LastModifiedDate": true, "SystemModstamp": true}
	for _, name := range v.Columns {
		f, ok := listviews.Field(o, name)
		if ok && !hidden[f.Name] && !seen[f.Name] {
			names = append(names, f.Name)
			seen[f.Name] = true
		}
	}
	for _, name := range []string{"Id", "CreatedDate", "LastModifiedDate", "SystemModstamp"} {
		if f, ok := listviews.Field(o, name); ok && p.Perms.FieldRead(o.Name, f) {
			names = append(names, f.Name)
		}
	}
	for _, name := range names {
		f, _ := listviews.Field(o, name)
		var dir, index any
		if strings.EqualFold(name, v.SortField) {
			dir = "ascending"
			if v.SortDirection == "DESC" {
				dir = "descending"
			}
			index = 0
		} else if name == "Id" {
			dir = "ascending"
			index = 1
		}
		asc, desc := "Z-A", "A-Z"
		// Numeric and temporal labels are assumed candidate values; D42-05
		// observed only the string labels. See compatibility gap G42-42.
		if f.Kind().Numeric() {
			asc, desc = "High to Low", "Low to High"
		}
		if f.Type == "date" || f.Type == "datetime" {
			asc, desc = "Newest to Oldest", "Oldest to Newest"
		}
		out = append(out, map[string]any{"ascendingLabel": asc, "descendingLabel": desc, "fieldNameOrPath": name, "hidden": hidden[name], "label": f.Label, "searchable": f.Filterable, "selectListItem": name, "sortDirection": dir, "sortIndex": index, "sortable": f.Sortable, "type": f.Type})
	}
	return out
}
func listViewDescribe(o metadata.Object, v listviews.View, query string, columns []map[string]any) map[string]any {
	scope := "everything"
	if v.FilterScope == "Mine" {
		scope = "mine"
	}
	if v.Builtin == "Recent" {
		scope = "mru"
	}
	conditions := []any{}
	for _, f := range v.Filters {
		field, _ := listviews.Field(o, f.Field)
		values := []string{f.Value}
		if field.Type == "picklist" || field.Type == "multipicklist" {
			values = strings.Split(f.Value, ",")
			for i := range values {
				values[i] = strings.TrimSpace(values[i])
			}
		}
		conditions = append(conditions, map[string]any{"field": field.Name, "operator": f.Operation, "values": values})
	}
	var where any = map[string]any{"conditions": conditions, "conjunction": "and"}
	if len(conditions) == 1 {
		where = conditions[0]
	}
	field, _ := listviews.Field(o, v.SortField)
	direction, nulls := "ascending", "first"
	if v.SortDirection == "DESC" {
		direction, nulls = "descending", "last"
	}
	order := []any{map[string]any{"fieldNameOrPath": field.Name, "nullsPosition": nulls, "sortDirection": direction}}
	if field.Name != "Id" {
		order = append(order, map[string]any{"fieldNameOrPath": "Id", "nullsPosition": "first", "sortDirection": "ascending"})
	}
	return map[string]any{"columns": columns, "id": v.ID[:15], "orderBy": order, "query": query, "relatedEntityId": nil, "scope": scope, "scopeEntityId": nil, "sobjectType": o.Name, "whereCondition": where}
}
func listViewValue(f metadata.Field, v any) any {
	if v == nil {
		return nil
	}
	if f.Type == "datetime" {
		if s, ok := v.(string); ok {
			if at, e := time.Parse(time.RFC3339Nano, s); e == nil {
				return at.UTC().Format("Mon Jan 02 15:04:05 GMT 2006")
			}
		}
	}
	switch value := v.(type) {
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case string:
		return v
	default:
		return fmt.Sprint(v)
	}
}
