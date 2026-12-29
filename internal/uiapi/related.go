package uiapi

import (
	"net/url"
	"strings"

	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/soql"
)

// relatedInfoBase is the path of the related-list-info resource (D100-31).
const relatedInfoBase = "/services/data/v65.0/ui-api/related-list-info/"

// RelatedList is one related list of a parent object as the caller sees it:
// its id (the child relationship name), label, child object and the child's
// reference field to the parent, its columns and sort, each a bare path
// relative to the child in canonical case (Title, Campaign.StartDate), and
// whether it comes from the caller's layout (D100-26 to D100-28).
type RelatedList struct {
	ID, Label, Child, Field string
	Columns                 []string
	Sort                    []SortKey
	FromLayout              bool
}

// LayoutRelated is one RelatedList per related list of dl, in layout order.
// dl is the caller's layout (layout.ForCaller), which already left out a
// list whose child object, reference field or every column is hidden.
func LayoutRelated(dl layout.DescribeLayout) []RelatedList {
	out := make([]RelatedList, 0, len(dl.RelatedLists))
	for _, r := range dl.RelatedLists {
		rl := RelatedList{ID: r.Name, Label: r.Label, Child: r.SObject, Field: r.Field, FromLayout: true}
		for _, c := range r.Columns {
			rl.Columns = append(rl.Columns, c.Name)
		}
		for _, s := range r.Sort {
			rl.Sort = append(rl.Sort, SortKey{Field: s.Column, Desc: !s.Ascending})
		}
		out = append(out, rl)
	}
	return out
}

// FindRelated finds the related list id of the parent object (D100-27,
// D100-28): the list of the caller's layout dl named id, else a child
// relationship among rels named id that is not deprecated, that the resolved
// layout does not place (placed, matched without regard to case as
// layout.ForCaller matches it), whose child object d describes, whose
// reference field d describes on the child, and whose child has a name field
// d describes, which is then its only column, with no sort. Names match
// exactly, case included. d is the caller's describe with REST's retrieve
// check applied; anything else answers false, as an unknown id does. The
// placed check means that a list ForCaller left out answers as an unknown
// one. parent names the object rels and dl belong to.
func FindRelated(parent string, dl layout.DescribeLayout, placed []layout.RelatedList, rels []metadata.ChildRelationship, id string, d Describer) (RelatedList, bool) {
	for _, rl := range LayoutRelated(dl) {
		if rl.ID == id {
			return rl, true
		}
	}
	for _, rel := range rels {
		if rel.RelationshipName != id || rel.DeprecatedAndHidden || isPlaced(placed, rel.RelationshipName) {
			continue
		}
		child, ok := d(rel.ChildSObject)
		if !ok {
			continue
		}
		field, ok := fieldOf(child, rel.Field)
		if !ok {
			continue
		}
		names := nameFields(child)
		if len(names) == 0 {
			continue
		}
		return RelatedList{ID: rel.RelationshipName, Label: child.PluralLabel, Child: child.Name, Field: field.Name, Columns: []string{names[0]}}, true
	}
	return RelatedList{}, false
}

// isPlaced reports whether the resolved layout places the relationship name.
func isPlaced(placed []layout.RelatedList, name string) bool {
	for _, p := range placed {
		if strings.EqualFold(p.Relationship, name) {
			return true
		}
	}
	return false
}

// ParseRelatedRecordType reads recordTypeId (D100-29): its value as given,
// also an empty one, and has true when it is present. Given more than once it
// is refused, as on the layout resource (D99-42).
func ParseRelatedRecordType(q url.Values) (id string, has bool, err error) {
	values, ok := q["recordTypeId"]
	if !ok {
		return "", false, nil
	}
	if len(values) > 1 {
		return "", false, illegalValue()
	}
	return values[0], true, nil
}

// RelatedInfoParams are the checked query parameters of one related list's
// info: the names of fields and optionalFields as given, and recordTypeId.
type RelatedInfoParams struct {
	Fields, Optional []string
	RecordTypeID     string
	HasRecordType    bool
}

