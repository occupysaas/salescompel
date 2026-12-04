package platform

import (
	"strings"
	"testing"
)

// The Permissions* fields of a profile are the ones of the permission set it
// owns, in every place a query can name them.
func TestProfilePermissionFields(t *testing.T) {
	f := newWriteFixture(t)
	fields := []string{"PermissionsModifyAllData", "PermissionsViewAllData", "PermissionsApiEnabled", "PermissionsManageUsers", "PermissionsManagePublicListViews"}
	records := func(q string) []any {
		t.Helper()
		code, body := f.query(q)
		m, _ := body.(map[string]any)
		rows, _ := m["records"].([]any)
		if code != 200 {
			t.Fatalf("%s: %d %v", q, code, body)
		}
		return rows
	}
	// Standard User differs from its seed, so that a constant can't pass.
	standard := f.profileID("Standard User")
	set := f.one("SELECT Id FROM PermissionSet WHERE ProfileId = '"+standard+"'", "Id")
	if code, body := f.do("PATCH", "sobjects/PermissionSet/"+set, `{"PermissionsManagePublicListViews":true}`, false); code != 204 {
		t.Fatal(code, body)
	}
	list := strings.Join(fields, ",")
	owned := map[string]map[string]any{}
	for _, r := range records("SELECT ProfileId," + list + " FROM PermissionSet WHERE IsOwnedByProfile = true") {
		row := r.(map[string]any)
		owned[row["ProfileId"].(string)] = row
	}
	profiles := records("SELECT Id," + list + " FROM Profile")
	if len(profiles) == 0 || len(profiles) != len(owned) {
		t.Fatalf("%d profiles, %d owned sets", len(profiles), len(owned))
	}
	on := map[string]int{}
	for _, r := range profiles {
		row := r.(map[string]any)
		id := row["Id"].(string)
		code, body := f.do("GET", "sobjects/Profile/"+id, "", false)
		if code != 200 {
			t.Fatal(id, code, body)
		}
		for _, name := range fields {
			want, ok := owned[id][name].(bool)
			if !ok || row[name] != want || body.(map[string]any)[name] != want {
				t.Errorf("%s %s: query %v, record %v, set %v", id, name, row[name], body.(map[string]any)[name], owned[id][name])
			}
			if want {
				on[name]++
			}
		}
	}
	if owned[standard]["PermissionsManagePublicListViews"] != true || owned[standard]["PermissionsManageUsers"] != false {
		t.Fatal(owned[standard])
	}
	n := on["PermissionsManageUsers"]
	if n == 0 || n == len(profiles) {
		t.Fatalf("%d of %d profiles manage users; the filters below need both", n, len(profiles))
	}
	if got := records("SELECT Id FROM Profile WHERE PermissionsManageUsers = true ORDER BY PermissionsApiEnabled, Name"); len(got) != n {
		t.Errorf("filter: %d, want %d", len(got), n)
	}
	if got := records("SELECT PermissionsManageUsers, COUNT(Id) n FROM Profile GROUP BY PermissionsManageUsers"); len(got) != 2 {
		t.Errorf("group: %v", got)
	}
	if got := records("SELECT Id FROM PermissionSet WHERE ProfileId IN (SELECT Id FROM Profile WHERE PermissionsManageUsers = true)"); len(got) != n {
		t.Errorf("semi-join: %d, want %d", len(got), n)
	}
	for _, r := range records("SELECT ProfileId, Profile.PermissionsManageUsers FROM PermissionSet WHERE Profile.PermissionsManageUsers = true") {
		if r.(map[string]any)["Profile"].(map[string]any)["PermissionsManageUsers"] != true {
			t.Error("parent path", r)
		}
	}
	if got := records("SELECT Id, (SELECT Id FROM Users) FROM Profile WHERE PermissionsManageUsers = true"); len(got) != n {
		t.Errorf("with children: %d, want %d", len(got), n)
	}

	// The fields stay closed to a caller who can't read setup objects.
	peer := f.newUser("profile-peer", "Standard User")
	for _, q := range []string{"SELECT PermissionsManageUsers FROM Profile", "SELECT Profile.PermissionsManageUsers FROM User", "SELECT Id FROM User WHERE Profile.PermissionsManageUsers = true"} {
		if code, body := peer.query(q); code != 400 {
			t.Errorf("%s as a standard user: %d %v", q, code, body)
		}
	}
}
