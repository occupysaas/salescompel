package records

import (
	"salescompel/internal/policy"
	"testing"
)

func TestSetupDescribeWritePermissions(t *testing.T) {
	for _, tc := range []struct {
		name     string
		system   policy.SystemPerms
		writable bool
	}{
		{"manage users", policy.SystemPerms{APIEnabled: true, ManageUsers: true}, true},
		{"plain API", policy.SystemPerms{APIEnabled: true}, false},
		{"administrator", policy.SystemPerms{APIEnabled: true, ModifyAllData: true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := Principal{Catalog: setupSnapshot(), Perms: policy.Union(policy.PermissionSet{System: tc.system})}
			d, err := Describe(p, "User")
			if err != nil {
				t.Fatal(err)
			}
			if d.Createable != tc.writable || d.Updateable != tc.writable || d.Deletable {
				t.Fatalf("User flags: create=%v update=%v delete=%v", d.Createable, d.Updateable, d.Deletable)
			}
			for _, f := range d.Fields {
				if f.Name == "FirstName" && (f.Createable != tc.writable || f.Updateable != tc.writable) {
					t.Fatalf("FirstName flags: %+v", f)
				}
			}
			profile, err := Describe(Principal{Catalog: p.Catalog, Perms: policy.Union(policy.PermissionSet{System: policy.SystemPerms{ManageUsers: true}})}, "Profile")
			if err != nil || profile.Createable || profile.Updateable || profile.Deletable {
				t.Fatalf("Profile capabilities changed: %+v %v", profile, err)
			}
		})
	}
}