// ParseRelatedInfoParams reads fields, optionalFields (at most
// MaxFieldEntries together), restrictColumnsToLayout and recordTypeId
// (D100-29, D100-30). restrictColumnsToLayout is true when absent; false is
// refused, since the columns are always the layout's (G100-11). Every other
// parameter is ignored (D100-48).
func ParseRelatedInfoParams(q url.Values) (RelatedInfoParams, error) {
	var p RelatedInfoParams
	var err error
	if p.Fields, err = parseNameList(q["fields"]); err != nil {
		return RelatedInfoParams{}, err
	}
	if p.Optional, err = parseNameList(q["optionalFields"]); err != nil {
		return RelatedInfoParams{}, err
	}
	if len(p.Fields)+len(p.Optional) > MaxFieldEntries {
		return RelatedInfoParams{}, tooMany()
	}
	if err = checkRestrict(q); err != nil {
		return RelatedInfoParams{}, err
	}
	if p.RecordTypeID, p.HasRecordType, err = ParseRelatedRecordType(q); err != nil {
		return RelatedInfoParams{}, err
	}
	return p, nil
}

// ParseRelatedBatchParams reads the query of a related-list-info batch:
// restrictColumnsToLayout as ParseRelatedInfoParams checks it, so false is
// refused here too (G100-11), then recordTypeId (ParseRelatedRecordType).
// Every other parameter is ignored (D100-48).
func ParseRelatedBatchParams(q url.Values) (id string, has bool, err error) {
	if err := checkRestrict(q); err != nil {
		return "", false, err
	}
	return ParseRelatedRecordType(q)
}

// checkRestrict refuses a restrictColumnsToLayout that does not parse as a
// flag or is false: the columns are always the layout's (G100-11).
func checkRestrict(q url.Values) error {
	restrict, err := parseFlag(q, "restrictColumnsToLayout")
	if err != nil {
		return err
	}
	if _, given := q["restrictColumnsToLayout"]; given && !restrict {
		return illegalValue()
	}
	return nil
}

// ParseRelatedListNames splits the related list names of a batch, as
// ParseObjectNames splits object names, at most MaxBatchLists of them
// (D100-36). The names are returned as given.
func ParseRelatedListNames(raw string) ([]string, error) {
	if raw == "" {
		return nil, illegalValue()
	}
	if strings.Count(raw, ",")+1 > MaxBatchLists {
		return nil, tooMany()
	}
	names := strings.Split(raw, ",")
	for _, name := range names {
		if name == "" {
			return nil, illegalValue()
		}
	}
	return names, nil
}

// RelatedListInfo is the Related List Info of rl of the parent object
// (D100-30, D100-31), for the record type recordTypeID ("" for none).
// fields and optional are the request's names after the check, echoed.
// Every column, sort field and label comes from d, the caller's describe; a
// column or sort field d lacks is left out. With no sort field left, the
// order is Id ascending. When d does not describe the child object or its
// reference field, RelatedListInfo returns nil. eTag is a hash of the other
// keys.
func RelatedListInfo(parent string, rl RelatedList, recordTypeID string, fields, optional []string, d Describer) map[string]any {
	child, ok := d(rl.Child)
	if !ok {
		return nil
	}
	ref, ok := fieldOf(child, rl.Field)
	if !ok {
		return nil
	}
	columns := []any{}
	for _, name := range rl.Columns {
		f, path, ok := relatedColumn(child, name, d)
		if !ok {
			continue
		}
		var dataType any
		if t := DataType(f.Type); t != "" {
			dataType = t
		}
		columns = append(columns, map[string]any{
			"dataType":            dataType,
			"fieldApiName":        path,
			"filterable":          false,
			"label":               f.Label,
			"lookupId":            nil,
			"picklistValues":      []any{},
			"quickFilterOperator": nil,
			"sortable":            f.Sortable,
		})
	}
	order := []any{}
	for _, k := range rl.Sort {
		f, path, ok := relatedColumn(child, k.Field, d)
		if !ok {
			continue
		}
		order = append(order, map[string]any{"fieldApiName": path, "isAscending": !k.Desc, "label": f.Label})
	}
	if len(order) == 0 {
		if id, ok := fieldOf(child, "Id"); ok {
			order = append(order, map[string]any{"fieldApiName": id.Name, "isAscending": true, "label": id.Label})
		}
	}
	info := map[string]any{
		"cloneable":               false,
		"createable":              false,
		"deletable":               false,
		"displayColumns":          columns,
		"fieldApiName":            ref.Name,
		"fields":                  nonNil(fields),
		"filterLogicString":       nil,
		"filterable":              false,
		"filteredByInfo":          []any{},
		"label":                   rl.Label,
		"listReference":           relatedReferenceMap(RelatedRef{ParentObject: parent, RecordTypeID: recordTypeID, RelatedListID: rl.ID, Child: child.Name}),
		"objectApiNames":          []any{child.Name},
		"optionalFields":          nonNil(optional),
		"orderedByInfo":           order,
		"restrictColumnsToLayout": true,
		"updateable":              false,
		"userPreferences":         map[string]any{"columnWidths": map[string]any{}, "columnWrap": map[string]any{}},
		"visibility":              nil,
		"visibilityEditable":      false,
	}
	info["eTag"] = recordETag(Record(info))
	return info
}

