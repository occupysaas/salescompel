package load

import "testing"

// Permission sets match what the metadata phase deployed, and their
// assignments and public group members load as records.
func TestLoadAccessAssignments(t *testing.T) {
	tt := newTestTenant(t)
	sales := tt.create("PermissionSet", map[string]any{"Name": "Sales_Extra", "Label": "Sales Extra"}, false)
	packaged := tt.create("PermissionSet", map[string]any{"Name": "acme__Tools", "Label": "Tools"}, false)
	profile, user := sfID("00e000000000Ac1"), sfID("005000000000Ac1")
	own, extra, tools := sfID("0PS000000000Ac1"), sfID("0PS000000000Ac2"), sfID("0PS000000000Ac3")
	managed, bundled, gone := sfID("0PS000000000Ac4"), sfID("0PS000000000Ac5"), sfID("0PS000000000Ac6")
	team, site := sfID("00G000000000Ac1"), sfID("00G000000000Ac2")
	assign := func(n, set string) string { return sfID("0Pa000000000As"+n) + "," + user + "," + set + "\n" }
	in, _ := writeCSVs(t, map[string]string{
		"Profile.csv": "Id,Name\n" + profile + ",Standard User\n",
		"User.csv":    userHeader + userRow(user, tt.tenant+".ac@example.invalid", tt.tenant+".ac@example.invalid", profile),
		"PermissionSet.csv": "Id,Name,Label,ProfileId,IsOwnedByProfile,NamespacePrefix,Type\n" +
			own + ",X00e,X," + profile + ",true,,Profile\n" + extra + ",sales_extra,Sales Extra,,false,,Regular\n" + tools + ",Tools,Tools,,false,acme,Regular\n" +
			managed + ",sfdc_slack,Slack,,false,sfdcInternalInt,Session\n" + bundled + ",Everyone,Everyone,,false,,Group\n" + gone + ",Lost,Lost,,false,,Regular\n",
		"PermissionSetAssignment.csv": "Id,AssigneeId,PermissionSetId\n" +
			assign("1", own) + assign("2", extra) + assign("3", tools) + assign("4", managed) + assign("5", bundled) + assign("6", gone),
		"ObjectPermissions.csv": "Id,ParentId,SobjectType,PermissionsRead\n" + sfID("110000000000Op1") + "," + extra + ",Account,true\n",
		"FieldPermissions.csv":  "Id,ParentId,SobjectType,Field,PermissionsRead\n" + sfID("01k000000000Fp1") + "," + extra + ",Account,Account.Industry,true\n",
		"Group.csv":             "Id,Name,DeveloperName,Type,RelatedId\n" + team + ",Team,Team,Regular,\n" + site + ",Site,Site,ManagedContentSpaceRole,\n",
		"GroupMember.csv":       "Id,GroupId,UserOrGroupId\n" + sfID("011000000000Gm1") + "," + team + "," + user + "\n" + sfID("011000000000Gm2") + "," + site + "," + user + "\n",
	})
	l := tt.loader(in, "h", Options{UsersFile: tt.usersFile("SourceUserId,Target\n" + user + ",create\n")})
	tt.loadAll(l)

	for source, want := range map[string]string{extra: sales, tools: packaged,
		own: tt.text("SELECT permission_set_id FROM sc_setup.profiles WHERE tenant_id=$1 AND name='Standard User'")} {
		if got, object := tt.mapped(l, source); got != want || object != "PermissionSet" {
			t.Errorf("set %s maps to %s %s, want %s", source, object, got, want)
		}
	}
	for row, want := range map[int]string{1: "skipped profile-permission-set", 4: "skipped permission-set-managed",
		5: "skipped permission-set-group", 6: "failed INVALID_CROSS_REFERENCE_KEY"} {
		if kind, code, _ := tt.outcome(l, "PermissionSetAssignment", row); kind+" "+code != want {
			t.Errorf("assignment %d: %s %s, want %s", row, kind, code, want)
		}
	}
	if got := tt.text(`SELECT string_agg(s.name||':'||a.id,',' ORDER BY a.id) FROM sc_setup.permission_set_assignments a JOIN sc_setup.permission_sets s ON (s.tenant_id,s.id)=(a.tenant_id,a.permission_set_id)
		WHERE a.tenant_id=$1 AND a.assignee_id=$2 AND NOT s.is_owned_by_profile`, user); got != "Sales_Extra:"+sfID("0Pa000000000As2")+",acme__Tools:"+sfID("0Pa000000000As3") {
		t.Errorf("assignments %s", got)
	}
	if n := tt.count("SELECT count(*) FROM sc_setup.group_members m JOIN sc_setup.groups g ON (g.tenant_id,g.id)=(m.tenant_id,m.group_id) WHERE m.tenant_id=$1 AND g.developer_name='Team' AND m.user_or_group_id=$2 AND m.id=$3",
		user, sfID("011000000000Gm1")); n != 1 {
		t.Errorf("group members %d", n)
	}
	if kind, code, _ := tt.outcome(l, "GroupMember", 2); kind != "skipped" || code != "group-type-unsupported" {
		t.Errorf("member of an unsupported group: %s %s", kind, code)
	}
	if n := tt.count("SELECT count(*) FROM sc_load.steps WHERE tenant_id=$1 AND object IN ('PermissionSet','ObjectPermissions','FieldPermissions') AND phase='records'"); n != 0 {
		t.Errorf("%d steps for objects that move as metadata", n)
	}
}
