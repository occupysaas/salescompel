package dryrun

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadeploy"
	"salescompel/internal/openapi"
)

func node(t *testing.T, xml string) *mdapi.Node {
	t.Helper()
	n, err := mdapi.ParseTree("x", []byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func stored(t *testing.T, kind, name, xml string) metadeploy.Checked {
	t.Helper()
	return metadeploy.Checked{Component: mdapi.Component{Type: kind, FullName: name, FileName: "f/" + name, Node: node(t, xml)}, Outcome: metadeploy.OutcomeStored}
}

func TestRuleRows(t *testing.T) {
	tests := []struct {
		name    string
		c       func(t *testing.T) metadeploy.Checked
		data    bool
		class   Class
		sev     Severity
		code    string
		applied bool
	}{
		{name: "apex class", c: s("ApexClass", "A", "<ApexClass/>"), class: Unsupported, sev: Blocker, code: "apex-not-run"},
		{name: "apex trigger", c: s("ApexTrigger", "A", "<ApexTrigger><status>Active</status></ApexTrigger>"), class: Unsupported, sev: Blocker, code: "apex-not-run"},
		{name: "lwc", c: s("LightningComponentBundle", "a", "<LightningComponentBundle/>"), class: Unsupported, sev: Blocker, code: "custom-ui-not-run"},
		{name: "aura", c: s("AuraDefinitionBundle", "a", "<AuraDefinitionBundle/>"), class: Unsupported, sev: Blocker, code: "custom-ui-not-run"},
		{name: "flexipage custom", c: s("FlexiPage", "P", "<FlexiPage><flexiPageRegions><componentInstances><componentName>c:thing</componentName></componentInstances></flexiPageRegions></FlexiPage>"), class: Unsupported, sev: Blocker, code: "custom-ui-not-run"},
		{name: "flexipage standard", c: s("FlexiPage", "P", "<FlexiPage><flexiPageRegions><componentInstances><componentName>flexipage:richText</componentName></componentInstances></flexiPageRegions></FlexiPage>"), class: StoredNotEnforced, sev: Warning, code: "config-stored"},
		{name: "flow active", c: s("Flow", "F", "<Flow><status>Active</status></Flow>"), class: StoredNotEnforced, sev: Blocker, code: "flow-inactive"},
		{name: "flow draft", c: s("Flow", "F", "<Flow><status>Draft</status></Flow>"), class: StoredNotEnforced, sev: Warning, code: "flow-stored"},
		{name: "workflow active", c: s("WorkflowRule", "W", "<WorkflowRule><rules><active>false</active></rules><rules><active>true</active></rules></WorkflowRule>"), class: StoredNotEnforced, sev: Blocker, code: "automation-inactive"},
		{name: "workflow none active", c: s("WorkflowRule", "W", "<WorkflowRule><rules><active>false</active></rules></WorkflowRule>"), class: StoredNotEnforced, sev: Warning, code: "automation-stored"},
		{name: "approval active", c: s("ApprovalProcess", "A", "<ApprovalProcess><active>true</active></ApprovalProcess>"), class: StoredNotEnforced, sev: Blocker, code: "automation-inactive"},
		{name: "assignment rules none active", c: s("AssignmentRules", "Lead", "<AssignmentRules><assignmentRule><active>false</active></assignmentRule></AssignmentRules>"), class: StoredNotEnforced, sev: Warning, code: "automation-stored"},
		{name: "validation rule active", c: s("ValidationRule", "Account.R", "<validationRules><active>true</active></validationRules>"), class: Unsupported, sev: Blocker, code: "validation-rule-unsupported"},
		{name: "validation rule off", c: s("ValidationRule", "Account.R", "<validationRules><active>false</active></validationRules>"), class: Supported, sev: Info, code: "config-stored"},
		{name: "formula field", c: s("CustomField", "Account.F__c", "<fields><type>Text</type><formula>1</formula></fields>"), class: StoredNotEnforced, sev: Blocker, code: "formula-not-live"},
		{name: "summary field", c: s("CustomField", "Account.S__c", "<fields><type>Summary</type></fields>"), class: StoredNotEnforced, sev: Blocker, code: "rollup-not-live"},
		{name: "location field", c: s("CustomField", "Account.L__c", "<fields><type>Location</type></fields>"), class: StoredNotEnforced, sev: Blocker, code: "field-type-stored"},
		{name: "sharing rules", c: s("SharingRules", "Account", "<SharingRules/>"), class: StoredNotEnforced, sev: Blocker, code: "security-not-enforced"},
		{name: "role", c: s("Role", "CEO", "<Role/>"), class: StoredNotEnforced, sev: Blocker, code: "security-not-enforced"},
		{name: "profile login hours", c: s("Profile", "Admin", "<Profile><loginHours><mondayStart>1</mondayStart></loginHours></Profile>"), class: StoredNotEnforced, sev: Blocker, code: "login-restriction-not-enforced"},
		{name: "profile tab settings", c: s("Profile", "Admin", "<Profile><tabSettings><tab>x</tab></tabSettings></Profile>"), class: StoredNotEnforced, sev: Warning, code: "permission-stored"},
		{name: "permission set", c: s("PermissionSet", "P", "<PermissionSet><tabSettings/></PermissionSet>"), class: StoredNotEnforced, sev: Warning, code: "permission-stored"},
		{name: "duplicate rule active", c: s("DuplicateRule", "D", "<DuplicateRule><isActive>true</isActive></DuplicateRule>"), class: StoredNotEnforced, sev: Blocker, code: "duplicate-rule-inactive"},
		{name: "matching rules active", c: s("MatchingRules", "Account", "<MatchingRules><matchingRules><fullName>M</fullName><ruleStatus>Active</ruleStatus></matchingRules></MatchingRules>"), class: StoredNotEnforced, sev: Blocker, code: "duplicate-rule-inactive"},
		{name: "matching rules activating", c: s("MatchingRules", "Account", "<MatchingRules><matchingRules><fullName>M</fullName><ruleStatus>Activating</ruleStatus></matchingRules></MatchingRules>"), class: StoredNotEnforced, sev: Blocker, code: "duplicate-rule-inactive"},
		{name: "matching rules deactivating", c: s("MatchingRules", "Account", "<MatchingRules><matchingRules><fullName>M</fullName><ruleStatus>Deactivating</ruleStatus></matchingRules></MatchingRules>"), class: StoredNotEnforced, sev: Blocker, code: "duplicate-rule-inactive"},
		{name: "matching rules inactive", c: s("MatchingRules", "Account", "<MatchingRules><matchingRules><fullName>M</fullName><ruleStatus>Inactive</ruleStatus></matchingRules></MatchingRules>"), class: StoredNotEnforced, sev: Warning, code: "config-stored"},
		{name: "workflow one active rule", c: s("Workflow", "Account", "<Workflow><alerts><fullName>A</fullName></alerts><rules><fullName>On</fullName><active>true</active></rules><rules><fullName>Off</fullName><active>false</active></rules></Workflow>"), class: StoredNotEnforced, sev: Blocker, code: "automation-inactive"},
		{name: "workflow no active rule", c: s("Workflow", "Account", "<Workflow><fieldUpdates><fullName>F</fullName></fieldUpdates><rules><fullName>Off</fullName><active>false</active></rules></Workflow>"), class: StoredNotEnforced, sev: Warning, code: "automation-stored"},
		{name: "security settings", c: s("SecuritySettings", "Security", "<SecuritySettings/>"), class: StoredNotEnforced, sev: Blocker, code: "login-restriction-not-enforced"},
		{name: "profile session setting", c: s("ProfileSessionSetting", "S", "<ProfileSessionSetting/>"), class: StoredNotEnforced, sev: Blocker, code: "login-restriction-not-enforced"},
		{name: "knowledge object", c: s("CustomObject", "Article__kav", "<CustomObject/>"), class: Unsupported, sev: Blocker, code: "object-kind-unsupported"},
		{name: "data cloud object", c: s("CustomObject", "Thing__dlm", "<CustomObject/>"), class: Unsupported, sev: Blocker, code: "object-kind-unsupported"},
		{name: "custom metadata type", c: s("CustomObject", "Thing__mdt", "<CustomObject/>"), class: Unsupported, sev: Blocker, code: "object-kind-unsupported"},
		{name: "event object", c: s("CustomObject", "Thing__e", "<CustomObject/>"), class: Unsupported, sev: Blocker, code: "object-kind-unsupported"},
		{name: "custom setting", c: s("CustomObject", "Setting__c", "<CustomObject><customSettingsType>List</customSettingsType></CustomObject>"), class: Unsupported, sev: Blocker, code: "object-kind-unsupported"},
		{name: "case without data", c: s("CustomObject", "Case", "<CustomObject/>"), class: StoredNotEnforced, sev: Warning, code: "object-absent"},
		{name: "case with data", c: s("CustomObject", "Case", "<CustomObject/>"), data: true, class: StoredNotEnforced, sev: Warning, code: "object-absent"},
		{name: "list view", c: s("ListView", "Account.V", "<listViews/>"), class: StoredNotEnforced, sev: Warning, code: "presentation-stored"},
		{name: "layout", c: s("Layout", "Account-L", "<Layout/>"), class: StoredNotEnforced, sev: Warning, code: "presentation-stored"},
		{name: "static resource", c: s("StaticResource", "S", "<StaticResource/>"), class: StoredNotEnforced, sev: Warning, code: "asset-stored"},
		{name: "standard value set", c: s("StandardValueSet", "Industry", "<StandardValueSet/>"), class: StoredNotEnforced, sev: Warning, code: "config-stored"},
		{name: "remote site", c: s("RemoteSiteSetting", "R", "<RemoteSiteSetting/>"), class: StoredNotEnforced, sev: Warning, code: "config-stored"},
		{name: "credential without facts", c: s("NamedCredential", "N", "<NamedCredential/>"), class: Unsupported, sev: Blocker, code: "credential-part-unsupported"},
		{name: "external service without facts", c: s("ExternalServiceRegistration", "E", "<ExternalServiceRegistration/>"), class: Unsupported, sev: Blocker, code: "external-service-blocked"},
		{name: "account settings", c: s("AccountSettings", "Account", "<AccountSettings/>"), class: StoredNotEnforced, sev: Warning, code: "settings-stored"},
		{name: "unlisted settings", c: s("FooSettings", "Foo", "<FooSettings/>"), class: StoredNotEnforced, sev: Warning, code: "settings-stored"},
		{name: "unknown type", c: s("FooBar", "X", "<FooBar/>"), class: StoredNotEnforced, sev: Blocker, code: "type-not-reviewed"},
		{name: "applied", c: func(t *testing.T) metadeploy.Checked {
			c := stored(t, "CustomField", "Account.Plain__c", "<fields><type>Text</type></fields>")
			c.Outcome = metadeploy.OutcomeApplied
			return c
		}, class: Supported, sev: Info, code: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := tc.c(t)
			v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c}}, nil, "", func(string) bool { return tc.data })
			if len(v.Items) == 0 {
				t.Fatal("no items")
			}
			it := v.Items[0]
			if it.Classification != tc.class || it.Severity != tc.sev || it.Code != tc.code || it.Area != "metadata" || it.Type != c.Component.Type || it.Name != c.Component.FullName || it.Message == "" {
				t.Fatalf("item = %+v", it)
			}
		})
	}
}

