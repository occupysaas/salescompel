package uiapi

import (
	"net/url"
	"strconv"
	"strings"

	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// LayoutParams are the query parameters of layout/{object} (D99-38).
// RecordTypeID is the raw value as given, also when it is empty; the caller
// checks it after the object (D99-05, D99-07).
type LayoutParams struct {
	Mode, RecordTypeID string
	HasRecordType      bool
}

// ParseLayoutParams reads layoutType, mode, formFactor and recordTypeId.
// layoutType takes only Full, mode View, Edit or Create (View when absent),
// formFactor only Large, each without regard to case; anything else, and any
// of the four given more than once, answers 400 (D99-38, D99-42). Parameters
// it does not know are ignored.
func ParseLayoutParams(q url.Values) (LayoutParams, error) {
	for _, name := range []string{"layoutType", "mode", "formFactor", "recordTypeId"} {
		if len(q[name]) > 1 {
			return LayoutParams{}, illegalValue()
		}
	}
	if v, ok := q["layoutType"]; ok && strings.ToLower(v[0]) != "full" {
		return LayoutParams{}, illegalValue()
	}
	if v, ok := q["formFactor"]; ok && strings.ToLower(v[0]) != "large" {
		return LayoutParams{}, illegalValue()
	}
	p := LayoutParams{Mode: "View"}
	if v, ok := q["mode"]; ok {
		modes := map[string]string{"view": "View", "edit": "Edit", "create": "Create"}
		if p.Mode, ok = modes[strings.ToLower(v[0])]; !ok {
			return LayoutParams{}, illegalValue()
		}
	}
	if v, ok := q["recordTypeId"]; ok {
		p.RecordTypeID, p.HasRecordType = v[0], true
	}
	return p, nil
}

// ModeSections are the sections of l that mode shows, and their kind for
// section ids: View shows the detail sections ("D"); Edit and Create show
// the edit sections ("E"), or the detail sections where l has no edit
// section, as the app's own forms do (seeded layouts store none). l is the
// caller's layout (layout.ForCaller), which drops a section whose fields are
// all hidden from the caller, so the fallback goes by the edit sections the
// caller sees, not by those the layout stores. An unknown mode shows nothing
// (D99-38).
func ModeSections(l layout.DescribeLayout, mode string) ([]layout.LayoutSection, string) {
	switch mode {
	case "View":
		return l.DetailLayoutSections, "D"
	case "Edit", "Create":
		if len(l.EditLayoutSections) > 0 {
			return l.EditLayoutSections, "E"
		}
		return l.DetailLayoutSections, "D"
	}
	return nil, ""
}

// RecordLayout is the UI API's RecordLayout of l in mode for recordTypeID
// (D99-38, D99-39, D99-42). d is the caller's describe of the object, so l
// already holds only the fields the caller can read, with editability
// masked for the caller; catalog is the catalog's own object. View uses the
// detail sections, Edit and Create the edit sections, or the detail
// sections where the caller sees none (ModeSections). Create leaves out an
// item whose field the catalog marks as not createable, since no one can
// create it; a field only this caller can't create stays, read-only. A row
// left without items is dropped, and a section left without rows.
func RecordLayout(l layout.DescribeLayout, mode, recordTypeID string, d, catalog records.Object) map[string]any {
	source, kind := ModeSections(l, mode)
	sections := []any{}
	for i, s := range source {
		rows := []any{}
		for _, row := range s.LayoutRows {
			items := []any{}
			for _, item := range row.LayoutItems {
				if out, ok := layoutItem(item, mode, d, catalog); ok {
					items = append(items, out)
				}
			}
			if len(items) > 0 {
				rows = append(rows, map[string]any{"layoutItems": items})
			}
		}
		if len(rows) == 0 {
			continue
		}
		sections = append(sections, map[string]any{
			"collapsible": false,
			"columns":     s.Columns,
			"heading":     s.Heading,
			"id":          l.ID + "-" + kind + strconv.Itoa(i+1),
			"layoutRows":  rows,
			"rows":        len(rows),
			"tabOrder":    "LeftRight",
			"useHeading":  s.UseHeading,
		})
	}
	out := map[string]any{
		"id":            l.ID,
		"layoutType":    "Full",
		"mode":          mode,
		"objectApiName": d.Name,
		"recordTypeId":  recordTypeID,
		"saveOptions":   []any{},
		"sections":      sections,
	}
	out["eTag"] = recordETag(Record(out))
	return out
}

// layoutItem is one item of a RecordLayout. ok is false for an item that
// places no field, and in Create for a field the catalog doesn't know or
// marks as not createable.
func layoutItem(item layout.LayoutItem, mode string, d, catalog records.Object) (map[string]any, bool) {
	name := ""
	for _, c := range item.LayoutComponents {
		if c.Type == "Field" && c.Value != "" {
			name = c.Value
			break
		}
	}
	if name == "" {
		return nil, false
	}
	if mode == "Create" && createSkips(catalog, name) {
		return nil, false
	}
	var lookup any
	sortable := false
	if f, ok := layoutField(d, name); ok {
		name, sortable = f.Name, f.Sortable
		if f.Type == "reference" {
			lookup = f.Name
		}
	}
	editable := item.EditableForUpdate
	if mode == "Create" {
		editable = item.EditableForNew
	}
	behavior := "Readonly"
	switch {
	case editable && item.Required:
		behavior = "Required"
	case editable:
		behavior = "Edit"
	}
	return map[string]any{
		"editableForNew":    item.EditableForNew,
		"editableForUpdate": item.EditableForUpdate,
		"label":             item.Label,
		"layoutComponents": []any{map[string]any{
			"apiName":       name,
			"componentType": "Field",
			"label":         item.Label,
		}},
		"lookupIdApiName": lookup,
		"required":        item.Required,
		"sortable":        sortable,
		"uiBehavior":      behavior,
	}, true
}

// createSkips reports whether Create leaves out the field name: catalog,
// the catalog's own object, doesn't know it or marks it as not createable,
// so no one can create it (D99-38).
func createSkips(catalog records.Object, name string) bool {
	f, ok := layoutField(catalog, name)
	return !ok || !f.Createable
}

// layoutField is o's field name, matched without regard to case.
func layoutField(o records.Object, name string) (metadata.Field, bool) {
	for _, f := range o.Fields {
		if strings.EqualFold(f.Name, name) {
			return f, true
		}
	}
	return metadata.Field{}, false
}
