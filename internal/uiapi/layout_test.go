package uiapi

import (
	"net/url"
	"reflect"
	"testing"

	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// layoutTestItem is a layout item placing name, with the given editability.
func layoutTestItem(name string, forNew, forUpdate, required bool) layout.LayoutItem {
	return layout.LayoutItem{
		Label:             name + " label",
		EditableForNew:    forNew,
		EditableForUpdate: forUpdate,
		Required:          required,
		LayoutComponents:  []layout.LayoutComponent{{Type: "Field", Value: name}},
	}
}

// layoutTestRows puts each item into a row of its own.
func layoutTestRows(items ...layout.LayoutItem) []layout.LayoutRow {
	rows := make([]layout.LayoutRow, 0, len(items))
	for _, item := range items {
		rows = append(rows, layout.LayoutRow{LayoutItems: []layout.LayoutItem{item}})
	}
	return rows
}

// layoutTestObjects are the caller's describe and the catalog's object of
// the test layout: Score__c (a formula) and Number__c (an auto-number) are
// createable by no one.
func layoutTestObjects() (d, catalog records.Object) {
	d = records.Object{Name: "Account", Fields: []metadata.Field{
		{Name: "Name", Type: "string", Sortable: true},
		{Name: "OwnerId", Type: "reference"},
		{Name: "Score__c", Type: "double", Calculated: true},
		{Name: "Locked__c", Type: "string"},
		{Name: "Number__c", Type: "string", AutoNumber: true},
	}}
	catalog = records.Object{Name: "Account", Fields: []metadata.Field{
		{Name: "Name", Type: "string", Createable: true},
		{Name: "OwnerId", Type: "reference", Createable: true},
		{Name: "Score__c", Type: "double", Calculated: true},
		{Name: "Locked__c", Type: "string", Createable: true},
		{Name: "Number__c", Type: "string", AutoNumber: true},
	}}
	return d, catalog
}

func layoutTestLayout() layout.DescribeLayout {
	return layout.DescribeLayout{
		ID: "00h000000000000AAA",
		DetailLayoutSections: []layout.LayoutSection{{
			Heading:    "Detail",
			UseHeading: true,
			Columns:    2,
			LayoutRows: layoutTestRows(layoutTestItem("Name", true, true, true), layoutTestItem("Score__c", false, false, false)),
		}},
		EditLayoutSections: []layout.LayoutSection{
			{
				Heading:    "Information",
				UseHeading: true,
				Columns:    2,
				LayoutRows: layoutTestRows(
					layoutTestItem("Name", true, true, true),
					layoutTestItem("OwnerId", true, true, false),
					layoutTestItem("Locked__c", false, false, false),
				),
			},
			{
				Heading: "System",
				Columns: 2,
				LayoutRows: []layout.LayoutRow{{LayoutItems: []layout.LayoutItem{
					layoutTestItem("Score__c", false, false, false),
					layoutTestItem("Number__c", false, false, false),
				}}},
			},
		},
	}
}

// layoutTestSections are the sections of a RecordLayout body.
func layoutTestSections(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	raw, ok := body["sections"].([]any)
	if !ok {
		t.Fatalf("sections %#v", body["sections"])
	}
	out := make([]map[string]any, 0, len(raw))
	for _, s := range raw {
		out = append(out, s.(map[string]any))
	}
	return out
}

// layoutTestItems are the items of a section in order, with the apiName of
// each one's component.
func layoutTestItems(t *testing.T, section map[string]any) ([]string, map[string]map[string]any) {
	t.Helper()
	var names []string
	byName := map[string]map[string]any{}
	for _, row := range section["layoutRows"].([]any) {
		for _, raw := range row.(map[string]any)["layoutItems"].([]any) {
			item := raw.(map[string]any)
			components := item["layoutComponents"].([]any)
			if len(components) != 1 {
				t.Fatalf("components %#v", components)
			}
			name := components[0].(map[string]any)["apiName"].(string)
			names = append(names, name)
			byName[name] = item
		}
	}
	return names, byName
}

// TestRecordLayout: View from the detail sections, Edit and Create from the
// edit sections; Edit keeps read-only items, Create drops only fields no one
// can create; the keys of the layout, its sections and items (D99-38,
// D99-39, D99-42).
func TestRecordLayout(t *testing.T) {
	t.Parallel()
	d, catalog := layoutTestObjects()
	l := layoutTestLayout()
	rt := metadata.MasterRecordTypeID
	t.Run("view", func(t *testing.T) {
		t.Parallel()
		sections := layoutTestSections(t, RecordLayout(l, "View", rt, d, catalog))
		if len(sections) != 1 || sections[0]["id"] != "00h000000000000AAA-D1" {
			t.Fatalf("sections %#v", sections)
		}
		names, items := layoutTestItems(t, sections[0])
		if !reflect.DeepEqual(names, []string{"Name", "Score__c"}) {
			t.Fatalf("names %v", names)
		}
		if items["Score__c"]["uiBehavior"] != "Readonly" {
			t.Fatalf("Score__c %#v", items["Score__c"])
		}
	})
	t.Run("edit", func(t *testing.T) {
		t.Parallel()
		sections := layoutTestSections(t, RecordLayout(l, "Edit", rt, d, catalog))
		if len(sections) != 2 || sections[0]["id"] != "00h000000000000AAA-E1" || sections[1]["id"] != "00h000000000000AAA-E2" {
			t.Fatalf("sections %#v", sections)
		}
		names, items := layoutTestItems(t, sections[0])
		if !reflect.DeepEqual(names, []string{"Name", "OwnerId", "Locked__c"}) {
			t.Fatalf("names %v", names)
		}
		if locked := items["Locked__c"]; locked["editableForUpdate"] != false || locked["uiBehavior"] != "Readonly" {
			t.Fatalf("Locked__c %#v", locked)
		}
		if items["Name"]["uiBehavior"] != "Required" || items["Name"]["lookupIdApiName"] != nil {
			t.Fatalf("Name %#v", items["Name"])
		}
		if owner := items["OwnerId"]; owner["uiBehavior"] != "Edit" || owner["lookupIdApiName"] != "OwnerId" {
			t.Fatalf("OwnerId %#v", owner)
		}
		if names, _ := layoutTestItems(t, sections[1]); !reflect.DeepEqual(names, []string{"Score__c", "Number__c"}) {
			t.Fatalf("second section %v", names)
		}
	})
	t.Run("create", func(t *testing.T) {
		t.Parallel()
		sections := layoutTestSections(t, RecordLayout(l, "Create", rt, d, catalog))
		if len(sections) != 1 || sections[0]["id"] != "00h000000000000AAA-E1" || sections[0]["rows"] != 3 {
			t.Fatalf("sections %#v", sections)
		}
		names, items := layoutTestItems(t, sections[0])
		if !reflect.DeepEqual(names, []string{"Name", "OwnerId", "Locked__c"}) {
			t.Fatalf("names %v", names)
		}
		if locked := items["Locked__c"]; locked["editableForNew"] != false || locked["uiBehavior"] != "Readonly" {
			t.Fatalf("Locked__c %#v", locked)
		}
	})
	t.Run("create counts emptied sections", func(t *testing.T) {
		t.Parallel()
		// Section ids are counted before Create leaves out the sections it
		// empties, so the kept section keeps its place (D99-42).
		emptiedFirst := layout.DescribeLayout{ID: l.ID, EditLayoutSections: []layout.LayoutSection{
			{Heading: "Computed", LayoutRows: layoutTestRows(layoutTestItem("Score__c", false, false, false))},
			{Heading: "Main", LayoutRows: layoutTestRows(layoutTestItem("Name", true, true, true))},
		}}
		sections := layoutTestSections(t, RecordLayout(emptiedFirst, "Create", rt, d, catalog))
		if len(sections) != 1 || sections[0]["id"] != "00h000000000000AAA-E2" || sections[0]["heading"] != "Main" {
			t.Fatalf("sections %#v", sections)
		}
	})
	t.Run("no edit sections", func(t *testing.T) {
		t.Parallel()
		// Seeded layouts store no edit section: Edit and Create show the
		// detail sections, as the app's forms do (D99-38). Create still
		// leaves out Score__c, which no one can create.
		detailOnly := layout.DescribeLayout{ID: l.ID, DetailLayoutSections: l.DetailLayoutSections}
		for mode, want := range map[string][]string{"Edit": {"Name", "Score__c"}, "Create": {"Name"}} {
			sections := layoutTestSections(t, RecordLayout(detailOnly, mode, rt, d, catalog))
			if len(sections) != 1 || sections[0]["id"] != "00h000000000000AAA-D1" {
				t.Fatalf("%s sections %#v", mode, sections)
			}
			if names, _ := layoutTestItems(t, sections[0]); !reflect.DeepEqual(names, want) {
				t.Fatalf("%s names %v", mode, names)
			}
		}
	})
	t.Run("keys", func(t *testing.T) {
		t.Parallel()
		body := RecordLayout(l, "Edit", rt, d, catalog)
		want := []string{"eTag", "id", "layoutType", "mode", "objectApiName", "recordTypeId", "saveOptions", "sections"}
		if keys := sortedKeys(body); !reflect.DeepEqual(keys, want) {
			t.Fatalf("keys %v", keys)
		}
		if body["id"] != "00h000000000000AAA" || body["layoutType"] != "Full" || body["mode"] != "Edit" || body["objectApiName"] != "Account" || body["recordTypeId"] != rt {
			t.Fatalf("body %#v", body)
		}
		if !reflect.DeepEqual(body["saveOptions"], []any{}) {
			t.Fatalf("saveOptions %#v", body["saveOptions"])
		}
		section := layoutTestSections(t, body)[0]
		want = []string{"collapsible", "columns", "heading", "id", "layoutRows", "rows", "tabOrder", "useHeading"}
		if keys := sortedKeys(section); !reflect.DeepEqual(keys, want) {
			t.Fatalf("section keys %v", keys)
		}
		if section["collapsible"] != false || section["columns"] != 2 || section["heading"] != "Information" || section["rows"] != 3 || section["tabOrder"] != "LeftRight" || section["useHeading"] != true {
			t.Fatalf("section %#v", section)
		}
		_, items := layoutTestItems(t, section)
		name := items["Name"]
		want = []string{"editableForNew", "editableForUpdate", "label", "layoutComponents", "lookupIdApiName", "required", "sortable", "uiBehavior"}
		if keys := sortedKeys(name); !reflect.DeepEqual(keys, want) {
			t.Fatalf("item keys %v", keys)
		}
		components := []any{map[string]any{"apiName": "Name", "componentType": "Field", "label": "Name label"}}
		if !reflect.DeepEqual(name["layoutComponents"], components) {
			t.Fatalf("layoutComponents %#v", name["layoutComponents"])
		}
		if name["label"] != "Name label" || name["required"] != true || name["sortable"] != true || items["OwnerId"]["sortable"] != false {
			t.Fatalf("Name %#v", name)
		}
	})
	t.Run("etag", func(t *testing.T) {
		t.Parallel()
		view, _ := RecordLayout(l, "View", rt, d, catalog)["eTag"].(string)
		edit, _ := RecordLayout(l, "Edit", rt, d, catalog)["eTag"].(string)
		again, _ := RecordLayout(l, "View", rt, d, catalog)["eTag"].(string)
		if view == "" || edit == "" || view == edit || view != again {
			t.Fatalf("eTags %q %q %q", view, edit, again)
		}
	})
}

// TestParseLayoutParams: the defaults, matching without regard to case, and
// the refused values and repetitions (D99-38, D99-42).
func TestParseLayoutParams(t *testing.T) {
	t.Parallel()
	ok := []struct {
		query string
		want  LayoutParams
	}{
		{"", LayoutParams{Mode: "View"}},
		{"mode=edit", LayoutParams{Mode: "Edit"}},
		{"mode=CREATE", LayoutParams{Mode: "Create"}},
		{"layoutType=full&formFactor=LARGE", LayoutParams{Mode: "View"}},
		{"recordTypeId=", LayoutParams{Mode: "View", HasRecordType: true}},
		{"recordTypeId=012000000000000AAA&other=1&other=2", LayoutParams{Mode: "View", RecordTypeID: "012000000000000AAA", HasRecordType: true}},
	}
	for _, c := range ok {
		q, err := url.ParseQuery(c.query)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ParseLayoutParams(q)
		if err != nil || got != c.want {
			t.Fatalf("%q: %#v %v, want %#v", c.query, got, err, c.want)
		}
	}
	for _, query := range []string{
		"layoutType=Compact", "layoutType=", "mode=Clone", "mode=", "formFactor=Small",
		"mode=View&mode=Edit", "layoutType=Full&layoutType=Full", "formFactor=Large&formFactor=Large",
		"recordTypeId=012000000000000AAA&recordTypeId=012000000000000AAA",
	} {
		q, err := url.ParseQuery(query)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = ParseLayoutParams(q); err == nil {
			t.Fatalf("%q accepted", query)
		}
		wantAPIError(t, err, 400, codeIllegal, msgIllegal)
	}
}