func s(kind, name, xml string) func(*testing.T) metadeploy.Checked {
	return func(t *testing.T) metadeploy.Checked { return stored(t, kind, name, xml) }
}

func TestProfileStoredElements(t *testing.T) {
	c := stored(t, "Profile", "Admin", "<Profile/>")
	c.StoredElements = []string{"loginHours", "tabSettings"}
	v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c}}, nil, "", nil)
	if len(v.Items) != 2 || v.Items[0].Code != "login-restriction-not-enforced" || v.Items[1].Code != "permission-stored" {
		t.Fatalf("items = %+v", v.Items)
	}
	c.StoredElements = []string{"tabSettings"}
	v = ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c}}, nil, "", nil)
	if len(v.Items) != 1 || v.Items[0].Code != "permission-stored" {
		t.Fatalf("items = %+v", v.Items)
	}
}

func TestKnownTypesCovered(t *testing.T) {
	root := filepath.Join("..", "..", "compat", "fixtures", "plan-44", "types")
	for _, kind := range KnownTypes {
		t.Run(kind, func(t *testing.T) {
			if !slices.ContainsFunc(rules, func(r rule) bool { return r.Type == kind }) {
				t.Fatal("no rule")
			}
			dir := filepath.Join(root, kind)
			raw, err := os.ReadFile(filepath.Join(dir, "expected.json"))
			if err != nil {
				t.Fatalf("no fixture: %v", err)
			}
			var want struct {
				Code     string   `json:"code"`
				Severity Severity `json:"severity"`
				Via      string   `json:"via"`
			}
			if err := json.Unmarshal(raw, &want); err != nil {
				t.Fatal(err)
			}
			rest, code, err := SplitCode(zipDir(t, filepath.Join(dir, "metadata")))
			if err != nil {
				t.Fatal(err)
			}
			a, err := mdapi.ReadZip(rest, mdapi.DefaultLimits)
			if err != nil {
				t.Fatal(err)
			}
			comps, failures, invalid := metadeploy.Components(a)
			if len(failures) > 0 || invalid != "" {
				t.Fatalf("split messages: %+v %s", failures, invalid)
			}
			var checked []metadeploy.Checked
			for _, c := range comps {
				checked = append(checked, metadeploy.Checked{Component: c, Outcome: metadeploy.OutcomeStored})
			}
			v := ClassifyMetadata(metadeploy.CheckResult{Components: checked, Files: a.Files}, code, "", func(string) bool { return false })
			item := kind
			if want.Via != "" {
				item = want.Via
			}
			for _, it := range v.Items {
				if it.Type == item {
					if it.Code != want.Code || it.Severity != want.Severity {
						t.Fatalf("%+v, want %s %s", it, want.Code, want.Severity)
					}
					return
				}
			}
			t.Fatalf("no item of type %s in %+v", kind, v.Items)
		})
	}
}

