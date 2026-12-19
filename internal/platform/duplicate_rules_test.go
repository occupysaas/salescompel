package platform

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadeploy"
)

// call sends a request with headers and decodes the JSON answer.
func (f readFixture) call(method, path, body string, headers map[string]string) (int, any) {
	f.t.Helper()
	w := f.send(method, path, body, headers)
	var out any
	if w.Body.Len() > 0 {
		if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
			f.t.Fatalf("non-json response %s", w.Body.String())
		}
	}
	return w.Code, out
}

var allowSave = map[string]string{"Sforce-Duplicate-Rule-Header": "allowSave=true"}

func (f readFixture) saved(object, body string, headers map[string]string) string {
	f.t.Helper()
	code, out := f.call("POST", "sobjects/"+object, body, headers)
	if code != 201 {
		f.t.Fatalf("create %s %s: %d %v", object, body, code, out)
	}
	return out.(map[string]any)["id"].(string)
}

// duplicate asserts a DUPLICATES_DETECTED answer and returns its result.
func duplicate(t *testing.T, code int, out any) map[string]any {
	t.Helper()
	errors, _ := out.([]any)
	if code != 400 || len(errors) != 1 {
		t.Fatalf("want one DUPLICATES_DETECTED error, got %d %v", code, out)
	}
	e := errors[0].(map[string]any)
	result, _ := e["duplicateResult"].(map[string]any)
	if e["errorCode"] != "DUPLICATES_DETECTED" || result == nil || e["message"] != result["errorMessage"] {
		t.Fatalf("want DUPLICATES_DETECTED with a result, got %v", out)
	}
	return result
}

func matchRecords(result map[string]any) (ids []string) {
	for _, m := range result["matchResults"].([]any) {
		for _, r := range m.(map[string]any)["matchRecords"].([]any) {
			ids = append(ids, r.(map[string]any)["record"].(map[string]any)["Id"].(string))
		}
	}
	return ids
}

// The standard account rule alerts on create: the API refuses the duplicate
// until the caller accepts the alert with allowSave, and lets an edit pass.
func TestStandardAccountDuplicateRule(t *testing.T) {
	f := newReadFixture(t)
	first := f.saved("Account", `{"Name":"Orange Sporting Company","Phone":"(415) 555-1234","BillingCity":"San Francisco"}`, nil)
	f.saved("Account", `{"Name":"Orange Sporting Company"}`, nil) // the name alone is not a match
	f.saved("Account", `{"Name":"Blue Sporting Company","Phone":"415-555-1234"}`, nil)

	code, out := f.call("POST", "sobjects/Account", `{"Name":"orange sporting inc","Phone":"+1 415 555 1234"}`, nil)
	result := duplicate(t, code, out)
	if result["allowSave"] != true || result["duplicateRule"] != "Standard_Account_Duplicate_Rule" || result["duplicateRuleEntityType"] != "Account" || result["errorMessage"] != "Use one of these records?" {
		t.Fatal(result)
	}
	match := result["matchResults"].([]any)[0].(map[string]any)
	if match["rule"] != "Standard_Account_Match_Rule" || match["entityType"] != "Account" || match["size"] != float64(1) || match["success"] != true {
		t.Fatal(match)
	}
	record := match["matchRecords"].([]any)[0].(map[string]any)
	if got := record["record"].(map[string]any); got["Id"] != first || got["Name"] != nil || got["attributes"].(map[string]any)["type"] != "Account" {
		t.Fatal(record)
	}
	if ids := matchRecords(result); len(ids) != 1 {
		t.Fatal(ids)
	}
	code, out = f.call("POST", "sobjects/Account", `{"Name":"orange sporting inc","Phone":"+1 415 555 1234"}`, map[string]string{"Sforce-Duplicate-Rule-Header": "includeRecordDetails=true"})
	details := duplicate(t, code, out)["matchResults"].([]any)[0].(map[string]any)["matchRecords"].([]any)[0].(map[string]any)["record"].(map[string]any)
	if details["Name"] != "Orange Sporting Company" || details["Phone"] != "(415) 555-1234" {
		t.Fatal(details)
	}
	second := f.saved("Account", `{"Name":"orange sporting inc","Phone":"+1 415 555 1234"}`, allowSave)
	// The standard rule only reports on edit, so an edit into a duplicate saves.
	if code, out = f.call("PATCH", "sobjects/Account/"+second, `{"BillingCity":"San Francisco","BillingState":"CA"}`, nil); code != 204 {
		t.Fatal(code, out)
	}
}

