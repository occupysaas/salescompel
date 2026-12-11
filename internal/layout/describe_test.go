package layout_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

func TestForCallerLayoutFiltering(t *testing.T) {
	s := metadata.Snapshot{Objects: metadata.StandardObjects()}
	original := layout.Layout{ID: "00h000000000001AAA", Object: "Account", Body: layout.DefaultBody("Account")}
	// Missing fields/relationships simulate deletions after the layout was stored.
	original.Body.Detail = []layout.Section{{Heading: "Gone", Columns: 2, Rows: [][]string{{"Removed__c"}}}, {Heading: "Visible", UseHeading: true, Columns: 2, Rows: [][]string{{"phone", "Name"}, {"Removed__c"}}}}
	original.Body.Related = append(original.Body.Related, layout.RelatedList{Relationship: "Deleted"})
	before, _ := json.Marshal(original)
	for _, mode := range []string{"visible", "hidden child", "hidden reference", "hidden columns", "hidden sort", "hidden parent"} {
		t.Run(mode, func(t *testing.T) {
			describe := func(name string) (records.Object, bool) {
				o, e := s.Object(name)
				if e != nil || mode == "hidden parent" && name == "Account" || mode == "hidden child" && name == "Contact" {
					return records.Object{}, false
				}
				fields := []metadata.Field{}
				for _, f := range o.Fields {
					if name == "Account" && f.Name == "Phone" || name == "Contact" && (mode == "hidden reference" && f.Name == "AccountId" || mode == "hidden columns" && (f.Name == "Name" || f.Name == "Title" || f.Name == "Email" || f.Name == "Phone") || mode == "hidden sort" && f.Name == "Name") {
						continue
					}
					fields = append(fields, f)
				}
				o.Fields = fields
				return o, true
			}
			out := layout.ForCaller(original, s, describe)
			if mode == "hidden parent" {
				if len(out.Layouts) != 0 || len(out.RecordTypeMappings) != 0 {
					t.Fatal(out)
				}
				return
			}
			l := out.Layouts[0]
			if len(l.DetailLayoutSections) != 1 || len(l.DetailLayoutSections[0].LayoutRows) != 1 || len(l.DetailLayoutSections[0].LayoutRows[0].LayoutItems) != 1 {
				t.Fatal(l)
			}
			if len(l.EditLayoutSections) != 0 {
				t.Fatal(l)
			}
			if mode == "hidden child" || mode == "hidden reference" || mode == "hidden columns" {
				if len(l.RelatedLists) != 2 || l.RelatedLists[0].Name != "Opportunities" || l.RelatedLists[1].Name != "ChildAccounts" {
					t.Fatal(l)
				}
			} else {
				if len(l.RelatedLists) != 3 || l.RelatedLists[1].Name != "Opportunities" || l.RelatedLists[2].Name != "ChildAccounts" {
					t.Fatal(l)
				}
				r := l.RelatedLists[0]
				if mode == "hidden sort" && (len(r.Sort) != 0 || len(r.Columns) != 3) {
					t.Fatal(r)
				}
			}
			raw, _ := json.Marshal(out)
			if strings.Contains(string(raw), "Removed__c") || strings.Contains(string(raw), "Deleted") {
				t.Fatal(string(raw))
			}
		})
	}
	after, _ := json.Marshal(original)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("mutated stored body")
	}
}
