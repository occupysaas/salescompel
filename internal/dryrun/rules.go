package dryrun

import (
	"slices"
	"strings"

	"salescompel/internal/mdapi"
)

// rule is one row of the metadata table. Rows for one type are tried in
// order and the first match wins. A nil When always matches. An empty
// Severity is decided by whether the input has data for the component.
type rule struct {
	Type     string
	When     func(name string, n *mdapi.Node) bool
	Class    Class
	Severity Severity
	Code     string
}

func has(n *mdapi.Node, names ...string) bool {
	if n == nil {
		return false
	}
	for _, c := range n.Children {
		if slices.Contains(names, c.Name) {
			return true
		}
	}
	return false
}

func valueIs(want string, field string) func(string, *mdapi.Node) bool {
	return func(_ string, n *mdapi.Node) bool { return n != nil && n.Value(field) == want }
}

// anyActive reports whether n or any descendant has active or isActive set
// to true.
func anyActive(n *mdapi.Node) bool {
	if n == nil {
		return false
	}
	for _, c := range n.Children {
		if (c.Name == "active" || c.Name == "isActive") && c.Text == "true" {
			return true
		}
		if anyActive(c) {
			return true
		}
	}
	return false
}

func activeEntry(_ string, n *mdapi.Node) bool { return anyActive(n) }

// anyRuleStatusActive reports whether n or a descendant has ruleStatus Active
// (matching rules).
func anyRuleStatusActive(n *mdapi.Node) bool {
	if n == nil {
		return false
	}
	for _, c := range n.Children {
		if (c.Name == "ruleStatus" && slices.ContainsFunc([]string{"Active", "Activating", "Deactivating"}, func(v string) bool { return strings.EqualFold(c.Text, v) })) || anyRuleStatusActive(c) {
			return true
		}
	}
	return false
}

func matchingActive(_ string, n *mdapi.Node) bool { return anyActive(n) || anyRuleStatusActive(n) }

// workflowActive reports whether a Workflow file has an active rules entry.
func workflowActive(_ string, n *mdapi.Node) bool {
	if n == nil {
		return false
	}
	for _, c := range n.Children {
		if c.Name == "rules" && c.Value("active") == "true" {
			return true
		}
	}
	return false
}

var loginElements = []string{"loginIpRanges", "loginHours", "loginFlows"}

var standardComponentPrefixes = []string{"flexipage", "force", "forcechatter", "forcecommunity", "lightning", "lightningcommunity", "social", "wave", "analytics", "objectsummary", "einstein"}

// customComponent reports whether a FlexiPage places a component that is not
// one of the platform's own.
func customComponent(n *mdapi.Node) bool {
	if n == nil {
		return false
	}
	if n.Name == "componentName" {
		prefix, _, _ := strings.Cut(strings.ToLower(n.Text), ":")
		return !slices.Contains(standardComponentPrefixes, prefix) && !strings.HasPrefix(prefix, "runtime_")
	}
	return slices.ContainsFunc(n.Children, customComponent)
}

var objectKindSuffixes = []string{"__mdt", "__e", "__x", "__b", "__kav", "__dlm", "__dll", "__chn"}

func unsupportedObjectKind(name string, n *mdapi.Node) bool {
	for _, s := range objectKindSuffixes {
		if strings.HasSuffix(name, s) {
			return true
		}
	}
	return has(n, "customSettingsType")
}

func standardObject(name string, _ *mdapi.Node) bool { return !strings.HasSuffix(name, "__c") }

func fieldTypeIs(t string) func(string, *mdapi.Node) bool {
	return valueIs(t, "type")
}

func formulaField(_ string, n *mdapi.Node) bool { return n != nil && n.Value("formula") != "" }

func loginRestricted(_ string, n *mdapi.Node) bool { return has(n, loginElements...) }

func many(class Class, sev Severity, code string, types ...string) []rule {
	out := make([]rule, 0, len(types))
	for _, t := range types {
		out = append(out, rule{Type: t, Class: class, Severity: sev, Code: code})
	}
	return out
}

func activeSplit(blocker, warning string, types ...string) []rule {
	return activeSplitWhen(activeEntry, blocker, warning, types...)
}

func activeSplitWhen(when func(string, *mdapi.Node) bool, blocker, warning string, types ...string) []rule {
	var out []rule
	for _, t := range types {
		out = append(out,
			rule{Type: t, When: when, Class: StoredNotEnforced, Severity: Blocker, Code: blocker},
			rule{Type: t, Class: StoredNotEnforced, Severity: Warning, Code: warning})
	}
	return out
}

var settingsTypes = []string{"AccountSettings", "ActivitiesSettings", "CaseSettings", "ChatterSettings", "CommunitiesSettings", "ContractSettings", "EmailAdministrationSettings", "LanguageSettings", "LeadConvertSettings", "MobileSettings", "OpportunitySettings", "OrderSettings", "ProductSettings", "QuoteSettings", "SearchSettings"}