// The standard contact and lead rules match across the two objects.
func TestStandardPersonDuplicateRules(t *testing.T) {
	f := newReadFixture(t)
	contact := f.saved("Contact", `{"FirstName":"Robert","LastName":"O'Reilly","Email":"bob@example.com","AccountId":"`+f.account+`","Title":"VP of Sales"}`, nil)
	lead := f.saved("Lead", `{"FirstName":"Marc","LastName":"Benioff","Company":"Read fixture","Phone":"1-415-555-1234"}`, nil)

	code, out := f.call("POST", "sobjects/Contact", `{"FirstName":"Bob","LastName":"OReilly","Email":"BOB@example.com"}`, nil)
	if ids := matchRecords(duplicate(t, code, out)); len(ids) != 1 || ids[0] != contact {
		t.Fatal(ids, out)
	}
	// The names swapped, and the account's name standing in for the company.
	code, out = f.call("POST", "sobjects/Lead", `{"FirstName":"O'Reilly","LastName":"Robert","Company":"Read Fixture Inc","Title":"VP Sales"}`, nil)
	result := duplicate(t, code, out)
	if ids := matchRecords(result); len(ids) != 1 || ids[0] != contact || result["matchResults"].([]any)[0].(map[string]any)["entityType"] != "Contact" {
		t.Fatal(result)
	}
	code, out = f.call("POST", "sobjects/Contact", `{"FirstName":"Mark","LastName":"Benioff","Phone":"(415) 555-1234"}`, nil)
	if ids := matchRecords(duplicate(t, code, out)); len(ids) != 1 || ids[0] != lead {
		t.Fatal(ids, out)
	}
	f.saved("Contact", `{"FirstName":"Mark","LastName":"Benioff","Phone":"(415) 555-1234"}`, allowSave)
	f.saved("Contact", `{"FirstName":"Mary","LastName":"Benioff","Phone":"(212) 555-9999"}`, nil)
	f.saved("Lead", `{"LastName":"Unrelated","Company":"Somewhere"}`, nil)
}

// deployRules deploys rule files and fails the test unless they apply.
func (f readFixture) deployRules(files map[string]string) {
	f.t.Helper()
	files["package.xml"] = string(mdapi.Package{Version: "65.0", Types: []mdapi.PackageType{
		{Name: "DuplicateRule", Members: []string{"*"}}, {Name: "MatchingRules", Members: []string{"*"}},
	}}.Marshal())
	var zipped bytes.Buffer
	zw := zip.NewWriter(&zipped)
	for name, data := range files {
		w, e := zw.Create(name)
		if e != nil {
			f.t.Fatal(e)
		}
		_, _ = w.Write([]byte(data))
	}
	if e := zw.Close(); e != nil {
		f.t.Fatal(e)
	}
	ctx := context.Background()
	id, e := metadeploy.StartDeploy(ctx, f.s.pool, f.tenant, f.user, zipped.Bytes(), mdapi.DeployOptions{RollbackOnError: true})
	if e != nil {
		f.t.Fatal(e)
	}
	if ran, e := (&metadeploy.Engine{Pool: f.s.pool}).RunOnceTenant(ctx, f.tenant); !ran || e != nil {
		f.t.Fatal(ran, e)
	}
	if r, e := metadeploy.DeployStatus(ctx, f.s.pool, f.tenant, id, true); e != nil || !r.Success {
		f.t.Fatal(r.ErrorMessage, r.Details, e)
	}
}

const textMatching = `<MatchingRules><matchingRules><fullName>Text_Match</fullName><label>Text</label>` +
	`<matchingRuleItems><fieldName>Compat_Text__c</fieldName><matchingMethod>Exact</matchingMethod></matchingRuleItems>` +
	`<matchingRuleItems><blankValueBehavior>MatchBlanks</blankValueBehavior><fieldName>Phone</fieldName><matchingMethod>Exact</matchingMethod></matchingRuleItems>` +
	`<ruleStatus>Active</ruleStatus></matchingRules></MatchingRules>`

