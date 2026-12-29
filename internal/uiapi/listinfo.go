package uiapi

import (
	"net/url"
	"strconv"
	"strings"

	"salescompel/internal/fieldtype"
	"salescompel/internal/listviews"
	"salescompel/internal/records"
)

// listUIBase is the path of the list-ui resource (D100-16, D100-23).
const listUIBase = "/services/data/v65.0/ui-api/list-ui/"

// recentAPIName is the API name the Recent built-in is answered with
// (D100-06).
const recentAPIName = "__Recent"

// filterOperators maps each stored filter operation to the operator name of
// a filteredByInfo entry: the operation with its first letter in upper case
// (the record's operator table). An operation missing here is left out.
var filterOperators = map[string]string{
	"equals":         "Equals",
	"notEqual":       "NotEqual",
	"lessThan":       "LessThan",
	"greaterThan":    "GreaterThan",
	"lessOrEqual":    "LessOrEqual",
	"greaterOrEqual": "GreaterOrEqual",
	"contains":       "Contains",
	"notContain":     "NotContain",
	"startsWith":     "StartsWith",
	"includes":       "Includes",
	"excludes":       "Excludes",
}

// ListReference is the listReference of the list view v of object: its id,
// its developer name or __Recent for the Recent built-in (D100-06), and the
// type "mru" for the Recent built-in, "listView" for every other view.
func ListReference(v listviews.View, object string) ListRef {
	ref := ListRef{ID: v.ID, APIName: v.DeveloperName, Object: object, Type: "listView"}
	if v.Builtin == "Recent" {
		ref.APIName, ref.Type = recentAPIName, "mru"
	}
	return ref
}

// listReferenceMap is the listReference of a list view, shared by List Info
// and the List Record Collection.
func listReferenceMap(ref ListRef) map[string]any {
	return map[string]any{
		"id":              nullable(ref.ID),
		"listViewApiName": ref.APIName,
		"objectApiName":   ref.Object,
		"type":            ref.Type,
	}
}

// ListInfo is the List Info of a list view of o (D100-20, D100-21).
// prepared is the view as the platform prepared it for the caller: hidden
// columns already left out, the sort already the fallback, a filter on a
// hidden field already refused. Every field and label comes from d, the
// caller's describe, written with its canonical name; a column, filter or
// sort field d lacks is left out. When d does not describe o, ListInfo
// returns nil, as RecordQuery does. eTag is a hash of the other keys.
func ListInfo(o records.Object, prepared listviews.View, d Describer) map[string]any {
	described, ok := d(o.Name)
	if !ok {
		return nil
	}
	ref := ListReference(prepared, o.Name)
	columns := displayColumns(described, prepared.Columns)
	filters := filteredBy(described, prepared.Filters)
	order := orderedBy(described, prepared)
	var scope any
	if prepared.FilterScope == "Mine" {
		scope = map[string]any{"apiName": "mine", "entity": nil, "label": nil, "relatedEntity": nil}
	}
	visibility := "Public"
	if prepared.Visibility == "Private" {
		visibility = "Private"
	}
	info := map[string]any{
		"cloneable":          false,
		"createable":         false,
		"deletable":          false,
		"displayColumns":     columns,
		"filterLogicString":  nil,
		"filteredByInfo":     filters,
		"hasMassActions":     false,
		"id":                 nullable(prepared.ID),
		"inlineEditDetails":  map[string]any{"message": nil, "state": "Disabled"},
		"label":              prepared.Label,
		"listReference":      listReferenceMap(ref),
		"listShares":         []any{},
		"listViewApiName":    ref.APIName,
		"objectApiNames":     []any{o.Name},
		"orderedByInfo":      order,
		"scope":              scope,
		"searchable":         false,
		"updateable":         false,
		"userPreferences":    map[string]any{"columnWidths": map[string]any{}, "columnWrap": map[string]any{}},
		"visibility":         visibility,
		"visibilityEditable": false,
	}
	info["eTag"] = recordETag(Record(info))
	return info
}

// displayColumns is one entry per column of names that o describes, in
// order.
func displayColumns(o records.Object, names []string) []any {
	out := []any{}
	for _, name := range names {
		f, ok := fieldOf(o, name)
		if !ok {
			continue
		}
		out = append(out, map[string]any{
			"fieldApiName":         f.Name,
			"inlineEditAttributes": map[string]any{},
			"label":                f.Label,
			"lookupId":             nil,
			"searchable":           false,
			"sortable":             f.Sortable,
		})
	}
	return out
}

