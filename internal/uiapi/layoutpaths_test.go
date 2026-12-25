package uiapi

import (
	"reflect"
	"testing"

	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// pathsCatalog is the catalog's Account of the LayoutPaths tests:
// Score__c, a formula, is createable by no one.
var pathsCatalog = records.Object{Name: "Account", Fields: []metadata.Field{
	{Name: "Name", Createable: true},
	{Name: "Phone", Createable: true},
	{Name: "OwnerId", Createable: true},
	{Name: "Industry", Createable: true},
	{Name: "Score__c", Calculated: true},
}}

// sections builds layout sections with one row per entry of rows; each
// component is a Field with the given value.
func sections(rows ...[]string) []layout.LayoutSection {
	s := layout.LayoutSection{Heading: "Information"}
	for _, fields := range rows {
		var row layout.LayoutRow
		for _, f := range fields {
			row.LayoutItems = append(row.LayoutItems, layout.LayoutItem{
				Label:            f,
				LayoutComponents: []layout.LayoutComponent{{Type: "Field", Value: f}},
			})
		}
		s.LayoutRows = append(s.LayoutRows, row)
	}
	return []layout.LayoutSection{s}
}

func TestLayoutPaths(t *testing.T) {
	t.Parallel()
	l := layout.DescribeLayout{
		DetailLayoutSections: sections([]string{"Name", "Phone"}, []string{"OwnerId"}),
		EditLayoutSections:   sections([]string{"Name", "Industry"}, []string{"phone"}),
	}
	formula := layout.DescribeLayout{DetailLayoutSections: sections([]string{"Name", "Score__c"}, []string{"Gone__c"})}
	cases := []struct {
		name   string
		layout layout.DescribeLayout
		modes  []string
		want   []string
	}{
		{"view", l, []string{"View"}, []string{"Account.Name", "Account.Phone", "Account.OwnerId"}},
		{"edit", l, []string{"Edit"}, []string{"Account.Name", "Account.Industry", "Account.phone"}},
		{"create reads the edit sections", l, []string{"Create"}, []string{"Account.Name", "Account.Industry", "Account.phone"}},
		{"view and edit without duplicates", l, []string{"View", "Edit"}, []string{"Account.Name", "Account.Phone", "Account.OwnerId", "Account.Industry"}},
		{"edit then view keeps the order", l, []string{"Edit", "View"}, []string{"Account.Name", "Account.Industry", "Account.phone", "Account.OwnerId"}},
		{"unknown mode ignored", l, []string{"Clone", "View"}, []string{"Account.Name", "Account.Phone", "Account.OwnerId"}},
		{"no modes", l, nil, nil},
		// Without edit sections, Edit and Create read the detail sections,
		// as the app's forms do (D99-38).
		{"no edit sections", layout.DescribeLayout{DetailLayoutSections: l.DetailLayoutSections}, []string{"Edit"}, []string{"Account.Name", "Account.Phone", "Account.OwnerId"}},
		{"no edit sections, create", layout.DescribeLayout{DetailLayoutSections: l.DetailLayoutSections}, []string{"Create"}, []string{"Account.Name", "Account.Phone", "Account.OwnerId"}},
		{"no detail sections", layout.DescribeLayout{EditLayoutSections: l.EditLayoutSections}, []string{"View"}, nil},
		// Create leaves out what the Create layout leaves out: a field no
		// one can create, or one the catalog doesn't know (D99-15, D99-38).
		{"create leaves out formulas", formula, []string{"Create"}, []string{"Account.Name"}},
		{"edit keeps formulas", formula, []string{"Edit"}, []string{"Account.Name", "Account.Score__c", "Account.Gone__c"}},
		{"create then view", formula, []string{"Create", "View"}, []string{"Account.Name", "Account.Score__c", "Account.Gone__c"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := LayoutPaths(c.layout, "Account", c.modes, pathsCatalog); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("LayoutPaths(%v) = %v, want %v", c.modes, got, c.want)
			}
		})
	}

	t.Run("non-field components and empty values skipped", func(t *testing.T) {
		t.Parallel()
		mixed := layout.DescribeLayout{DetailLayoutSections: []layout.LayoutSection{{
			LayoutRows: []layout.LayoutRow{{LayoutItems: []layout.LayoutItem{
				{Placeholder: true},
				{LayoutComponents: []layout.LayoutComponent{{Type: "EmptySpace"}}},
				{LayoutComponents: []layout.LayoutComponent{{Type: "Field", Value: ""}}},
				{LayoutComponents: []layout.LayoutComponent{{Type: "Separator", Value: "Name"}, {Type: "Field", Value: "Website"}}},
			}}},
		}}}
		if got := LayoutPaths(mixed, "Account", []string{"View"}, pathsCatalog); !reflect.DeepEqual(got, []string{"Account.Website"}) {
			t.Fatalf("got %v", got)
		}
		empty := layout.DescribeLayout{DetailLayoutSections: []layout.LayoutSection{{
			LayoutRows: []layout.LayoutRow{{LayoutItems: []layout.LayoutItem{{Placeholder: true}}}},
		}}}
		if got := LayoutPaths(empty, "Account", []string{"View"}, pathsCatalog); got != nil {
			t.Fatalf("got %v, want nil", got)
		}
	})
}
