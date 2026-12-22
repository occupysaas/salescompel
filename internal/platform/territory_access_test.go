package platform

import (
	"fmt"
	"salescompel/internal/metadata"
	"strings"
	"testing"
)

// territoryModel is a model with a parent territory (West) and a child
// (California), each with its own access levels.
type territoryModel struct {
	model, kind, west, california string
}

func newTerritoryModel(t *testing.T, f writeFixture) territoryModel {
	t.Helper()
	var m territoryModel
	m.model = f.created("Territory2Model", `{"Name":"FY27","DeveloperName":"FY27"}`)
	m.kind = f.created("Territory2Type", `{"MasterLabel":"Geo","DeveloperName":"Geo","Priority":1}`)
	m.west = f.created("Territory2", fmt.Sprintf(`{"Name":"West","DeveloperName":"West","Territory2ModelId":%q,"Territory2TypeId":%q,"AccountAccessLevel":"Read","OpportunityAccessLevel":"Read","ContactAccessLevel":"Read"}`, m.model, m.kind))
	m.california = f.created("Territory2", fmt.Sprintf(`{"Name":"California","DeveloperName":"California","Territory2ModelId":%q,"Territory2TypeId":%q,"ParentTerritory2Id":%q,"AccountAccessLevel":"Edit","OpportunityAccessLevel":"Edit","ContactAccessLevel":"Edit"}`, m.model, m.kind, m.west))
	return m
}

func (m territoryModel) activate(t *testing.T, f writeFixture) {
	t.Helper()
	if code, body := f.do("PATCH", "sobjects/Territory2Model/"+m.model, `{"State":"Active"}`, false); code != 204 {
		t.Fatal(code, body)
	}
}

func visible(f readFixture, object string) string {
	code, body := f.query("SELECT Name FROM " + object + " WHERE Name LIKE 'T82 %' ORDER BY Name")
	if code != 200 {
		f.t.Fatal(code, body)
	}
	var out []string
	for _, r := range body.(map[string]any)["records"].([]any) {
		out = append(out, strings.TrimPrefix(r.(map[string]any)["Name"].(string), "T82 "))
	}
	return strings.Join(out, ",")
}

