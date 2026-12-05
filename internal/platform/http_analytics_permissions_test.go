package platform

import "testing"

func TestHTTPAnalyticsPermissions(t *testing.T) {
	f := newWriteFixture(t)
	for _, profile := range []string{"System Administrator", "Standard User", "Read Only", "Minimum Access"} {
		t.Run(profile, func(t *testing.T) {
			actor := f.readFixture
			if profile != "System Administrator" {
				actor = f.newUser("analytics-perms-"+profile, profile)
			}
			if profile == "Minimum Access" {
				set := f.created("PermissionSet", `{"Name":"AnalyticsAPIOnly","Label":"Analytics API only","PermissionsApiEnabled":true}`)
				f.created("PermissionSetAssignment", `{"AssigneeId":"`+actor.user+`","PermissionSetId":"`+set+`"}`)
			}
			got := lvRequest(t, actor, "GET", "candidate/analytics/permissions", nil, 200).(map[string]any)
			admin := profile == "System Administrator"
			want := map[string]bool{"convertLeads": admin || profile == "Standard User", "runReports": profile != "Minimum Access", "createCustomizeReports": admin || profile == "Standard User", "createCustomizeDashboards": admin, "manageReportsInPubFolders": admin, "manageDashbdsInPubFolders": admin}
			if len(got) != len(want) {
				t.Fatal(got)
			}
			for k, v := range want {
				if got[k] != v {
					t.Errorf("%s = %v, want %v", k, got[k], v)
				}
			}
			lvRequest(t, actor, "POST", "candidate/analytics/permissions", nil, 405)
		})
	}
}
