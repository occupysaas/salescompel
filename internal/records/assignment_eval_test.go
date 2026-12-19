package records

import (
	"encoding/json"
	"testing"

	"salescompel/internal/assignment"
)

func TestAssignmentFirstMatchWins(t *testing.T) {
	b := ruleFixture(t)
	a, c := testUserID("005000000000AF1"), testUserID("005000000000AF2")
	b.leadUser(a)
	b.leadUser(c)
	b.installAssignment([]assignment.Rule{leadRule("Routing",
		toUser(a, item("LeadSource", "equals", "Web")),
		toUser(c, item("Company", "equals", "Acme")))}, "Routing")
	both := b.mustAssignCreate(b.p, activeRule, newLead("Acme", "LeadSource", "Web"))
	b.wantOwner(both, a, "a lead both entries match")
	second := b.mustAssignCreate(b.p, activeRule, newLead("Acme", "LeadSource", "Other"))
	b.wantOwner(second, c, "a lead only the second entry matches")
}

func TestAssignmentNoMatchKeepsOwner(t *testing.T) {
	b := ruleFixture(t)
	a := testUserID("005000000000AW1")
	b.leadUser(a)
	b.installAssignment([]assignment.Rule{leadRule("Web", toUser(a, item("LeadSource", "equals", "Web")))}, "Web")
	id := b.mustAssignCreate(b.p, activeRule, newLead("Other", "LeadSource", "Other"))
	b.wantOwner(id, b.p.User, "a lead no entry matches")
}

func TestAssignmentOnUpdate(t *testing.T) {
	b := ruleFixture(t)
	a, c := testUserID("005000000000AO1"), testUserID("005000000000AO2")
	b.leadUser(a)
	b.leadUser(c)
	changed := assignment.Entry{AssignedTo: a, AssignedToType: "User", Formula: "ISCHANGED(Status)"}
	b.installAssignment([]assignment.Rule{leadRule("Status", changed, toUser(c))}, "Status")
	id := b.mustAssignCreate(b.p, AutoAssign{}, newLead("Update"))
	b.wantOwner(id, b.p.User, "the create without a choice")
	b.mustAssignUpdate(b.p, activeRule, id, map[string]any{"Company": "Renamed"})
	b.wantOwner(id, c, "an update that leaves Status")
	b.mustAssignUpdate(b.p, activeRule, id, map[string]any{"Status": "Contacted"})
	b.wantOwner(id, a, "an update that changes Status")
}

// Each operation and value form with one Lead that matches and one that
// does not; nil skips that half. A blank value (equals "") is compared as an
// empty string by the roll-up filter builder, so a blank field does not
// match it; the "blank" row pins that.
func TestAssignmentCriteriaOperations(t *testing.T) {
	b := ruleFixture(t)
	a := testUserID("005000000000AQ1")
	b.leadUser(a)
	employees := func(n string) map[string]any { return newLead("Staff", "NumberOfEmployees", json.Number(n)) }
	for _, tc := range []struct {
		name        string
		items       []assignment.Criterion
		filter      string
		match, miss map[string]any
	}{
		{"equals list", []assignment.Criterion{item("Lead.LeadSource", "equals", "Web,Partner")}, "",
			newLead("List", "LeadSource", "Partner"), newLead("List", "LeadSource", "Other")},
		{"notEqual", []assignment.Criterion{item("Company", "notEqual", "Acme")}, "", newLead("Globex"), newLead("ACME")},
		{"contains", []assignment.Criterion{item("Company", "contains", "corp")}, "", newLead("Big Corp Ltd"), newLead("Acme")},
		{"startsWith", []assignment.Criterion{item("lead.City", "startsWith", "San")}, "",
			newLead("City", "City", "San Jose"), newLead("City", "City", "Los Angeles")},
		{"greaterThan", []assignment.Criterion{item("NumberOfEmployees", "greaterThan", "10")}, "", employees("11"), employees("10")},
		{"picklist", []assignment.Criterion{item("Status", "equals", "Contacted")}, "", newLead("Status", "Status", "Contacted"), newLead("Status")},
		{"checkbox false", []assignment.Criterion{item("IsConverted", "equals", "false")}, "", newLead("Open"), nil},
		{"checkbox true", []assignment.Criterion{item("IsConverted", "equals", "true")}, "", nil, newLead("Open")},
		{"blank", []assignment.Criterion{item("City", "equals", "")}, "", nil, newLead("No city")},
		{"boolean filter", []assignment.Criterion{item("LeadSource", "equals", "Web"), item("Company", "equals", "Acme"), item("City", "equals", "Paris")},
			"1 OR (2 AND 3)", newLead("Acme", "LeadSource", "Other", "City", "Paris"), newLead("Acme", "LeadSource", "Other", "City", "Rome")},
	} {
		entry := toUser(a, tc.items...)
		entry.BooleanFilter = tc.filter
		b.installAssignment([]assignment.Rule{leadRule("Criteria", entry)}, "Criteria")
		if tc.match != nil {
			id := b.mustAssignCreate(b.p, activeRule, tc.match)
			b.wantOwner(id, a, tc.name+": the matching lead")
		}
		if tc.miss != nil {
			id := b.mustAssignCreate(b.p, activeRule, tc.miss)
			b.wantOwner(id, b.p.User, tc.name+": the other lead")
		}
	}
}
