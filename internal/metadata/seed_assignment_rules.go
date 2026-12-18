package metadata

import "salescompel/internal/fieldtype"

// AssignmentRuleObject is the read-only setup object over
// sc_setup.assignment_rules (Plan 76, D76-18).
const AssignmentRuleObject = "AssignmentRule"

// assignmentRuleObject lists the rule's name, state and object. Rules are
// metadata: they change only through deploy and Setup, never through the
// record APIs. Migration 0035 inserts the same catalog rows for existing
// tenants.
func assignmentRuleObject() Object {
	name := setupField("Name", "Name", "name", fieldtype.Text, 120, false, false)
	name.NameField = true
	return Object{Name: AssignmentRuleObject, Label: "Assignment Rule", PluralLabel: "Assignment Rules", Table: "assignment_rules", Prefix: "01Q", Fields: []Field{
		{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}}, name,
		setupField("Active", "Active", "active", fieldtype.Checkbox, 0, false, false),
		setupField("SobjectType", "SObject Type Name", "sobject_type", fieldtype.Text, 255, false, false),
	}}
}