// filteredBy is one entry per filter on a field o describes and with a known
// operation, in order. On a picklist or multi-select picklist field,
// operandLabels is the stored value split at commas, each element trimmed,
// as the list view engine splits it; on any other field it is the stored
// value as one operand. An empty value is one empty operand on every field.
func filteredBy(o records.Object, filters []listviews.Filter) []any {
	out := []any{}
	for _, filter := range filters {
		f, ok := fieldOf(o, filter.Field)
		operator, known := filterOperators[filter.Operation]
		if !ok || !known {
			continue
		}
		operands := []any{filter.Value}
		if f.Kind() == fieldtype.Picklist || f.Kind() == fieldtype.MultiselectPicklist {
			operands = []any{}
			for _, s := range strings.Split(filter.Value, ",") {
				operands = append(operands, strings.TrimSpace(s))
			}
		}
		out = append(out, map[string]any{
			"fieldApiName":  f.Name,
			"label":         f.Label,
			"operandLabels": operands,
			"operator":      operator,
		})
	}
	return out
}

// orderedBy is the one sort of v when o describes its field, else empty. The
// Recent built-in's is always empty: its rows are in recency order whatever
// the stored sort (D100-19).
func orderedBy(o records.Object, v listviews.View) []any {
	if v.Builtin == "Recent" {
		return []any{}
	}
	f, ok := fieldOf(o, v.SortField)
	if !ok {
		return []any{}
	}
	return []any{map[string]any{
		"fieldApiName": f.Name,
		"isAscending":  v.SortDirection != "DESC",
		"label":        f.Label,
	}}
}

// ListSummaries is the List View Summary Collection of object (D100-23).
// views are the views the caller may see, in the order to answer them; q,
// when not empty, keeps those whose label contains it, case ignored and
// every character literal. p is the page of the kept views; nextPageToken is
// set only when a kept view follows and its offset is within pg.MaxOffset.
// eTag is a hash of the other keys.
func ListSummaries(object string, views []listviews.View, p Page, pg Paging, q string, recentOnly bool) map[string]any {
	needle := strings.ToLower(q)
	var kept []listviews.View
	for _, v := range views {
		if needle == "" || strings.Contains(strings.ToLower(v.Label), needle) {
			kept = append(kept, v)
		}
	}
	start := min(max(p.Offset, 0), len(kept))
	end := max(start, min(start+p.Size, len(kept)))
	lists := []any{}
	for _, v := range kept[start:end] {
		lists = append(lists, map[string]any{
			"apiName":   ListReference(v, object).APIName,
			"id":        v.ID,
			"label":     v.Label,
			"listUiUrl": listUIBase + url.PathEscape(v.ID),
		})
	}
	out := map[string]any{
		"count":             len(lists),
		"currentPageToken":  strconv.Itoa(p.Offset),
		"currentPageUrl":    summaryURL(object, p.Size, p.Offset, q, recentOnly),
		"lists":             lists,
		"nextPageToken":     nil,
		"nextPageUrl":       nil,
		"objectApiName":     object,
		"pageSize":          p.Size,
		"previousPageToken": nil,
		"previousPageUrl":   nil,
		"queryString":       nullable(q),
		"recentListsOnly":   recentOnly,
	}
	if next := p.Offset + p.Size; next < len(kept) && next <= pg.MaxOffset {
		out["nextPageToken"] = strconv.Itoa(next)
		out["nextPageUrl"] = summaryURL(object, p.Size, next, q, recentOnly)
	}
	if p.Offset > 0 {
		previous := max(0, p.Offset-p.Size)
		out["previousPageToken"] = strconv.Itoa(previous)
		out["previousPageUrl"] = summaryURL(object, p.Size, previous, q, recentOnly)
	}
	out["eTag"] = recordETag(Record(out))
	return out
}

// summaryURL is the path of one page of an object's list summaries: the page
// size and token, q when given and recentListsOnly when true.
func summaryURL(object string, size, offset int, q string, recentOnly bool) string {
	values := url.Values{}
	values.Set("pageSize", strconv.Itoa(size))
	values.Set("pageToken", strconv.Itoa(offset))
	if q != "" {
		values.Set("q", q)
	}
	if recentOnly {
		values.Set("recentListsOnly", "true")
	}
	return listUIBase + url.PathEscape(object) + "?" + values.Encode()
}
