package policy

import (
	"salescompel/internal/metadata"
	"testing"
)

func TestOpportunityHistoryPermissions(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  PermissionSet
		read bool
	}{
		{"empty", PermissionSet{}, false},
		{"history grants cannot grant access", PermissionSet{Objects: map[string]ObjectAccess{"OpportunityHistory": {Read: true, Create: true, Edit: true, Delete: true}}}, false},
		{"opportunity read", PermissionSet{Objects: map[string]ObjectAccess{"Opportunity": {Read: true}}}, true},
		{"view all data", PermissionSet{System: SystemPerms{ViewAllData: true}}, true},
		{"modify all data", PermissionSet{System: SystemPerms{ModifyAllData: true}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := Union(tc.set)
			if got := p.Object("OpportunityHistory"); got != (ObjectAccess{Read: tc.read}) {
				t.Fatal(got)
			}
			for _, f := range metadata.OpportunityObjects()[2].Fields {
				if p.FieldEdit("OpportunityHistory", f) {
					t.Fatal("history field editable", f.Name)
				}
			}
		})
	}
	p := Union(PermissionSet{Objects: map[string]ObjectAccess{"Opportunity": {Read: true}}, Fields: map[string]FieldAccess{
		"Opportunity.Probability": {Read: true}, "Opportunity.ForecastCategoryName": {Read: true},
		"OpportunityHistory.Amount": {Read: true},
	}})
	for _, f := range metadata.OpportunityObjects()[2].Fields {
		expected := f.Name != "Amount"
		if got := p.FieldRead("OpportunityHistory", f); got != expected {
			t.Fatal(f.Name, got)
		}
	}
}