// D82-04: with private accounts, a user reaches the accounts of their
// territory and of the territories below it, at the territory's levels, and
// only while the model is active.
func TestTerritoryAccess(t *testing.T) {
	f := newWriteFixture(t)
	for _, object := range []string{"Account", "Opportunity", "Contact"} {
		setOWD(t, f, object, "None")
	}
	m := newTerritoryModel(t, f)
	manager, rep, outsider := f.newUser("t82-manager", "Standard User"), f.newUser("t82-rep", "Standard User"), f.newUser("t82-out", "Standard User")
	f.created("UserTerritory2Association", fmt.Sprintf(`{"UserId":%q,"Territory2Id":%q,"RoleInTerritory2":"Owner"}`, manager.user, m.west))
	f.created("UserTerritory2Association", fmt.Sprintf(`{"UserId":%q,"Territory2Id":%q}`, rep.user, m.california))
	inWest := f.created("Account", `{"Name":"T82 West"}`)
	inCalifornia := f.created("Account", `{"Name":"T82 California"}`)
	f.created("Account", `{"Name":"T82 Nowhere"}`)
	f.created("ObjectTerritory2Association", fmt.Sprintf(`{"ObjectId":%q,"Territory2Id":%q,"AssociationCause":"Territory2Manual"}`, inWest, m.west))
	f.created("ObjectTerritory2Association", fmt.Sprintf(`{"ObjectId":%q,"Territory2Id":%q}`, inCalifornia, m.california))
	opp := f.created("Opportunity", fmt.Sprintf(`{"Name":"T82 Deal","AccountId":%q,"StageName":"Prospecting","CloseDate":"2027-01-31"}`, inCalifornia))
	f.created("Contact", fmt.Sprintf(`{"LastName":"T82 Person","AccountId":%q}`, inCalifornia))

	// A model in planning gives nothing.
	for _, u := range []readFixture{manager, rep, outsider} {
		if got := visible(u, "Account"); got != "" {
			t.Fatalf("before activation %s sees %q", u.user, got)
		}
	}
	m.activate(t, f)
	if got := visible(manager, "Account"); got != "California,West" {
		t.Fatalf("manager sees %q", got)
	}
	if got := visible(rep, "Account"); got != "California" {
		t.Fatalf("rep sees %q", got)
	}
	if got := visible(outsider, "Account") + visible(outsider, "Opportunity") + visible(outsider, "Contact"); got != "" {
		t.Fatalf("outsider sees %q", got)
	}
	if got := visible(rep, "Opportunity") + "|" + visible(rep, "Contact") + "|" + visible(manager, "Opportunity"); got != "Deal|Person|Deal" {
		t.Fatalf("children: %q", got)
	}
	// D82-11: a user without setup rights reads the active model only, and
	// an assignment only when they can read its account.
	count := func(u readFixture, q string) int {
		code, body := u.query(q)
		if code != 200 {
			t.Fatal(code, body)
		}
		return len(body.(map[string]any)["records"].([]any))
	}
	planning := f.created("Territory2Model", `{"Name":"Draft","DeveloperName":"Draft"}`)
	f.created("Territory2", fmt.Sprintf(`{"Name":"Secret","DeveloperName":"Secret","Territory2ModelId":%q,"Territory2TypeId":%q}`, planning, m.kind))
	if got := []int{count(outsider, "SELECT Id FROM Territory2Model"), count(outsider, "SELECT Id FROM Territory2"), count(outsider, "SELECT Id FROM UserTerritory2Association"),
		count(outsider, "SELECT Id FROM ObjectTerritory2Association"), count(rep, "SELECT Id FROM ObjectTerritory2Association"), count(f.readFixture, "SELECT Id FROM Territory2")}; fmt.Sprint(got) != "[1 2 2 0 1 3]" {
		t.Fatalf("territory object rows: %v", got)
	}
	if code, body := outsider.do("GET", "sobjects/Territory2Model/"+planning, "", false); code != 404 {
		t.Fatal(code, body)
	}

	// The child territory gives Edit; the parent's users keep the child
	// territory's level on its accounts and Read on their own.
	if code, body := rep.do("PATCH", "sobjects/Account/"+inCalifornia, `{"Description":"mine"}`, false); code != 204 {
		t.Fatal(code, body)
	}
	if code, body := rep.do("PATCH", "sobjects/Opportunity/"+opp, `{"Description":"mine"}`, false); code != 204 {
		t.Fatal(code, body)
	}
	if code, body := manager.do("PATCH", "sobjects/Account/"+inCalifornia, `{"Description":"ours"}`, false); code != 204 {
		t.Fatal(code, body)
	}
	code, body := manager.do("PATCH", "sobjects/Account/"+inWest, `{"Description":"no"}`, false)
	wantREST(t, "edit with Read", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	code, body = rep.do("DELETE", "sobjects/Account/"+inCalifornia, "", false)
	wantREST(t, "delete with Edit", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	code, body = rep.do("PATCH", "sobjects/Account/"+inWest, `{"Description":"no"}`, false)
	wantREST(t, "edit outside the territory", code, body, 404, "NOT_FOUND")

	// AccountShare lists the territory rows, granted to the territory's group.
	_, shares := f.query("SELECT RowCause, AccountAccessLevel, OpportunityAccessLevel, UserOrGroupId FROM AccountShare WHERE AccountId = '" + inCalifornia + "' AND RowCause = 'Territory2AssociationManual'")
	rows := shares.(map[string]any)["records"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["AccountAccessLevel"] != "Edit" || rows[0].(map[string]any)["OpportunityAccessLevel"] != "Edit" {
		t.Fatal(shares)
	}
	_, groups := f.query("SELECT Type, RelatedId FROM Group WHERE Id = '" + rows[0].(map[string]any)["UserOrGroupId"].(string) + "'")
	if g := groups.(map[string]any)["records"].([]any)[0].(map[string]any); g["Type"] != "Territory" || g["RelatedId"] != m.california {
		t.Fatal(groups)
	}

	// All gives delete. Removing the user or the assignment takes access away.
	if code, body := f.do("PATCH", "sobjects/Territory2/"+m.california, `{"AccountAccessLevel":"All"}`, false); code != 204 {
		t.Fatal(code, body)
	}
	code, body = rep.do("POST", "sobjects/AccountShare", fmt.Sprintf(`{"AccountId":%q,"UserOrGroupId":%q,"AccountAccessLevel":"Read"}`, inCalifornia, outsider.user), false)
	wantREST(t, "territory All cannot share", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	code, body = rep.do("PATCH", "sobjects/Account/"+inCalifornia, fmt.Sprintf(`{"OwnerId":%q}`, rep.user), false)
	wantREST(t, "territory All cannot transfer", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	extra := f.created("Account", `{"Name":"T82 Extra"}`)
	link := f.created("ObjectTerritory2Association", fmt.Sprintf(`{"ObjectId":%q,"Territory2Id":%q}`, extra, m.california))
	if code, body := rep.do("DELETE", "sobjects/Account/"+extra, "", false); code != 204 {
		t.Fatal(code, body)
	}
	if n := f.setupCount("SELECT count(*) FROM sc_setup.object_territory2_associations WHERE tenant_id=$1 AND id=$2", link); n != 0 {
		t.Fatal("the deleted account kept its assignment")
	}
	if code, body := f.do("PATCH", "sobjects/Territory2Model/"+m.model, `{"State":"Archived"}`, false); code != 204 {
		t.Fatal(code, body)
	}
	if got := visible(manager, "Account") + visible(rep, "Account") + visible(rep, "Opportunity"); got != "" {
		t.Fatalf("after archiving: %q", got)
	}
}

// D82-03, D82-05: the writes of the territory objects and their rules.
func TestTerritoryObjectRules(t *testing.T) {
	f := newWriteFixture(t)
	m := newTerritoryModel(t, f)
	if n := f.setupCount("SELECT count(*) FROM sc_setup.groups WHERE tenant_id=$1 AND territory2_id=$2 AND type IN ('Territory','TerritoryAndSubordinates')", m.west); n != 2 {
		t.Fatalf("territory groups %d", n)
	}
	code, body := f.do("POST", "sobjects/Territory2Model", `{"Name":"Again","DeveloperName":"fy27"}`, false)
	wantREST(t, "duplicate model name", code, body, 400, "DUPLICATE_VALUE")
	code, body = f.do("POST", "sobjects/Territory2Model", `{"Name":"Bad","DeveloperName":"Bad__Name"}`, false)
	wantREST(t, "developer name shape", code, body, 400, "FIELD_INTEGRITY_EXCEPTION")
	code, body = f.do("POST", "sobjects/Territory2Type", `{"MasterLabel":"Other","DeveloperName":"Other","Priority":1}`, false)
	wantREST(t, "duplicate priority", code, body, 400, "DUPLICATE_VALUE")
	code, body = f.do("PATCH", "sobjects/Territory2/"+m.west, `{"ParentTerritory2Id":"`+m.california+`"}`, false)
	wantREST(t, "cycle", code, body, 400, "FIELD_INTEGRITY_EXCEPTION")
	code, body = f.do("DELETE", "sobjects/Territory2/"+m.west, "", false)
	wantREST(t, "territory with children", code, body, 400, "DELETE_FAILED")
	code, body = f.do("DELETE", "sobjects/Territory2Type/"+m.kind, "", false)
	wantREST(t, "type in use", code, body, 400, "DELETE_FAILED")
	code, body = f.do("PATCH", "sobjects/Territory2Model/"+m.model, `{"State":"Archived"}`, false)
	wantREST(t, "planning to archived", code, body, 400, "INVALID_OPERATION")
	other := f.created("Territory2Model", `{"Name":"FY28","DeveloperName":"FY28"}`)
	elsewhere := f.created("Territory2", fmt.Sprintf(`{"Name":"East","DeveloperName":"East","Territory2ModelId":%q,"Territory2TypeId":%q}`, other, m.kind))
	code, body = f.do("PATCH", "sobjects/Territory2/"+m.california, `{"ParentTerritory2Id":"`+elsewhere+`"}`, false)
	wantREST(t, "parent in another model", code, body, 400, "FIELD_INTEGRITY_EXCEPTION")
	m.activate(t, f)
	code, body = f.do("PATCH", "sobjects/Territory2Model/"+other, `{"State":"Active"}`, false)
	wantREST(t, "second active model", code, body, 400, "INVALID_OPERATION")
	code, body = f.do("DELETE", "sobjects/Territory2Model/"+m.model, "", false)
	wantREST(t, "delete the active model", code, body, 400, "DELETE_FAILED")
	code, body = f.do("POST", "sobjects/ObjectTerritory2Association", fmt.Sprintf(`{"ObjectId":%q,"Territory2Id":%q}`, f.user, m.west), false)
	wantREST(t, "a user is not an account", code, body, 400, "FIELD_INTEGRITY_EXCEPTION")
	f.created("ObjectTerritory2Association", fmt.Sprintf(`{"ObjectId":%q,"Territory2Id":%q}`, f.account, m.west))
	code, body = f.do("POST", "sobjects/ObjectTerritory2Association", fmt.Sprintf(`{"ObjectId":%q,"Territory2Id":%q}`, f.account, m.west), false)
	wantREST(t, "assigned twice", code, body, 400, "DUPLICATE_VALUE")
	std := f.newUser("t82-std", "Standard User")
	code, body = std.do("POST", "sobjects/Territory2Model", `{"Name":"Nope","DeveloperName":"Nope"}`, false)
	wantREST(t, "standard user create", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	if code, _ := std.query("SELECT Id, Name, ParentTerritory2.Name, Territory2Model.State FROM Territory2"); code != 200 {
		t.Fatalf("standard user can't read territories: %d", code)
	}
	// A group's name doesn't show a territory that Territory2 hides (D82-11).
	code, groups := std.query("SELECT Name FROM Group WHERE Type = 'Territory' ORDER BY Name")
	if code != 200 {
		t.Fatal(code, groups)
	}
	var names []string
	for _, r := range groups.(map[string]any)["records"].([]any) {
		names = append(names, r.(map[string]any)["Name"].(string))
	}
	if got := strings.Join(names, ","); got != "California,West" {
		t.Fatalf("territory groups a standard user reads: %q", got)
	}
	// A rule created active must be one that can be evaluated.
	code, body = f.do("POST", "sobjects/ObjectTerritory2AssignmentRule", fmt.Sprintf(`{"MasterLabel":"Bad","DeveloperName":"Bad","Territory2ModelId":%q,"IsActive":true,"BooleanFilter":"1 AND 2"}`, m.model), false)
	wantREST(t, "unusable rule created active", code, body, 400, "FIELD_INTEGRITY_EXCEPTION")
	rule := f.created("ObjectTerritory2AssignmentRule", fmt.Sprintf(`{"MasterLabel":"Kept","DeveloperName":"Kept","Territory2ModelId":%q}`, m.model))
	member := f.created("UserTerritory2Association", fmt.Sprintf(`{"UserId":%q,"Territory2Id":%q}`, std.user, m.west))
	// An archived model and everything in it can't be changed (D82-03).
	if code, body = f.do("PATCH", "sobjects/Territory2Model/"+m.model, `{"State":"Archived"}`, false); code != 204 {
		t.Fatal(code, body)
	}
	for _, refused := range [][3]string{
		{"PATCH", "sobjects/Territory2/" + m.west, `{"Name":"Renamed"}`},
		{"DELETE", "sobjects/Territory2/" + m.california, ""},
		{"PATCH", "sobjects/Territory2Model/" + m.model, `{"Name":"Renamed"}`},
		{"POST", "sobjects/UserTerritory2Association", fmt.Sprintf(`{"UserId":%q,"Territory2Id":%q}`, f.user, m.west)},
		{"DELETE", "sobjects/UserTerritory2Association/" + member, ""},
		{"POST", "sobjects/ObjectTerritory2Association", fmt.Sprintf(`{"ObjectId":%q,"Territory2Id":%q}`, f.account, m.california)},
		{"POST", "sobjects/ObjectTerritory2AssignmentRuleItem", fmt.Sprintf(`{"RuleId":%q,"Field":"Account.BillingState","Operation":"equals","Value":"CA","SortOrder":1}`, rule)},
		{"POST", "sobjects/RuleTerritory2Association", fmt.Sprintf(`{"RuleId":%q,"Territory2Id":%q}`, rule, m.west)},
		{"DELETE", "sobjects/ObjectTerritory2AssignmentRule/" + rule, ""},
	} {
		code, body = f.do(refused[0], refused[1], refused[2], false)
		wantREST(t, "archived model: "+refused[0]+" "+refused[1], code, body, 400, "INVALID_OPERATION")
	}
	// Deleting the model takes its territories, groups and assignments along.
	if code, body = f.do("DELETE", "sobjects/Territory2Model/"+m.model, "", false); code != 204 {
		t.Fatal(code, body)
	}
	if n := f.setupCount("SELECT (SELECT count(*) FROM sc_setup.territory2 WHERE tenant_id=$1 AND territory2_model_id=$2)+(SELECT count(*) FROM sc_setup.groups WHERE tenant_id=$1 AND type='Territory' AND territory2_id<>$3)", m.model, elsewhere); n != 0 {
		t.Fatalf("left behind: %d", n)
	}
}

// D82-08 to D82-10: active rules place an account when it is saved and every
// account on demand; assignments made by hand are left alone.
func TestTerritoryAssignmentRules(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Account", "None")
	m := newTerritoryModel(t, f)
	rep := f.newUser("t82-rule-rep", "Standard User")
	f.created("UserTerritory2Association", fmt.Sprintf(`{"UserId":%q,"Territory2Id":%q}`, rep.user, m.california))
	f.created("Account", `{"Name":"T82 Early","BillingState":"CA","Industry":"Banking"}`)
	byHand := f.created("Account", `{"Name":"T82 By hand","BillingState":"NV"}`)
	f.created("ObjectTerritory2Association", fmt.Sprintf(`{"ObjectId":%q,"Territory2Id":%q}`, byHand, m.california))
	rule := f.created("ObjectTerritory2AssignmentRule", fmt.Sprintf(`{"MasterLabel":"California banks","DeveloperName":"CA_Banks","Territory2ModelId":%q,"BooleanFilter":"1 AND (2 OR 3)"}`, m.model))
	for i, item := range []string{`"Field":"BillingState","Operation":"equals","Value":"CA"`, `"Field":"Industry","Operation":"equals","Value":"Banking"`, `"Field":"Account.Name","Operation":"startsWith","Value":"T82 Bank"`} {
		f.created("ObjectTerritory2AssignmentRuleItem", fmt.Sprintf(`{"RuleId":%q,"SortOrder":%d,%s}`, rule, i+1, item))
	}
	f.created("RuleTerritory2Association", fmt.Sprintf(`{"RuleId":%q,"Territory2Id":%q}`, rule, m.california))
	// A rule that can't be evaluated can't be turned on.
	bad := f.created("ObjectTerritory2AssignmentRule", fmt.Sprintf(`{"MasterLabel":"Bad","DeveloperName":"Bad","Territory2ModelId":%q}`, m.model))
	f.created("ObjectTerritory2AssignmentRuleItem", fmt.Sprintf(`{"RuleId":%q,"SortOrder":1,"Field":"NoSuchField__c","Operation":"equals","Value":"x"}`, bad))
	code, body := f.do("PATCH", "sobjects/ObjectTerritory2AssignmentRule/"+bad, `{"IsActive":true}`, false)
	wantREST(t, "unusable rule", code, body, 400, "FIELD_INTEGRITY_EXCEPTION")
	if code, body = f.do("PATCH", "sobjects/ObjectTerritory2AssignmentRule/"+rule, `{"IsActive":true}`, false); code != 204 {
		t.Fatal(code, body)
	}
	code, body = f.do("POST", "candidate/territories/runRules", "", false)
	wantREST(t, "run without an active model", code, body, 400, "INVALID_OPERATION")
	m.activate(t, f)
	assigned := func() string {
		var out *string
		if e := f.s.pool.QueryRow(t.Context(), `SELECT string_agg(substr(a.name,5)||':'||replace(o.association_cause,'Territory2',''),',' ORDER BY a.name)
			FROM sc_setup.object_territory2_associations o JOIN public.accounts a ON a.tenant_id=o.tenant_id AND a.id=o.object_id
			WHERE o.tenant_id=$1 AND o.territory2_id=$2`, f.tenant, m.california).Scan(&out); e != nil {
			t.Fatal(e)
		}
		if out == nil {
			return ""
		}
		return *out
	}
	if got := assigned(); got != "By hand:Manual" {
		t.Fatalf("before any run: %q", got)
	}
	// On save.
	bank := f.created("Account", `{"Name":"T82 Bank of Somewhere","BillingState":"CA"}`)
	moving := f.created("Account", `{"Name":"T82 Moving","BillingState":"CA","Industry":"Banking"}`)
	f.created("Account", `{"Name":"T82 Texas","BillingState":"TX","Industry":"Banking"}`)
	if got := assigned(); got != "Bank of Somewhere:AssignmentRule,By hand:Manual,Moving:AssignmentRule" {
		t.Fatalf("after saves: %q", got)
	}
	if got := visible(rep, "Account"); got != "Bank of Somewhere,By hand,Moving" {
		t.Fatalf("rep sees %q", got)
	}
	if code, body = f.do("PATCH", "sobjects/Account/"+moving, `{"BillingState":"TX"}`, false); code != 204 {
		t.Fatal(code, body)
	}
	if got := assigned(); got != "Bank of Somewhere:AssignmentRule,By hand:Manual" {
		t.Fatalf("after the move: %q", got)
	}
	// On demand: the account from before the rule is placed.
	code, body = f.do("POST", "candidate/territories/runRules", "", false)
	if code != 200 || body.(map[string]any)["accounts"].(float64) < 5 {
		t.Fatal(code, body)
	}
	if got := assigned(); got != "Bank of Somewhere:AssignmentRule,By hand:Manual,Early:AssignmentRule" {
		t.Fatalf("after the run: %q", got)
	}
	_, model := f.query("SELECT LastRunRulesEndDate FROM Territory2Model WHERE Id = '" + m.model + "'")
	if model.(map[string]any)["records"].([]any)[0].(map[string]any)["LastRunRulesEndDate"] == nil {
		t.Fatal(model)
	}
	std := f.newUser("t82-rule-std", "Standard User")
	code, body = std.do("POST", "candidate/territories/runRules", "", false)
	wantREST(t, "standard user runs rules", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	// An inherited rule also places accounts in the territories below.
	if code, body = f.do("DELETE", "sobjects/Account/"+bank, "", false); code != 204 {
		t.Fatal(code, body)
	}
	wide := f.created("ObjectTerritory2AssignmentRule", fmt.Sprintf(`{"MasterLabel":"Nevada","DeveloperName":"Nevada","Territory2ModelId":%q,"IsActive":false}`, m.model))
	f.created("ObjectTerritory2AssignmentRuleItem", fmt.Sprintf(`{"RuleId":%q,"SortOrder":1,"Field":"BillingState","Operation":"equals","Value":"NV"}`, wide))
	f.created("RuleTerritory2Association", fmt.Sprintf(`{"RuleId":%q,"Territory2Id":%q,"IsInherited":true}`, wide, m.west))
	if code, body = f.do("PATCH", "sobjects/ObjectTerritory2AssignmentRule/"+wide, `{"IsActive":true}`, false); code != 204 {
		t.Fatal(code, body)
	}
	nevada := f.created("Account", `{"Name":"T82 Reno","BillingState":"NV"}`)
	if n := f.setupCount("SELECT count(*) FROM sc_setup.object_territory2_associations WHERE tenant_id=$1 AND object_id=$2 AND association_cause='Territory2AssignmentRule'", nevada); n != 2 {
		t.Fatalf("inherited rule placed the account in %d territories", n)
	}
}

func TestTerritoryRoleInheritance(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Account", "None")
	m := newTerritoryModel(t, f)
	team := newForecastTeam(t, f)
	member := f.created("UserTerritory2Association", fmt.Sprintf(`{"UserId":%q,"Territory2Id":%q}`, team.rep1.user, m.west))
	account := f.created("Account", `{"Name":"T82 Shared"}`)
	f.created("ObjectTerritory2Association", fmt.Sprintf(`{"ObjectId":%q,"Territory2Id":%q}`, account, m.california))
	m.activate(t, f)
	check := func(want string) {
		t.Helper()
		if got := visible(team.boss, "Account"); got != want {
			t.Fatalf("boss sees %q, want %q", got, want)
		}
		if got := visible(team.rep2, "Account"); got != "" {
			t.Fatalf("peer sees %q", got)
		}
	}
	check("Shared")
	for _, active := range []bool{false, true} {
		if code, body := f.do("PATCH", "sobjects/User/"+team.rep1.user, fmt.Sprintf(`{"IsActive":%t}`, active), false); code != 204 {
			t.Fatal(code, body)
		}
		if active {
			check("Shared")
		} else {
			check("")
		}
	}
	if code, body := f.do("DELETE", "sobjects/UserTerritory2Association/"+member, "", false); code != 204 {
		t.Fatal(code, body)
	}
	check("")
}

func TestTerritoryRuleDependencies(t *testing.T) {
	f := newWriteFixture(t)
	m := newTerritoryModel(t, f)
	ctx := t.Context()
	if _, err := metadata.CreateField(ctx, f.s.pool, f.tenant, metadata.FieldInput{Object: "Account", Name: "Region__c", Label: "Region", Type: "Text", Length: 20}); err != nil {
		t.Fatal(err)
	}
	add := func(name, field, territory string) string {
		rule := f.created("ObjectTerritory2AssignmentRule", fmt.Sprintf(`{"MasterLabel":%q,"DeveloperName":%q,"Territory2ModelId":%q}`, name, name, m.model))
		f.created("ObjectTerritory2AssignmentRuleItem", fmt.Sprintf(`{"RuleId":%q,"SortOrder":1,"Field":%q,"Operation":"equals","Value":"CA"}`, rule, field))
		f.created("RuleTerritory2Association", fmt.Sprintf(`{"RuleId":%q,"Territory2Id":%q}`, rule, territory))
		if code, body := f.do("PATCH", "sobjects/ObjectTerritory2AssignmentRule/"+rule, `{"IsActive":true}`, false); code != 204 {
			t.Fatal(code, body)
		}
		return rule
	}
	west := add("Region", "Account.Region__c", m.west)
	ca := add("State", "BillingState", m.california)
	m.activate(t, f)
	if err := metadata.DeleteField(ctx, f.s.pool, f.tenant, "Account", "Region__c"); err == nil || !strings.Contains(err.Error(), "active territory rule Region") {
		t.Fatalf("field deletion: %v", err)
	}
	account := f.created("Account", `{"Name":"T82 Region","Region__c":"CA"}`)
	check := func(n int) {
		t.Helper()
		if got := f.setupCount("SELECT count(*) FROM sc_setup.object_territory2_associations WHERE tenant_id=$1 AND object_id=$2", account); got != n {
			t.Fatalf("got %d assignments, want %d", got, n)
		}
	}
	check(1)
	// Simulate a legacy broken rule. Its existing placement must survive
	// while the valid rule still places and removes this account.
	if _, err := f.s.pool.Exec(ctx, "UPDATE sc_setup.object_territory2_assignment_rule_items SET field='Missing__c' WHERE tenant_id=$1 AND rule_id=$2", f.tenant, west); err != nil {
		t.Fatal(err)
	}
	patch := func(path, body string) {
		t.Helper()
		if code, result := f.do("PATCH", "sobjects/"+path, body, false); code != 204 {
			t.Fatal(code, result)
		}
	}
	patch("Account/"+account, `{"BillingState":"CA","Region__c":"OR"}`)
	check(2)
	patch("Account/"+account, `{"BillingState":"NV"}`)
	check(1)
	for _, id := range []string{west, ca} {
		patch("ObjectTerritory2AssignmentRule/"+id, `{"IsActive":false}`)
	}
	patch("Account/"+account, `{"Description":"No rules left"}`)
	check(0)
}
