package load

import "testing"

// Plan 82 (D82-14): models, types and territories map by DeveloperName or
// are created; user and account assignments load as records; assignment
// rules are left to the metadata deploy; a model is never activated.
func TestLoadTerritories(t *testing.T) {
	tt := newTestTenant(t)
	existing := tt.create("Territory2Model", map[string]any{"Name": "FY27", "DeveloperName": "FY27"}, false)
	m1, m2, kind := sfID("0MA000000000Tm1"), sfID("0MA000000000Tm2"), sfID("0M5000000000Ty1")
	west, california, lost := sfID("0MI000000000Te1"), sfID("0MI000000000Te2"), sfID("0MI000000000Te3")
	user, account := sfID("005000000000Tu1"), sfID("001000000000Ta1")
	in, _ := writeCSVs(t, map[string]string{
		"Territory2Model.csv": "Id,Name,DeveloperName,State\n" + m1 + ",Fiscal 27,fy27,Active\n" + m2 + ",FY28,FY28,Planning\n",
		"Territory2Type.csv":  "Id,MasterLabel,DeveloperName,Priority\n" + kind + ",Geo,Geo,1\n",
		"Territory2.csv": "Id,Name,DeveloperName,Territory2ModelId,Territory2TypeId,ParentTerritory2Id,AccountAccessLevel,OpportunityAccessLevel,CaseAccessLevel,ContactAccessLevel\n" +
			california + ",California,California," + m1 + "," + kind + "," + west + ",Edit,Edit,None,Edit\n" +
			west + ",West,West," + m1 + "," + kind + ",,Read,Read,None,None\n" +
			lost + ",Lost,Lost," + sfID("0MA000000000Tm9") + "," + kind + ",,Read,None,None,None\n",
		"User.csv":                           userHeader + userRow(user, tt.tenant+".t82@example.invalid", tt.tenant+".t82@example.invalid", ""),
		"Account.csv":                        "Id,Name\n" + account + ",Acme\n",
		"UserTerritory2Association.csv":      "Id,UserId,Territory2Id,RoleInTerritory2,IsActive\n" + sfID("0R0000000000Tu1") + "," + user + "," + california + ",Sales Rep,true\n",
		"ObjectTerritory2Association.csv":    "Id,ObjectId,Territory2Id,AssociationCause,SobjectType\n" + sfID("0R1000000000To1") + "," + account + "," + california + ",Territory2AssignmentRule,Account\n",
		"ObjectTerritory2AssignmentRule.csv": "Id,MasterLabel,DeveloperName,Territory2ModelId,ObjectType,IsActive\n" + sfID("0OH000000000Tr1") + ",R,R," + m1 + ",Account,true\n",
	})
	l := tt.loader(in, "h", Options{UsersFile: tt.usersFile("SourceUserId,Target\n" + user + ",create\n")})
	tt.loadAll(l)

	if got, object := tt.mapped(l, m1); got != existing || object != "Territory2Model" {
		t.Fatalf("model %s %s, want the existing %s", got, object, existing)
	}
	if got := tt.text("SELECT string_agg(developer_name||':'||state,',' ORDER BY developer_name) FROM sc_setup.territory2_models WHERE tenant_id=$1"); got != "FY27:Planning,FY28:Planning" {
		t.Fatalf("models %s", got)
	}
	if got := tt.text(`SELECT string_agg(t.developer_name||':'||coalesce(p.developer_name,'-')||':'||t.account_access_level||':'||t.contact_access_level,',' ORDER BY t.developer_name)
		FROM sc_setup.territory2 t LEFT JOIN sc_setup.territory2 p ON p.tenant_id=t.tenant_id AND p.id=t.parent_territory2_id WHERE t.tenant_id=$1 AND t.territory2_model_id=$2`, existing); got != "California:West:Edit:Edit,West:-:Read:None" {
		t.Fatalf("territories %s", got)
	}
	target, _ := tt.mapped(l, california)
	if n := tt.count("SELECT count(*) FROM sc_setup.user_territory2_associations WHERE tenant_id=$1 AND territory2_id=$2 AND user_id=$3 AND role_in_territory2='Sales Rep'", target, user); n != 1 {
		o, c, fl := tt.outcome(l, "UserTerritory2Association", 1)
		t.Fatalf("user assignments %d (%s %s %s; steps %+v)", n, o, c, fl, tt.stepCounts(l, "UserTerritory2Association"))
	}
	loaded, _ := tt.mapped(l, account)
	if n := tt.count("SELECT count(*) FROM sc_setup.object_territory2_associations WHERE tenant_id=$1 AND territory2_id=$2 AND object_id=$3 AND association_cause='Territory2AssignmentRule'", target, loaded); n != 1 {
		t.Fatalf("account assignments %d", n)
	}
	if n := tt.count("SELECT (SELECT count(*) FROM sc_setup.object_territory2_assignment_rules WHERE tenant_id=$1)+(SELECT count(*) FROM sc_setup.territory2 WHERE tenant_id=$1 AND developer_name='Lost')"); n != 0 {
		t.Fatalf("rules and unmapped territories loaded: %d", n)
	}
	if c := tt.userCounts(l); c.Codes["territory-unmapped"] != 1 {
		t.Fatalf("counts %+v", c)
	}
}
