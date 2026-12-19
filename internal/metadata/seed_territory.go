package metadata

import (
	"strings"

	"salescompel/internal/fieldtype"
)

// Plan 82 territory catalog: the Enterprise Territory Management setup
// objects (docs/compat/plan-82-territories.md, D82-01). Migration 0037
// repeats these definitions for existing tenants; TestCatalogSeedParity keeps
// them in step.

// Territory model states the candidate stores (D82-03). Salesforce's
// in-between states (Activating, Archiving, …) never occur: a state change
// finishes in its transaction.
const (
	TerritoryPlanning = "Planning"
	TerritoryActive   = "Active"
	TerritoryArchived = "Archived"
)

// Association causes of ObjectTerritory2Association.
const (
	TerritoryManual = "Territory2Manual"
	TerritoryByRule = "Territory2AssignmentRule"
)

var (
	territoryStates = []string{TerritoryPlanning, TerritoryActive, TerritoryArchived}
	// TerritoryRuleOperations are the rule item operations of the Metadata
	// API's FilterOperation that a territory rule can use. "within" is a
	// distance criterion and is not supported (G82-06).
	TerritoryRuleOperations = []string{"equals", "notEqual", "lessThan", "greaterThan", "lessOrEqual", "greaterOrEqual", "contains", "notContain", "startsWith", "includes", "excludes"}
	territoryObjects        = map[string]bool{"territory2model": true, "territory2type": true, "territory2": true, "userterritory2association": true,
		"objectterritory2association": true, "objectterritory2assignmentrule": true, "objectterritory2assignmentruleitem": true, "ruleterritory2association": true}
)

// IsTerritoryObject reports whether name is one of the territory setup
// objects.
func IsTerritoryObject(name string) bool { return territoryObjects[strings.ToLower(name)] }

