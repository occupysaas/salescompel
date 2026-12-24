package metadeploy

import (
	"strings"
	"testing"

	"salescompel/internal/mdapi"
)

const (
	customMatching = `<MatchingRules><matchingRules><fullName>Site_Match</fullName><label>Site match</label>` +
		`<matchingRuleItems><blankValueBehavior>NullNotAllowed</blankValueBehavior><fieldName>Name</fieldName><matchingMethod>CompanyName</matchingMethod></matchingRuleItems>` +
		`<matchingRuleItems><fieldName>Phone</fieldName><matchingMethod>Exact</matchingMethod></matchingRuleItems>` +
		`<ruleStatus>Active</ruleStatus></matchingRules></MatchingRules>`
	customDuplicate = `<DuplicateRule><actionOnInsert>Block</actionOnInsert><actionOnUpdate>Allow</actionOnUpdate><alertText>Same site.</alertText>` +
		`<duplicateRuleMatchRules><matchRuleSObjectType>Account</matchRuleSObjectType><matchingRule>Site_Match</matchingRule></duplicateRuleMatchRules>` +
		`<isActive>true</isActive><masterLabel>Site</masterLabel><operationsOnUpdate>Alert</operationsOnUpdate><securityOption>BypassSharingRules</securityOption><sortOrder>2</sortOrder></DuplicateRule>`
)

func ruleManifest() string {
	return string(mdapi.Package{Version: "65.0", Types: []mdapi.PackageType{
		{Name: "DuplicateRule", Members: []string{"*"}}, {Name: "MatchingRule", Members: []string{"Account.Site_Match", "Account.Standard_Account_Match_Rule"}},
	}}.Marshal())
}

func ruleProblems(r mdapi.DeployResult) (out []string) {
	if r.Details == nil {
		return nil
	}
	for _, m := range append(r.Details.ComponentFailures, r.Details.ComponentSuccesses...) {
		if m.Problem != "" {
			out = append(out, m.ComponentType+" "+m.FullName+": "+m.ProblemType+" "+m.Problem)
		}
	}
	return out
}

