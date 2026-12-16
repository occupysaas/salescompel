package reports

import (
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// TestFlowViewsNotReportable: a report can't be built on a flow view, as on a
// setup object, also for a user who may query the views.
func TestFlowViewsNotReportable(t *testing.T) {
	s := catalog()
	s.Objects = append(s.Objects, metadata.FlowViews("t")...)
	p := policy.Principal{Perms: policy.Union(policy.PermissionSet{System: policy.SystemPerms{ModifyAllData: true}})}
	for _, name := range []string{metadata.FlowDefinitionViewObject, metadata.FlowVersionViewObject} {
		if !p.Perms.Object(name).Read {
			t.Fatalf("%s not readable: the test proves nothing", name)
		}
		if got, e := Fields(s, p, name); e == nil {
			t.Errorf("Fields(%s) = %v", name, got)
		}
		d := Definition{Object: name, Format: "Tabular", Columns: []string{"Label"}, Scope: "Everything"}
		if _, e := Validate(s, d); e == nil {
			t.Errorf("Validate(%s) accepted", name)
		}
	}
	if _, e := Validate(s, definition()); e != nil {
		t.Fatal(e)
	}
}