func textRule(insert, update, security string) string {
	return `<DuplicateRule><actionOnInsert>` + insert + `</actionOnInsert><actionOnUpdate>` + update + `</actionOnUpdate><alertText>Same text.</alertText>` +
		`<duplicateRuleMatchRules><matchRuleSObjectType>Account</matchRuleSObjectType><matchingRule>Text_Match</matchingRule></duplicateRuleMatchRules>` +
		`<isActive>true</isActive><masterLabel>Text</masterLabel><operationsOnInsert>Alert</operationsOnInsert><operationsOnUpdate>Alert</operationsOnUpdate>` +
		`<securityOption>` + security + `</securityOption><sortOrder>1</sortOrder></DuplicateRule>`
}

// A deployed rule that blocks: allowSave doesn't help, an edit runs it only
// when it changes a field of the matching rule, and every API reports it.
func TestDeployedDuplicateRuleBlocks(t *testing.T) {
	f := newReadFixture(t) // the fixture account has Compat_Text__c "secret" and no phone
	f.deployRules(map[string]string{"matchingRules/Account.matchingRule": textMatching, "duplicateRules/Account.Text.duplicateRule": textRule("Block", "Block", "EnforceSharingRules")})

	code, out := f.call("POST", "sobjects/Account", `{"Name":"Copy","Compat_Text__c":"SECRET"}`, allowSave)
	result := duplicate(t, code, out)
	match := result["matchResults"].([]any)[0].(map[string]any)
	if result["allowSave"] != false || result["duplicateRule"] != "Text" || result["errorMessage"] != "Same text." || match["rule"] != "Text_Match" || match["matchEngine"] != "ExactMatchEngine" {
		t.Fatal(result)
	}
	record := match["matchRecords"].([]any)[0].(map[string]any)
	diffs, _ := json.Marshal(record["fieldDiffs"])
	if record["record"].(map[string]any)["Id"] != f.account || record["matchConfidence"] != float64(100) || string(diffs) != `[{"difference":"Same","name":"Compat_Text__c"},{"difference":"Null","name":"Phone"}]` {
		t.Fatal(record, string(diffs))
	}
	// A phone on one side only is not a match, and nor is another text.
	other := f.saved("Account", `{"Name":"Other","Compat_Text__c":"secret","Phone":"1"}`, nil)
	f.saved("Account", `{"Name":"Third","Compat_Text__c":"open"}`, nil)

	if code, out = f.call("PATCH", "sobjects/Account/"+other, `{"Name":"Renamed"}`, nil); code != 204 {
		t.Fatal(code, out)
	}
	code, out = f.call("PATCH", "sobjects/Account/"+other, `{"Phone":null}`, nil)
	if ids := matchRecords(duplicate(t, code, out)); len(ids) != 1 || ids[0] != f.account {
		t.Fatal(ids)
	}

	code, out = f.call("POST", "composite/sobjects", `{"allOrNone":false,"records":[{"attributes":{"type":"Account"},"Name":"A","Compat_Text__c":"secret"},{"attributes":{"type":"Account"},"Name":"B","Compat_Text__c":"new"}]}`, nil)
	items, _ := out.([]any)
	if code != 200 || len(items) != 2 || items[1].(map[string]any)["success"] != true {
		t.Fatal(code, out)
	}
	failed := items[0].(map[string]any)["errors"].([]any)[0].(map[string]any)
	if failed["statusCode"] != "DUPLICATES_DETECTED" || failed["message"] != "Same text." || failed["duplicateResult"].(map[string]any)["duplicateRule"] != "Text" {
		t.Fatal(failed)
	}
	code, out = f.call("POST", "composite/tree/Account", `{"records":[{"attributes":{"type":"Account","referenceId":"r1"},"Name":"T","Compat_Text__c":"secret"}]}`, nil)
	tree, _ := out.(map[string]any)
	if code != 400 || tree["hasErrors"] != true {
		t.Fatal(code, out)
	}
	if e := tree["results"].([]any)[0].(map[string]any)["errors"].([]any)[0].(map[string]any); e["statusCode"] != "DUPLICATES_DETECTED" || e["duplicateResult"] == nil {
		t.Fatal(e)
	}
	code, out = f.call("POST", "composite", `{"compositeRequest":[{"method":"POST","url":"/services/data/v65.0/sobjects/Account","referenceId":"a","body":{"Name":"C","Compat_Text__c":"secret"}}]}`, nil)
	sub := out.(map[string]any)["compositeResponse"].([]any)[0].(map[string]any)
	if e := sub["body"].([]any)[0].(map[string]any); code != 200 || sub["httpStatusCode"] != float64(400) || e["errorCode"] != "DUPLICATES_DETECTED" || e["duplicateResult"] == nil {
		t.Fatal(code, out)
	}
}