func zipDir(t *testing.T, dir string) []byte {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		files[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return zipOf(t, files)
}

func TestEveryCodeHasMessageAndDoc(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "migration", "dry-run-codes.md"))
	if err != nil {
		t.Fatal(err)
	}
	for code, msg := range Codes {
		if msg == "" {
			t.Errorf("%s has no message", code)
		}
		if !strings.Contains(string(doc), "\n## "+code+"\n") {
			t.Errorf("%s has no heading in the doc", code)
		}
	}
}

// Plan 82 (D82-13): territory metadata the deploy applies is supported; a
// rule declared active that is stored inactive is reported.
func TestTerritoryMetadataClassified(t *testing.T) {
	applied := func(kind, name string, ms ...mdapi.DeployMessage) metadeploy.Checked {
		return metadeploy.Checked{Component: mdapi.Component{Type: kind, FullName: name, FileName: "territory2Models/" + name}, Outcome: metadeploy.OutcomeApplied, Messages: ms}
	}
	v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{
		applied("Territory2Model", "FY27"), applied("Territory2", "FY27.West"), applied("Territory2Rule", "FY27.Good"),
		applied("Territory2Rule", "FY27.Bad", mdapi.DeployMessage{Success: true, ProblemType: "Warning", Problem: "The rule was stored inactive: rule Bad: field \"X__c\" can't be used in a territory assignment rule."}),
	}}, nil, "", nil)
	if len(v.Items) != 4 {
		t.Fatalf("%+v", v.Items)
	}
	for _, it := range v.Items[:3] {
		if it.Classification != Supported || it.Code != "" {
			t.Fatalf("%+v", it)
		}
	}
	if it := v.Items[3]; it.Classification != StoredNotEnforced || it.Severity != Warning || it.Code != "territory-rule-inactive" || it.Message != Codes[it.Code] {
		t.Fatalf("%+v", it)
	}
}

