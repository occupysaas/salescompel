package policy

import (
	"testing"

	"salescompel/internal/metadata"
)

// Only Modify All Data or View All Data reads the flow views, and nobody
// writes them: the branch comes before the Modify All Data grant, so this
// fails if it moves after it (Plan 66, G4).
func TestFlowViewPolicy(t *testing.T) {
	read := ObjectAccess{Read: true, ViewAll: true}
	for _, c := range []struct {
		name   string
		system SystemPerms
		want   ObjectAccess
	}{
		{"Modify All Data", SystemPerms{ModifyAllData: true}, read},
		{"View All Data", SystemPerms{ViewAllData: true}, read},
		{"System Administrator", SystemPerms{ModifyAllData: true, ViewAllData: true, APIEnabled: true, ManageUsers: true}, read},
		{"Manage Users", SystemPerms{ManageUsers: true, APIEnabled: true}, ObjectAccess{}},
		{"API Enabled", SystemPerms{APIEnabled: true}, ObjectAccess{}},
		{"none", SystemPerms{}, ObjectAccess{}},
	} {
		// An object grant on a view gives nothing beyond the rule.
		p := Union(PermissionSet{System: c.system, Objects: map[string]ObjectAccess{
			metadata.FlowDefinitionViewObject: {true, true, true, true, true, true},
			metadata.FlowVersionViewObject:    {true, true, true, true, true, true},
		}})
		for _, object := range []string{"FlowDefinitionView", "FlowVersionView", "flowdefinitionview", "FLOWVERSIONVIEW"} {
			if got := p.Object(object); got != c.want {
				t.Errorf("%s %s: %+v, want %+v", c.name, object, got, c.want)
			}
		}
		for _, f := range metadata.FlowVersionViewFields() {
			if got := p.FieldRead(metadata.FlowVersionViewObject, f); got != c.want.Read {
				t.Errorf("%s FieldRead %s = %v", c.name, f.Name, got)
			}
			if p.FieldEdit(metadata.FlowVersionViewObject, f) {
				t.Errorf("%s FieldEdit %s", c.name, f.Name)
			}
		}
	}
	if !metadata.IsFlowView("flowVersionView") || metadata.IsFlowView("Flow") || metadata.IsFlowView("FlowDefinition") {
		t.Fatal("IsFlowView")
	}
}