// An alert rule lets the save through once the caller accepts it; a rule
// that neither blocks nor alerts changes nothing; an inactive rule and an
// inactive matching rule don't run.
func TestDeployedDuplicateRuleAlerts(t *testing.T) {
	f := newReadFixture(t)
	files := func(rule string) map[string]string {
		return map[string]string{"matchingRules/Account.matchingRule": textMatching, "duplicateRules/Account.Text.duplicateRule": rule}
	}
	f.deployRules(files(textRule("Allow", "Allow", "EnforceSharingRules")))
	code, out := f.call("POST", "sobjects/Account", `{"Name":"Copy","Compat_Text__c":"secret"}`, nil)
	if result := duplicate(t, code, out); result["allowSave"] != true {
		t.Fatal(result)
	}
	second := f.saved("Account", `{"Name":"Copy","Compat_Text__c":"secret"}`, allowSave)
	code, out = f.call("PATCH", "sobjects/Account/"+second, `{"Compat_Text__c":"Secret"}`, nil)
	if ids := matchRecords(duplicate(t, code, out)); len(ids) != 1 || ids[0] != f.account {
		t.Fatal(ids)
	}
	if code, out = f.call("PATCH", "sobjects/Account/"+second, `{"Compat_Text__c":"Secret"}`, allowSave); code != 204 {
		t.Fatal(code, out)
	}
	quiet := strings.NewReplacer("<operationsOnInsert>Alert</operationsOnInsert>", "<operationsOnInsert>Report</operationsOnInsert>", "<operationsOnUpdate>Alert</operationsOnUpdate>", "").Replace(textRule("Allow", "Allow", "EnforceSharingRules"))
	f.deployRules(files(quiet))
	f.saved("Account", `{"Name":"Quiet","Compat_Text__c":"secret"}`, nil)
	f.deployRules(files(strings.Replace(textRule("Block", "Block", "EnforceSharingRules"), "<isActive>true<", "<isActive>false<", 1)))
	f.saved("Account", `{"Name":"Inactive rule","Compat_Text__c":"secret"}`, nil)
	f.deployRules(map[string]string{"matchingRules/Account.matchingRule": strings.Replace(textMatching, ">Active<", ">Inactive<", 1), "duplicateRules/Account.Text.duplicateRule": textRule("Block", "Block", "EnforceSharingRules")})
	f.saved("Account", `{"Name":"Inactive matching","Compat_Text__c":"secret"}`, nil)

	// The standard rule can be switched off like any other.
	first := f.saved("Account", `{"Name":"Orange Sporting","Phone":"415-555-1234"}`, nil)
	code, out = f.call("POST", "sobjects/Account", `{"Name":"Orange Sporting","Phone":"415-555-1234"}`, nil)
	if ids := matchRecords(duplicate(t, code, out)); len(ids) != 1 || ids[0] != first {
		t.Fatal(ids)
	}
	standard := `<DuplicateRule><actionOnInsert>Allow</actionOnInsert><actionOnUpdate>Allow</actionOnUpdate><duplicateRuleMatchRules><matchRuleSObjectType>Account</matchRuleSObjectType><matchingRule>Standard_Account_Match_Rule</matchingRule></duplicateRuleMatchRules><isActive>false</isActive><masterLabel>Standard Account Duplicate Rule</masterLabel><operationsOnInsert>Alert</operationsOnInsert><securityOption>EnforceSharingRules</securityOption><sortOrder>1</sortOrder></DuplicateRule>`
	f.deployRules(map[string]string{"duplicateRules/Account.Standard_Account_Duplicate_Rule.duplicateRule": standard})
	f.saved("Account", `{"Name":"Orange Sporting","Phone":"415-555-1234"}`, nil)
}

// A rule that enforces sharing finds nothing in an object the saving user
// can't read, so the save goes through.
func TestDuplicateRuleAccess(t *testing.T) {
	f := newReadFixture(t)
	lead := f.saved("Lead", `{"FirstName":"Grace","LastName":"Hopper","Company":"Navy","Email":"grace@example.com"}`, nil)
	const contact = `{"FirstName":"Grace","LastName":"Hopper","Email":"grace@example.com"}`
	code, out := f.call("POST", "sobjects/Contact", contact, nil)
	if ids := matchRecords(duplicate(t, code, out)); len(ids) != 1 || ids[0] != lead {
		t.Fatal(ids)
	}
	f.profile("Standard User")
	f.revoke("Standard User", "Lead")
	f.saved("Contact", contact, nil)
}

