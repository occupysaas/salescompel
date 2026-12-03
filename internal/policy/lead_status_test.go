package policy

import "testing"

func TestLeadStatusReadAccess(t *testing.T) {
	for _, api := range []bool{false, true} {
		p := Union(PermissionSet{System: SystemPerms{APIEnabled: api}})
		a := p.Object("LeadStatus")
		if a.Read != api || a.Create || a.Edit || a.Delete {
			t.Fatal(api, a)
		}
	}
}