// Duplicate rules and matching rules deploy as applied components, are
// checked first, and come back on retrieve next to the standard rules.
func TestDeployDuplicateRules(t *testing.T) {
	f := setup(t)
	r := f.files(map[string]string{"package.xml": ruleManifest(), "matchingRules/Account.matchingRule": customMatching, "duplicateRules/Account.Site.duplicateRule": customDuplicate})
	if !r.Success || len(ruleProblems(r)) != 0 || *r.NumberComponentsDeployed != 2 {
		t.Fatal(r.ErrorMessage, ruleProblems(r), *r.NumberComponentsDeployed)
	}
	for name, c := range map[string]struct{ path, body, want string }{
		"method":   {"matchingRules/Account.matchingRule", strings.Replace(customMatching, "CompanyName", "Sounds", 1), `"Sounds" is not a matching method`},
		"field":    {"matchingRules/Account.matchingRule", strings.Replace(customMatching, "<fieldName>Phone<", "<fieldName>Nope__c<", 1), "no field named Nope__c on Account"},
		"status":   {"matchingRules/Account.matchingRule", strings.Replace(customMatching, ">Active<", ">Activating<", 1), "use Active or Inactive"},
		"logic":    {"matchingRules/Account.matchingRule", strings.Replace(customMatching, "<label>", "<booleanFilter>1 OR 3</booleanFilter><label>", 1), "filter logic: unexpected 3"},
		"action":   {"duplicateRules/Account.Site.duplicateRule", strings.Replace(customDuplicate, ">Block<", ">Warn<", 1), `actionOnInsert: "Warn" is not Allow or Block`},
		"security": {"duplicateRules/Account.Site.duplicateRule", strings.Replace(customDuplicate, "BypassSharingRules", "Open", 1), "securityOption"},
		"object":   {"duplicateRules/Missing__c.Site.duplicateRule", customDuplicate, "no CustomObject named Missing__c found"},
	} {
		got := f.files(map[string]string{"package.xml": ruleManifest(), c.path: c.body})
		if got.Success || len(ruleProblems(got)) != 1 || !strings.Contains(ruleProblems(got)[0], c.want) {
			t.Errorf("%s: %v %v", name, got.Success, ruleProblems(got))
		}
	}
	// A rule with conditions is kept, with the reason it doesn't run.
	filtered := strings.Replace(customDuplicate, "<isActive>", "<duplicateRuleFilter><duplicateRuleFilterItems><field>Name</field><operation>equals</operation><value>x</value><sortOrder>1</sortOrder><table>Account</table></duplicateRuleFilterItems></duplicateRuleFilter><isActive>", 1)
	r = f.files(map[string]string{"package.xml": ruleManifest(), "duplicateRules/Account.Filtered.duplicateRule": filtered})
	if got := ruleProblems(r); !r.Success || len(got) != 1 || got[0] != "DuplicateRule Account.Filtered: Info "+storedText+" Its conditions (duplicateRuleFilter) are not supported." {
		t.Fatal(r.Success, got)
	}

	list, err := ListMetadata(f.ctx, f.Pool, f.tenant, []mdapi.ListQuery{{Type: "DuplicateRule"}, {Type: "MatchingRules"}})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range list {
		names = append(names, p.Type+":"+p.FullName)
	}
	if got := strings.Join(names, " "); got != "DuplicateRule:Account.Filtered DuplicateRule:Account.Site DuplicateRule:Account.Standard_Account_Duplicate_Rule DuplicateRule:Contact.Standard_Contact_Duplicate_Rule DuplicateRule:Lead.Standard_Lead_Duplicate_Rule MatchingRules:Account MatchingRules:Contact MatchingRules:Lead" {
		t.Fatal(got)
	}

	a, _ := f.retrieve(member("DuplicateRule", "*"), member("MatchingRule", "Account.Site_Match"), member("MatchingRules", "Lead"))
	if got := string(a.Files["duplicateRules/Account.Site.duplicateRule"]); got != customDuplicate {
		var keys []string
		for k := range a.Files {
			keys = append(keys, k)
		}
		t.Fatal(got, keys)
	}
	standard := string(a.Files["duplicateRules/Contact.Standard_Contact_Duplicate_Rule.duplicateRule"])
	for _, want := range []string{"<actionOnInsert>Allow</actionOnInsert>", "<alertText>Use one of these records?</alertText>", "<matchingRule>Standard_Lead_Match_Rule</matchingRule>", "<inputField>Account.Name</inputField>", "<outputField>Company</outputField>", "<operationsOnInsert>Alert</operationsOnInsert>", "<securityOption>EnforceSharingRules</securityOption>", "<isActive>true</isActive>"} {
		if !strings.Contains(standard, want) {
			t.Fatalf("missing %s in %s", want, standard)
		}
	}
	accounts := string(a.Files["matchingRules/Account.matchingRule"])
	if !strings.Contains(accounts, "<fullName>Site_Match</fullName>") || !strings.Contains(accounts, "<fullName>Standard_Account_Match_Rule</fullName>") || strings.Count(accounts, "<ruleStatus>Active</ruleStatus>") != 2 {
		t.Fatal(accounts)
	}
	if leads := string(a.Files["matchingRules/Lead.matchingRule"]); !strings.Contains(leads, "<fullName>Standard_Lead_Match_Rule</fullName>") || !strings.Contains(leads, "<fieldName>Company</fieldName>") {
		t.Fatal(leads)
	}

	// A mapping must name fields of the rule's object.
	mapped := strings.Replace(customDuplicate, "</duplicateRuleMatchRules>", "<objectMapping><inputObject>Account</inputObject><mappingFields><inputField>Nope__c</inputField><outputField>Phone</outputField></mappingFields><outputObject>Account</outputObject></objectMapping></duplicateRuleMatchRules>", 1)
	if got := f.files(map[string]string{"package.xml": ruleManifest(), "duplicateRules/Account.Site.duplicateRule": mapped}); got.Success || !strings.Contains(strings.Join(ruleProblems(got), " "), "objectMapping: no field named Nope__c on Account") {
		t.Fatal(ruleProblems(got))
	}
	// One deployed rule can be deleted from its object's file, under either type name.
	two := strings.Replace(customMatching, "</MatchingRules>", `<matchingRules><fullName>Other</fullName><label>Other</label><matchingRuleItems><fieldName>Name</fieldName><matchingMethod>Exact</matchingMethod></matchingRuleItems><ruleStatus>Inactive</ruleStatus></matchingRules></MatchingRules>`, 1)
	if r = f.files(map[string]string{"package.xml": ruleManifest(), "matchingRules/Account.matchingRule": two}); !r.Success {
		t.Fatal(ruleProblems(r))
	}
	destroy := func(kind, member string) mdapi.DeployResult {
		return f.files(map[string]string{"package.xml": string(mdapi.Package{Version: "65.0"}.Marshal()),
			"destructiveChanges.xml": string(mdapi.Package{Version: "65.0", Types: []mdapi.PackageType{{Name: kind, Members: []string{member}}}}.Marshal())})
	}
	if r = destroy("MatchingRules", "Account.Other"); !r.Success || len(ruleProblems(r)) != 0 {
		t.Fatal(ruleProblems(r))
	}
	if r = destroy("MatchingRule", "Account.Other"); len(ruleProblems(r)) != 1 || !strings.Contains(ruleProblems(r)[0], "No MatchingRule named: Account.Other found") {
		t.Fatal(ruleProblems(r))
	}
	a, _ = f.retrieve(member("MatchingRule", "Account.Site_Match"))
	if accounts = string(a.Files["matchingRules/Account.matchingRule"]); strings.Contains(accounts, "<fullName>Other</fullName>") || !strings.Contains(accounts, "<fullName>Site_Match</fullName>") {
		t.Fatal(accounts)
	}

	// A standard matching rule deployed inactive keeps its criteria and its
	// place in the file; only its status changes. The object's other rule,
	// which the deployed file leaves out, stays as it is.
	off := `<MatchingRules><matchingRules><fullName>Standard_Account_Match_Rule</fullName><label>x</label><matchingRuleItems><fieldName>Name</fieldName><matchingMethod>Exact</matchingMethod></matchingRuleItems><ruleStatus>Inactive</ruleStatus></matchingRules></MatchingRules>`
	if r = f.files(map[string]string{"package.xml": ruleManifest(), "matchingRules/Account.matchingRule": off}); !r.Success {
		t.Fatal(ruleProblems(r))
	}
	a, _ = f.retrieve(member("MatchingRules", "Account"))
	accounts = string(a.Files["matchingRules/Account.matchingRule"])
	if strings.Count(accounts, "<fullName>") != 2 || !strings.Contains(accounts, "<fullName>Site_Match</fullName>") ||
		strings.Count(accounts, "<ruleStatus>Active</ruleStatus>") != 1 || strings.Count(accounts, "<ruleStatus>Inactive</ruleStatus>") != 1 || !strings.Contains(accounts, "<fieldName>BillingStreet</fieldName>") {
		t.Fatal(accounts)
	}
}
