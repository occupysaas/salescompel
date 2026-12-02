package layout

import (
	"strings"

	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

const MasterRecordTypeID = "012000000000000AAA"

// GeneratedLayoutID is a stable placeholder, not a stored layout identifier.
const GeneratedLayoutID = "00h000000000000AAA"

type DescribeLayouts struct {
	Layouts                    []DescribeLayout    `json:"layouts"`
	RecordTypeMappings         []RecordTypeMapping `json:"recordTypeMappings"`
	RecordTypeSelectorRequired bool                `json:"recordTypeSelectorRequired"`
}
type RecordTypeMapping struct {
	RecordTypeID             string `json:"recordTypeId"`
	LayoutID                 string `json:"layoutId"`
	Name                     string `json:"name"`
	Available                bool   `json:"available"`
	DefaultRecordTypeMapping bool   `json:"defaultRecordTypeMapping"`
	Master                   bool   `json:"master"`
}
type DescribeLayout struct {
	ID                   string                `json:"id"`
	DetailLayoutSections []LayoutSection       `json:"detailLayoutSections"`
	EditLayoutSections   []LayoutSection       `json:"editLayoutSections"`
	RelatedLists         []DescribeRelatedList `json:"relatedLists"`
}
type LayoutSection struct {
	Heading    string      `json:"heading"`
	UseHeading bool        `json:"useHeading"`
	Columns    int         `json:"columns"`
	Rows       int         `json:"rows"`
	LayoutRows []LayoutRow `json:"layoutRows"`
}
type LayoutRow struct {
	LayoutItems []LayoutItem `json:"layoutItems"`
}
type LayoutItem struct {
	Label             string            `json:"label"`
	EditableForNew    bool              `json:"editableForNew"`
	EditableForUpdate bool              `json:"editableForUpdate"`
	Required          bool              `json:"required"`
	Placeholder       bool              `json:"placeholder"`
	LayoutComponents  []LayoutComponent `json:"layoutComponents"`
}
type LayoutComponent struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}
type DescribeRelatedList struct {
	Name      string          `json:"name"`
	Label     string          `json:"label"`
	SObject   string          `json:"sobject"`
	Field     string          `json:"field"`
	Columns   []RelatedColumn `json:"columns"`
	LimitRows int             `json:"limitRows"`
	Sort      []RelatedSort   `json:"sort"`
}
type RelatedColumn struct {
	Field        string `json:"field"`
	FieldAPIName string `json:"fieldApiName"`
	Name         string `json:"name"`
	Label        string `json:"label"`
}
type RelatedSort struct {
	Column    string `json:"column"`
	Ascending bool   `json:"ascending"`
}

// ForCaller serializes placement using only caller-visible describes. The
// callback must also mask field Createable/Updateable by effective permissions;
// records.Describe filters reads but retains catalog write flags. Missing or
// hidden objects return false. Stored bodies and describes are never mutated.
func ForCaller(l Layout, s metadata.Snapshot, describe func(object string) (records.Object, bool)) DescribeLayouts {
	out := DescribeLayouts{Layouts: []DescribeLayout{}, RecordTypeMappings: []RecordTypeMapping{}}
	d, ok := describe(l.Object)
	if !ok {
		return out
	}
	id := l.ID
	if id == "" {
		id = GeneratedLayoutID
	}
	result := DescribeLayout{ID: id, DetailLayoutSections: describeSections(l.Body.Detail, d), EditLayoutSections: describeSections(l.Body.Edit, d), RelatedLists: []DescribeRelatedList{}}
	for _, placement := range l.Body.Related {
		for _, relationship := range s.ChildRelationships(d.Name) {
			if !strings.EqualFold(relationship.RelationshipName, placement.Relationship) {
				continue
			}
			child, ok := describe(relationship.ChildSObject)
			if !ok {
				break
			}
			if _, ok = describedField(child, relationship.Field); !ok {
				break
			}
			r := DescribeRelatedList{Name: relationship.RelationshipName, Label: child.PluralLabel, SObject: child.Name, Field: relationship.Field, Columns: []RelatedColumn{}, LimitRows: placement.Limit, Sort: []RelatedSort{}}
			for _, name := range placement.Columns {
				if f, ok := describedField(child, name); ok {
					qualified := child.Name + "." + f.Name
					r.Columns = append(r.Columns, RelatedColumn{Field: qualified, FieldAPIName: qualified, Name: f.Name, Label: f.Label})
				}
			}
			if len(r.Columns) == 0 {
				break
			}
			if f, ok := describedField(child, placement.Sort); ok {
				r.Sort = append(r.Sort, RelatedSort{Column: f.Name, Ascending: !placement.SortDescending})
			}
			result.RelatedLists = append(result.RelatedLists, r)
			break
		}
	}
	out.Layouts = append(out.Layouts, result)
	out.RecordTypeMappings = append(out.RecordTypeMappings, RecordTypeMapping{RecordTypeID: MasterRecordTypeID, LayoutID: id, Name: "Master", Available: true, DefaultRecordTypeMapping: true, Master: true})
	return out
}

func describedField(d records.Object, name string) (metadata.Field, bool) {
	for _, f := range d.Fields {
		if strings.EqualFold(f.Name, name) {
			return f, true
		}
	}
	return metadata.Field{}, false
}

func describeSections(sections []Section, d records.Object) []LayoutSection {
	out := []LayoutSection{}
	for _, section := range sections {
		result := LayoutSection{Heading: section.Heading, UseHeading: section.UseHeading, Columns: section.Columns, LayoutRows: []LayoutRow{}}
		for _, row := range section.Rows {
			items := []LayoutItem{}
			for _, name := range row {
				if f, ok := describedField(d, name); ok {
					items = append(items, LayoutItem{Label: f.Label, EditableForNew: f.Createable, EditableForUpdate: f.Updateable, Required: !f.Nillable && !f.DefaultedOnCreate && f.Createable, LayoutComponents: []LayoutComponent{{Type: "Field", Value: f.Name}}})
				}
			}
			if len(items) > 0 {
				result.LayoutRows = append(result.LayoutRows, LayoutRow{LayoutItems: items})
			}
		}
		result.Rows = len(result.LayoutRows)
		if result.Rows > 0 {
			out = append(out, result)
		}
	}
	return out
}
