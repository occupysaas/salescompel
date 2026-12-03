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

// Convert Leads comes only from a set that carries it, never from another
// permission (D37-02).
func TestConvertLeadsIsNeverImplied(t *testing.T) {
	all := Union(PermissionSet{System: SystemPerms{ModifyAllData: true, ViewAllData: true, APIEnabled: true, ManageUsers: true}})
	if all.System().ConvertLeads {
		t.Fatal("implied by other permissions")
	}
	if !Union(PermissionSet{}, PermissionSet{System: SystemPerms{ConvertLeads: true}}).System().ConvertLeads {
		t.Fatal("lost in the union")
	}
}
