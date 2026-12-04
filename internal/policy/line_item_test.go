package policy

import (
	"testing"

	"salescompel/internal/metadata"
)

func TestOpportunityLineItemPermissions(t *testing.T) {
	const line = "OpportunityLineItem"
	crud := ObjectAccess{Read: true, Create: true, Edit: true, Delete: true}
	for _, tc := range []struct {
		name string
		set  PermissionSet
		want ObjectAccess
	}{
		{"no opportunity access", PermissionSet{Objects: map[string]ObjectAccess{line: crud}}, ObjectAccess{}},
		{"opportunity read", PermissionSet{Objects: map[string]ObjectAccess{line: crud, "Opportunity": {Read: true}}}, ObjectAccess{Read: true}},
		{"opportunity edit", PermissionSet{Objects: map[string]ObjectAccess{line: crud, "Opportunity": {Read: true, Edit: true}}}, crud},
		{"opportunity edit, line read", PermissionSet{Objects: map[string]ObjectAccess{line: {Read: true}, "Opportunity": crud}}, ObjectAccess{Read: true}},
		{"opportunity edit gives no line grant", PermissionSet{Objects: map[string]ObjectAccess{"Opportunity": {Read: true, Edit: true}}}, ObjectAccess{}},
		{"line view and modify all, opportunity read", PermissionSet{Objects: map[string]ObjectAccess{line: {true, true, true, true, true, true}, "Opportunity": {Read: true}}}, ObjectAccess{Read: true, ViewAll: true}},
		{"line view and modify all, opportunity edit", PermissionSet{Objects: map[string]ObjectAccess{line: {true, true, true, true, true, true}, "Opportunity": {Read: true, Edit: true}}}, ObjectAccess{true, true, true, true, true, true}},
		{"view all data", PermissionSet{System: SystemPerms{ViewAllData: true}}, ObjectAccess{Read: true, ViewAll: true}},
		{"view all data without opportunity edit", PermissionSet{System: SystemPerms{ViewAllData: true}, Objects: map[string]ObjectAccess{line: crud}}, ObjectAccess{Read: true, ViewAll: true}},
		{"modify all data", PermissionSet{System: SystemPerms{ModifyAllData: true}}, ObjectAccess{true, true, true, true, true, true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Union(tc.set).Object(line); got != tc.want {
				t.Fatalf("access = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// A line item follows its opportunity, whatever default a tenant stored.
func TestOpportunityLineItemControlledByOpportunity(t *testing.T) {
	o, e := metadata.Snapshot{Objects: metadata.ProductObjects()}.Object("OpportunityLineItem")
	if e != nil {
		t.Fatal(e)
	}
	if f, ok := ControllingField(o); !ok || f.Name != "OpportunityId" {
		t.Fatal(f.Name, ok)
	}
	if got := NewSharing(map[string]string{o.Name: metadata.AccessEdit}).Access(o); got != metadata.AccessControlledByParent {
		t.Fatal(got)
	}
}