// A rule that bypasses sharing names the duplicate but never returns its
// fields, a field name is matched whatever its case, and text with accents
// or punctuation still finds its twin.
func TestDuplicateRuleDetailsAndSpelling(t *testing.T) {
	f := newReadFixture(t)
	matching := strings.NewReplacer("Compat_Text__c", "compat_text__C", "</MatchingRules>",
		`<matchingRules><fullName>City_Match</fullName><label>City</label><matchingRuleItems><fieldName>billingcity</fieldName><matchingMethod>City</matchingMethod></matchingRuleItems>`+
			`<matchingRuleItems><fieldName>BillingPostalCode</fieldName><matchingMethod>Zip</matchingMethod></matchingRuleItems><ruleStatus>Active</ruleStatus></matchingRules></MatchingRules>`).Replace(textMatching)
	city := strings.NewReplacer("Text_Match", "City_Match", "<masterLabel>Text<", "<masterLabel>City<", "<sortOrder>1<", "<sortOrder>2<").Replace(textRule("Block", "Block", "EnforceSharingRules"))
	f.deployRules(map[string]string{"matchingRules/Account.matchingRule": matching, "duplicateRules/Account.Text.duplicateRule": textRule("Block", "Block", "BypassSharingRules"), "duplicateRules/Account.City.duplicateRule": city})
	details := map[string]string{"Sforce-Duplicate-Rule-Header": "includeRecordDetails=true"}

	code, out := f.call("POST", "sobjects/Account", `{"Name":"Copy","Compat_Text__c":"secret"}`, details)
	record := duplicate(t, code, out)["matchResults"].([]any)[0].(map[string]any)["matchRecords"].([]any)[0].(map[string]any)["record"].(map[string]any)
	if record["Id"] != f.account || len(record) != 2 {
		t.Fatal(record)
	}
	if diffs := duplicate(t, code, out)["matchResults"].([]any)[0].(map[string]any)["matchRecords"].([]any)[0].(map[string]any)["fieldDiffs"].([]any); len(diffs) != 0 {
		t.Fatal(diffs)
	}
	// Accepting an alert is no way past a later rule that blocks.
	f.saved("Account", `{"Name":"Orange Sporting","BillingPostalCode":"94105","Compat_Text__c":"other"}`, nil)
	code, out = f.call("POST", "sobjects/Account", `{"Name":"Orange Sporting","BillingPostalCode":"94105","Compat_Text__c":"mine"}`, nil)
	if alert := duplicate(t, code, out); alert["duplicateRule"] != "Standard_Account_Duplicate_Rule" {
		t.Fatal(alert)
	}
	code, out = f.call("POST", "sobjects/Account", `{"Name":"Orange Sporting","BillingPostalCode":"94105","Compat_Text__c":"secret"}`, allowSave)
	if blocked := duplicate(t, code, out); blocked["duplicateRule"] != "Text" || blocked["allowSave"] != false {
		t.Fatal(blocked)
	}
	twin := f.saved("Account", `{"Name":"Twin","BillingCity":"Zürich","BillingPostalCode":"E1 6AN"}`, nil)
	// The same text finds its twin even where the comparison drops an accent
	// or a space that the candidate search can't (G77-05).
	code, out = f.call("POST", "sobjects/Account", `{"Name":"A","BillingCity":"Zürich","BillingPostalCode":"E1 6AN"}`, details)
	result := duplicate(t, code, out)
	record = result["matchResults"].([]any)[0].(map[string]any)["matchRecords"].([]any)[0].(map[string]any)["record"].(map[string]any)
	if result["duplicateRule"] != "City" || record["Id"] != twin || record["BillingCity"] != "Zürich" || record["Name"] != "Twin" {
		t.Fatal(result)
	}
	f.saved("Account", `{"Name":"O'Fallon one","BillingCity":"O'Fallon","BillingPostalCode":"63366"}`, nil)
	code, out = f.call("POST", "sobjects/Account", `{"Name":"O'Fallon two","BillingCity":"O'Fallon","BillingPostalCode":"63366-1234"}`, nil)
	duplicate(t, code, out)
}