// relatedColumn resolves a column or sort name of a related list through
// the caller's describe: a field of the child, or one hop through a lookup
// of the child with exactly one target to a field of that target, as the
// layout's columns allow. It gives the field and its canonical path.
func relatedColumn(child records.Object, name string, d Describer) (metadata.Field, string, bool) {
	hop, rest, dotted := strings.Cut(name, ".")
	if !dotted {
		f, ok := fieldOf(child, name)
		return f, f.Name, ok
	}
	if strings.Contains(rest, ".") {
		return metadata.Field{}, "", false
	}
	via, ok := relationship(child, hop)
	if !ok || len(via.ReferenceTo) != 1 {
		return metadata.Field{}, "", false
	}
	target, ok := d(via.ReferenceTo[0])
	if !ok {
		return metadata.Field{}, "", false
	}
	f, ok := fieldOf(target, rest)
	if !ok {
		return metadata.Field{}, "", false
	}
	return f, *via.RelationshipName + "." + f.Name, true
}

// RelatedListSummaries is the Related List Info Summary Collection of the
// parent object (D100-26, D100-31): one entry per list of lists that comes
// from the layout and whose child object d describes, in order. A list
// found only as a child relationship is not listed (D100-28). recordTypeID
// is the record type used (D100-29). eTag is a hash of the other keys.
func RelatedListSummaries(parent, recordTypeID string, lists []RelatedList, d Describer) map[string]any {
	entries := []any{}
	for _, rl := range lists {
		if !rl.FromLayout {
			continue
		}
		child, ok := d(rl.Child)
		if !ok {
			continue
		}
		entries = append(entries, map[string]any{
			"entityLabel":        child.Label,
			"entityLabelPlural":  child.PluralLabel,
			"fieldApiName":       rl.Field,
			"keyPrefix":          keyPrefix(child.Prefix),
			"label":              rl.Label,
			"objectApiName":      child.Name,
			"parentFieldApiName": "Id",
			"relatedListId":      rl.ID,
			"relatedListInfoUrl": relatedInfoBase + url.PathEscape(parent) + "/" + url.PathEscape(rl.ID),
			"themeInfo":          nil,
		})
	}
	out := map[string]any{
		"parentObjectApiName": parent,
		"parentRecordTypeId":  recordTypeID,
		"relatedLists":        entries,
	}
	out["eTag"] = recordETag(Record(out))
	return out
}

