package metadeploy

import (
	"bytes"
	"testing"

	"salescompel/internal/layout"
	"salescompel/internal/mdapi"
)

// leadLayoutFile is a Lead layout with one section and the given top-level
// elements before it, in the form a retrieve writes, so that a retrieve of
// the stored layout can return it byte for byte.
func leadLayoutFile(flags ...[2]string) []byte {
	root := &mdapi.Node{Name: "Layout"}
	for _, f := range flags {
		root.Children = append(root.Children, &mdapi.Node{Name: f[0], Text: f[1]})
	}
	item := func(field string) *mdapi.Node {
		return node("layoutItems", "behavior", "Edit", "field", field)
	}
	column := &mdapi.Node{Name: "layoutColumns", Children: []*mdapi.Node{item("LastName"), item("Company")}}
	section := node("layoutSections", "label", "Lead Information")
	section.Children = append(section.Children, column)
	root.Children = append(root.Children, section)
	return root.Marshal()
}

// storedBody reads the body of the tenant's layout named name.
func (f fixture) storedBody(name string) layout.Body {
	f.t.Helper()
	var b layout.Body
	if err := f.Pool.QueryRow(f.ctx, "select body from sc_setup.layouts where tenant_id=$1 and name=$2", f.tenant, name).Scan(&b); err != nil {
		f.t.Fatal(err)
	}
	return b
}

// TestLayoutAssignmentCheckboxFlags: a layout's showRunAssignmentRulesCheckbox
// and runAssignmentRulesDefault reach its body (D76-12); the default alone
// sets nothing; and a retrieve returns the deployed file unchanged.
func TestLayoutAssignmentCheckboxFlags(t *testing.T) {
	f := setup(t)
	both := leadLayoutFile([2]string{"runAssignmentRulesDefault", "true"}, [2]string{"showRunAssignmentRulesCheckbox", "true"})
	if r := f.component("Layout", "layouts/Lead-AssignBoth.layout", string(both)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	if b := f.storedBody("AssignBoth"); b.AssignmentCheckbox == nil || *b.AssignmentCheckbox != (layout.AssignmentCheckbox{Show: true, Default: true}) {
		t.Fatalf("both flags: %+v", b.AssignmentCheckbox)
	}
	a, _ := f.retrieve(member("Layout", "Lead-AssignBoth"))
	if got := a.Files["layouts/Lead-AssignBoth.layout"]; !bytes.Equal(got, both) {
		t.Fatalf("retrieved\n%s\nwant\n%s", got, both)
	}

	hidden := leadLayoutFile([2]string{"runAssignmentRulesDefault", "true"}, [2]string{"showRunAssignmentRulesCheckbox", "false"})
	if r := f.component("Layout", "layouts/Lead-AssignHidden.layout", string(hidden)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	if b := f.storedBody("AssignHidden"); b.AssignmentCheckbox == nil || *b.AssignmentCheckbox != (layout.AssignmentCheckbox{Show: false, Default: true}) {
		t.Fatalf("hidden: %+v", b.AssignmentCheckbox)
	}

	defaultOnly := leadLayoutFile([2]string{"runAssignmentRulesDefault", "true"})
	if r := f.component("Layout", "layouts/Lead-AssignDefault.layout", string(defaultOnly)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	if b := f.storedBody("AssignDefault"); b.AssignmentCheckbox == nil || *b.AssignmentCheckbox != (layout.AssignmentCheckbox{Show: false, Default: true}) {
		t.Fatalf("default only: %+v", b.AssignmentCheckbox)
	}
	none := leadLayoutFile()
	if r := f.component("Layout", "layouts/Lead-AssignNone.layout", string(none)); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	if b := f.storedBody("AssignNone"); b.AssignmentCheckbox != nil {
		t.Fatalf("no flags: %+v", b.AssignmentCheckbox)
	}
}