// serviceMarker is a value in the dry run's documents; no item may quote it.
const serviceMarker = "VALUE-MARKER-105-dry"

// serviceChecked is a registration file holding schema, with the operations
// named listed active, as Check reports it with outcome.
func serviceChecked(t *testing.T, name, schema string, outcome metadeploy.Outcome, active ...string) metadeploy.Checked {
	t.Helper()
	var b strings.Builder
	if err := xml.EscapeText(&b, []byte(schema)); err != nil {
		t.Fatal(err)
	}
	var ops string
	for _, op := range active {
		ops += "<operations><active>true</active><name>" + op + "</name></operations>"
	}
	n := node(t, "<ExternalServiceRegistration><label>"+name+"</label><namedCredential>Api</namedCredential><schema>"+b.String()+"</schema>"+ops+"</ExternalServiceRegistration>")
	return metadeploy.Checked{Component: mdapi.Component{Type: "ExternalServiceRegistration", FullName: name,
		FileName: "externalServiceRegistrations/" + name + ".externalServiceRegistration", Node: n}, Outcome: outcome}
}

// TestExternalServiceDryRun (D105-05): a 2.0 registration that converts is
// one Supported Info item with its source version and its count of active
// operations; a blocked one is one Unsupported Blocker item per blocker,
// "<code> at <pointer>"; a registration the deploy refuses for another
// reason keeps the deploy's message; no item quotes a value.
func TestExternalServiceDryRun(t *testing.T) {
	t.Parallel()
	v2 := `{"swagger":"2.0","info":{"title":"` + serviceMarker + `","version":"1"},"basePath":"/v1","produces":["application/json"],"paths":{` +
		`"/pets":{"get":{"operationId":"listPets","responses":{"200":{"description":"ok","schema":{"type":"object","properties":{"name":{"type":"string"}}}}}}},` +
		`"/owners":{"get":{"operationId":"listOwners","responses":{"200":{"description":"ok","schema":{"type":"object","properties":{"city":{"type":"string"}}}}}}}}}`
	blocked := `{"openapi":"3.0.3","info":{"title":"t","version":"1"},"paths":{"/pets":{"get":{"operationId":"listPets","parameters":[` +
		`{"name":"session","in":"cookie","schema":{"type":"string","example":"` + serviceMarker + `"}}],` +
		`"responses":{"200":{"description":"ok","content":{"application/json":{"schema":{"$ref":"#/components/schemas/Pet"}}}}}}}},` +
		`"components":{"schemas":{"Pet":{"type":"object","example":"` + serviceMarker + `","not":{"type":"string"},"properties":{"name":{"type":"string"}}}}}}`
	res, err := openapi.Convert([]byte(blocked), openapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	var codes []string
	for _, b := range res.Blockers {
		if b.Pointer == "" {
			t.Fatalf("blocker %s without a pointer", b.Code)
		}
		want = append(want, string(b.Code)+" at "+b.Pointer)
		codes = append(codes, string(b.Code))
	}
	if !slices.Contains(codes, "not") || !slices.Contains(codes, "cookie-parameter") {
		t.Fatalf("the blocked document gives the codes %v", codes)
	}
	refused := serviceChecked(t, "Refused", v2, metadeploy.OutcomeFailed)
	refused.Messages = []mdapi.DeployMessage{{FullName: "Refused", ComponentType: "ExternalServiceRegistration", ProblemType: "Error",
		Problem: "In field: namedCredential - no NamedCredential named Api found"}}
	v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{
		serviceChecked(t, "Pets2", v2, metadeploy.OutcomeApplied, "listPets"),
		serviceChecked(t, "Blocked", blocked, metadeploy.OutcomeFailed, "listPets"),
		refused,
	}}, nil, "", nil)

	var converted, refusedItems []Item
	var got []string
	for _, it := range v.Items {
		if strings.Contains(it.Message, serviceMarker) {
			t.Errorf("%s quotes a value: %s", it.Name, it.Message)
		}
		switch it.Name {
		case "Pets2":
			converted = append(converted, it)
		case "Blocked":
			if it.Classification != Unsupported || it.Severity != Blocker || it.Code != "external-service-blocked" || it.Type != "ExternalServiceRegistration" {
				t.Errorf("blocked item %+v", it)
			}
			got = append(got, it.Message)
		case "Refused":
			refusedItems = append(refusedItems, it)
		}
	}
	if len(converted) != 1 || converted[0].Classification != Supported || converted[0].Severity != Info || converted[0].Code != "external-service-converted" ||
		!strings.Contains(converted[0].Message, "Source version 2.0, 1 active operation.") {
		t.Errorf("converted %+v", converted)
	}
	if !slices.Equal(got, want) {
		t.Errorf("blocked messages %q, want %q", got, want)
	}
	if len(refusedItems) != 1 || refusedItems[0].Code != "metadata-refused" {
		t.Errorf("refused %+v", refusedItems)
	}
}