// RelatedSort is the sort of a related list's records (D100-34). It is
// asked, as given, when every key of asked is a path of the child object the
// caller can read (CheckPaths) that ends in a sortable field. The keys must
// already be qualified with the child object (QualifySort): a bare key fails
// the check. Otherwise, and when nothing is asked, it is the layout's sort
// qualified with the child object (nil when it has none). An unusable key
// drops the whole of asked, never with an error.
func RelatedSort(rl RelatedList, asked []SortKey, d Describer) []SortKey {
	if len(asked) > 0 && sortableKeys(rl.Child, asked, d) {
		return asked
	}
	if len(rl.Sort) == 0 {
		return nil
	}
	out, err := QualifySort(rl.Child, rl.Sort)
	if err != nil {
		return nil
	}
	return out
}

// sortableKeys reports whether every key is a path of child that CheckPaths
// accepts and whose last field is sortable.
func sortableKeys(child string, keys []SortKey, d Describer) bool {
	for _, k := range keys {
		paths, failed, err := CheckPaths([]string{child}, []string{k.Field}, nil, d)
		if err != nil || failed[child] != nil || len(paths[child]) != 1 {
			return false
		}
		f, ok := pathField(paths[child][0], d)
		if !ok || !f.Sortable {
			return false
		}
	}
	return true
}

// pathField is the field a checked path ends in, as the caller sees it.
func pathField(p Path, d Describer) (metadata.Field, bool) {
	root, ok := d(p.Object)
	if !ok || len(p.Hops) == 0 {
		return metadata.Field{}, false
	}
	owner := root
	if len(p.Hops) > 1 {
		parents := parentsOf(root, p.Hops, d)
		if len(parents) != len(p.Hops)-1 {
			return metadata.Field{}, false
		}
		owner = parents[len(parents)-1].obj
	}
	return fieldOf(owner, p.Hops[len(p.Hops)-1])
}

// RelatedQuery builds the syntax tree that reads one page of rl's records
// under the parent record parentID (D100-15, D100-34): RecordQuery's select
// list for paths, WHERE the child's reference field equals parentID as a
// string literal, ORDER BY each sort key then Id ascending (unless the last
// key is Id), LIMIT p.Size+1 so that a following row can be seen, and OFFSET
// p.Offset. The sort should have come from RelatedSort; as a second line of
// defence each key is walked again through d and left out where the walk
// fails, and what is ordered by is the walked, canonical path. It never
// builds query text. For a child object or reference field d does not
// describe it returns nil.
func RelatedQuery(rl RelatedList, parentID string, paths []Path, sort []SortKey, p Page, d Describer) *soql.Query {
	q := RecordQuery(rl.Child, nil, paths, d, false)
	if q == nil {
		return nil
	}
	child, ok := d(rl.Child)
	if !ok {
		return nil
	}
	ref, ok := fieldOf(child, rl.Field)
	if !ok {
		return nil
	}
	q.Where = &soql.Compare{Left: &soql.FieldRef{Path: []string{ref.Name}}, Op: "=", Right: stringLiteral(parentID)}
	q.OrderBy = nil
	lastID := false
	for _, k := range sort {
		segs := strings.Split(k.Field, ".")
		if !strings.EqualFold(segs[0], child.Name) {
			segs = append([]string{child.Name}, segs...)
		}
		// recheck applies the name grammar and the hop limit, then walks.
		hops, ok := recheck(child.Name, Path{Object: child.Name, Hops: segs[1:]}, d)
		if !ok {
			continue
		}
		// NULLS LAST on every key, as the app's related-list query orders
		// (web/src/records/layout.ts), so that under the layout's sort each
		// page holds the app's rows, except on Id descending (D100-32).
		q.OrderBy = append(q.OrderBy, soql.OrderItem{Value: &soql.FieldRef{Path: hops}, Desc: k.Desc, Nulls: soql.NullLast})
		lastID = len(hops) == 1 && strings.EqualFold(hops[0], "Id")
	}
	if !lastID {
		q.OrderBy = append(q.OrderBy, soql.OrderItem{Value: &soql.FieldRef{Path: []string{"Id"}}})
	}
	limit, offset := p.Size+1, p.Offset
	q.Limit, q.Offset = &limit, &offset
	return q
}