// territorySetupObjects returns the Plan 82 setup objects. Their completion
// and Standard/Schema/Queryable flags are applied by SetupObjects.
func territorySetupObjects() []Object {
	id := Field{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}}
	name := func(field, label, column string, length int) Field {
		f := setupField(field, label, column, fieldtype.Text, length, false, true)
		f.NameField = true
		return f
	}
	integer := func(field, label, column string) Field {
		f := setupField(field, label, column, fieldtype.Number, 0, false, true)
		f.Type, f.Digits = "int", 9
		return f
	}
	developerName := setupField("DeveloperName", "Developer Name", "developer_name", fieldtype.Text, 80, false, true)
	readOnlyTime := func(field, label, column string) Field {
		return setupField(field, label, column, fieldtype.DateTime, 0, true, false)
	}
	childAccess := func(field, label, column string) Field {
		f := setupPicklist(field, label, column, childAccessLevels, true)
		f.DefaultValue = "None"
		return f
	}
	state := setupPicklist("State", "State", "state", territoryStates, true)
	state.Createable, state.DefaultValue = false, TerritoryPlanning
	model := []Field{id, name("Name", "Label", "name", 80), developerName,
		setupField("Description", "Description", "description", fieldtype.Text, 255, true, true),
		state,
		readOnlyTime("ActivatedDate", "Activated Date", "activated_date"),
		readOnlyTime("DeactivatedDate", "Deactivated Date", "deactivated_date"),
		readOnlyTime("LastRunRulesEndDate", "Last Rules Run", "last_run_rules_end_date"),
	}
	kind := []Field{id, name("MasterLabel", "Label", "master_label", 80), developerName,
		setupField("Description", "Description", "description", fieldtype.Text, 255, true, true),
		integer("Priority", "Priority", "priority"),
	}
	accountAccess := setupPicklist("AccountAccessLevel", "Account Access", "account_access_level", accessLevels, true)
	accountAccess.DefaultValue = "Read"
	territory := []Field{id, name("Name", "Label", "name", 80), developerName,
		setupField("Description", "Description", "description", fieldtype.Text, 1000, true, true),
		setupLookup("Territory2ModelId", "Territory Model ID", "territory2_model_id", "Territory2Model", "Territory2Model", "Territory2s", "Cascade", false, true, false),
		setupLookup("Territory2TypeId", "Territory Type ID", "territory2_type_id", "Territory2Type", "Territory2Type", "Territory2s", "Restrict", false, true, true),
		setupLookup("ParentTerritory2Id", "Parent Territory ID", "parent_territory2_id", "Territory2", "ParentTerritory2", "ChildTerritories", "Restrict", true, true, true),
		accountAccess,
		childAccess("OpportunityAccessLevel", "Opportunity Access", "opportunity_access_level"),
		childAccess("CaseAccessLevel", "Case Access", "case_access_level"),
		childAccess("ContactAccessLevel", "Contact Access", "contact_access_level"),
		setupLookup("ForecastUserId", "Forecast Manager ID", "forecast_user_id", "User", "ForecastUser", "ForecastTerritories", "Restrict", true, false, true),
	}
	userAssociation := []Field{id,
		setupLookup("UserId", "User ID", "user_id", "User", "User", "UserTerritory2Associations", "Cascade", false, true, false),
		setupLookup("Territory2Id", "Territory ID", "territory2_id", "Territory2", "Territory2", "UserTerritory2Associations", "Cascade", false, true, false),
		setupField("RoleInTerritory2", "Role in Territory", "role_in_territory2", fieldtype.Text, 255, true, true),
		setupField("IsActive", "Active", "is_active", fieldtype.Checkbox, 0, false, false),
	}
	userAssociation[4].DefaultValue = true // as the column does
	// Accounts only (D82-06); Salesforce's ObjectId also names leads.
	objectID := setupLookup("ObjectId", "Object ID", "object_id", "Account", "Object", "ObjectTerritory2Associations", "Cascade", false, true, false)
	cause := setupPicklist("AssociationCause", "Method", "association_cause", []string{TerritoryManual, TerritoryByRule}, false)
	cause.Createable, cause.DefaultValue = true, TerritoryManual
	objectAssociation := []Field{id, objectID,
		setupLookup("Territory2Id", "Territory ID", "territory2_id", "Territory2", "Territory2", "ObjectTerritory2Associations", "Cascade", false, true, false),
		cause,
		setupField("SobjectType", "Object Type", "sobject_type", fieldtype.Text, 40, true, false),
	}
	objectType := setupField("ObjectType", "Object", "object_type", fieldtype.Text, 40, false, false)
	objectType.Createable, objectType.DefaultValue = true, "Account"
	rule := []Field{id, name("MasterLabel", "Label", "master_label", 80), developerName,
		setupLookup("Territory2ModelId", "Territory Model ID", "territory2_model_id", "Territory2Model", "Territory2Model", "ObjectTerritory2AssignmentRules", "Cascade", false, true, false),
		objectType,
		setupField("IsActive", "Active", "is_active", fieldtype.Checkbox, 0, false, true),
		setupField("BooleanFilter", "Filter Logic", "boolean_filter", fieldtype.Text, 255, true, true),
	}
	ruleItem := []Field{id,
		setupLookup("RuleId", "Rule ID", "rule_id", "ObjectTerritory2AssignmentRule", "Rule", "ObjectTerritory2AssignmentRuleItems", "Cascade", false, true, false),
		setupField("Field", "Field", "field", fieldtype.Text, 255, false, true),
		setupPicklist("Operation", "Operator", "operation", TerritoryRuleOperations, true),
		setupField("Value", "Value", "value", fieldtype.Text, 255, true, true),
		integer("SortOrder", "Sort Order", "sort_order"),
	}
	ruleAssociation := []Field{id,
		setupLookup("RuleId", "Rule ID", "rule_id", "ObjectTerritory2AssignmentRule", "Rule", "RuleTerritory2Associations", "Cascade", false, true, false),
		setupLookup("Territory2Id", "Territory ID", "territory2_id", "Territory2", "Territory2", "RuleTerritory2Associations", "Cascade", false, true, false),
		setupField("IsInherited", "Inherited", "is_inherited", fieldtype.Checkbox, 0, false, true),
	}
	all := func(name, label, plural, table, prefix string, fields []Field, update bool) Object {
		return Object{Name: name, Label: label, PluralLabel: plural, Table: table, Prefix: prefix, Fields: fields, Createable: true, Updateable: update, Deletable: true}
	}
	return []Object{
		all("Territory2Model", "Territory Model", "Territory Models", "territory2_models", "0MA", model, true),
		all("Territory2Type", "Territory Type", "Territory Types", "territory2_types", "0M5", kind, true),
		all("Territory2", "Territory", "Territories", "territory2", "0MI", territory, true),
		all("UserTerritory2Association", "User Territory Association", "User Territory Associations", "user_territory2_associations", "0R0", userAssociation, true),
		all("ObjectTerritory2Association", "Object Territory Association", "Object Territory Associations", "object_territory2_associations", "0R1", objectAssociation, false),
		all("ObjectTerritory2AssignmentRule", "Territory Assignment Rule", "Territory Assignment Rules", "object_territory2_assignment_rules", "0OH", rule, true),
		all("ObjectTerritory2AssignmentRuleItem", "Territory Assignment Rule Item", "Territory Assignment Rule Items", "object_territory2_assignment_rule_items", "0OL", ruleItem, true),
		all("RuleTerritory2Association", "Rule Territory Association", "Rule Territory Associations", "rule_territory2_associations", "0OK", ruleAssociation, true),
	}
}