// rules is the table from the design's "Metadata items" section.
var rules = slices.Concat(
	many(Unsupported, Blocker, "apex-not-run", "ApexClass", "ApexTrigger", "ApexPage", "ApexComponent"),
	many(Unsupported, Blocker, "custom-ui-not-run", "LightningComponentBundle", "AuraDefinitionBundle"),
	[]rule{{Type: "FlexiPage", When: func(_ string, n *mdapi.Node) bool { return customComponent(n) }, Class: Unsupported, Severity: Blocker, Code: "custom-ui-not-run"}},
	many(Unsupported, Blocker, "package-not-run", "InstalledPackage"),
	[]rule{
		{Type: "Flow", When: valueIs("Active", "status"), Class: StoredNotEnforced, Severity: Blocker, Code: "flow-inactive"},
		{Type: "Flow", Class: StoredNotEnforced, Severity: Warning, Code: "flow-stored"},
		{Type: "FlowDefinition", When: activeVersionSet, Class: StoredNotEnforced, Severity: Blocker, Code: "flow-inactive"},
		{Type: "FlowDefinition", Class: StoredNotEnforced, Severity: Warning, Code: "flow-stored"},
	},
	activeSplit("automation-inactive", "automation-stored", "WorkflowRule", "ApprovalProcess", "AssignmentRules", "AutoResponseRules", "EscalationRules"),
	activeSplitWhen(workflowActive, "automation-inactive", "automation-stored", "Workflow"),
	[]rule{
		{Type: "ValidationRule", When: valueIs("true", "active"), Class: Unsupported, Severity: Blocker, Code: "validation-rule-unsupported"},
		{Type: "ValidationRule", Class: Supported, Severity: Info, Code: "config-stored"},
		{Type: "CustomField", When: formulaField, Class: StoredNotEnforced, Severity: Blocker, Code: "formula-not-live"},
		{Type: "CustomField", When: fieldTypeIs("Summary"), Class: StoredNotEnforced, Severity: Blocker, Code: "rollup-not-live"},
		{Type: "CustomField", Class: StoredNotEnforced, Severity: Blocker, Code: "field-type-stored"},
	},
	many(StoredNotEnforced, Blocker, "security-not-enforced", "SharingRules", "SharingCriteriaRule", "SharingOwnerRule", "Role", "Group", "Territory"),
	[]rule{
		{Type: "Profile", When: loginRestricted, Class: StoredNotEnforced, Severity: Blocker, Code: "login-restriction-not-enforced"},
		{Type: "Profile", Class: StoredNotEnforced, Severity: Warning, Code: "permission-stored"},
		{Type: "PermissionSet", Class: StoredNotEnforced, Severity: Warning, Code: "permission-stored"},
	},
	activeSplit("duplicate-rule-inactive", "config-stored", "DuplicateRule"),
	activeSplitWhen(matchingActive, "duplicate-rule-inactive", "config-stored", "MatchingRule", "MatchingRules"),
	many(StoredNotEnforced, Blocker, "login-restriction-not-enforced", "ProfileSessionSetting", "SecuritySettings"),
	[]rule{
		{Type: "CustomObject", When: unsupportedObjectKind, Class: Unsupported, Severity: Blocker, Code: "object-kind-unsupported"},
		{Type: "CustomObject", When: standardObject, Class: StoredNotEnforced, Severity: Warning, Code: "object-absent"},
		{Type: "CustomObject", Class: StoredNotEnforced, Severity: Blocker, Code: "type-not-reviewed"},
	},
	emailRules,
	many(StoredNotEnforced, Warning, "presentation-stored", "ListView", "CompactLayout", "WebLink", "FieldSet", "ActionOverride", "CustomTab", "CustomApplication", "Report", "Dashboard", "ReportFolder", "DashboardFolder", "CustomLabels", "Translations", "CustomObjectTranslation", "Layout", "Letterhead"),
	many(StoredNotEnforced, Warning, "asset-stored", "StaticResource", "Document", "ContentAsset"),
	many(StoredNotEnforced, Warning, "config-stored", "RemoteSiteSetting", "StandardValueSet", "GlobalValueSet", "CustomPermission", "QuickAction", "PathAssistant", "BusinessProcess", "SharingReason", "RecordType", "Queue"),
	[]rule{{Type: "FlexiPage", Class: StoredNotEnforced, Severity: Warning, Code: "config-stored"}},
	many(Unsupported, Blocker, "integration-not-run", "CustomMetadata", "ExternalDataSource", "ConnectedApp", "AuthProvider"),
	// Plan 104 (D104-11): classify reads a credential's facts first; this
	// row is only reached without them.
	many(Unsupported, Blocker, "credential-part-unsupported", "NamedCredential", "ExternalCredential"),
	// Plan 105 (D105-05): externalService (external_services.go) converts the
	// schema first; this row is only reached for a file it can't read.
	many(Unsupported, Blocker, "external-service-blocked", "ExternalServiceRegistration"),
	many(StoredNotEnforced, Warning, "settings-stored", settingsTypes...),
)

// KnownTypes is the reviewed metadata type list; anything else is type-not-reviewed.
var KnownTypes = func() []string {
	var out []string
	for _, r := range rules {
		if !slices.Contains(out, r.Type) {
			out = append(out, r.Type)
		}
	}
	slices.Sort(out)
	return out
}()

// match returns the first row for the type that fits, or the
// type-not-reviewed row for a type outside the list. Any other *Settings
// type counts as an org setting.
func match(kind, name string, n *mdapi.Node) rule {
	for _, r := range rules {
		if r.Type == kind && (r.When == nil || r.When(name, n)) {
			return r
		}
	}
	if strings.HasSuffix(kind, "Settings") && kind != "Settings" {
		return rule{Type: kind, Class: StoredNotEnforced, Severity: Warning, Code: "settings-stored"}
	}
	return rule{Type: kind, Class: StoredNotEnforced, Severity: Blocker, Code: "type-not-reviewed"}
}
