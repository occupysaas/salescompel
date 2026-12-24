package uiapi

import (
	"reflect"
	"testing"

	"salescompel/internal/layout"
)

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
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := LayoutPaths(c.layout, "Account", c.modes); !reflect.DeepEqual(got, c.want) {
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
		if got := LayoutPaths(mixed, "Account", []string{"View"}); !reflect.DeepEqual(got, []string{"Account.Website"}) {
			t.Fatalf("got %v", got)
		}
		empty := layout.DescribeLayout{DetailLayoutSections: []layout.LayoutSection{{
			LayoutRows: []layout.LayoutRow{{LayoutItems: []layout.LayoutItem{{Placeholder: true}}}},
		}}}
		if got := LayoutPaths(empty, "Account", []string{"View"}); got != nil {
			t.Fatalf("got %v, want nil", got)
		}
	})
}
