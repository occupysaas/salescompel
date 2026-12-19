package duplicates

import (
	"fmt"
	"strings"

	"salescompel/internal/mdapi"
)

// The rules a new Salesforce org has, active by default. Their criteria are
// the ones the public pages give (S8, S9, S10); the developer names of the
// matching rules are SalesCompel's own choice.
const (
	accountMatch = "Standard_Account_Match_Rule"
	contactMatch = "Standard_Contact_Match_Rule"
	leadMatch    = "Standard_Lead_Match_Rule"
	standardText = "Use one of these records?"
)

func person(object, company, street, city, zip string) MatchingRule {
	return MatchingRule{
		Object: object, Name: "Standard_" + object + "_Match_Rule", Label: "Standard " + object + " Matching Rule",
		Description: "Match " + strings.ToLower(object) + "s that duplicate other " + strings.ToLower(object) + "s.",
		Active:      true, Standard: true,
		Items: []Item{
			{Field: "FirstName", Method: FirstName}, {Field: "LastName", Method: LastName}, {Field: "Title", Method: Title},
			{Field: company, Method: CompanyName}, {Field: "Email", Method: email}, {Field: "Phone", Method: Phone},
			{Field: street, Method: Street}, {Field: city, Method: City}, {Field: zip, Method: Zip},
		},
		Logic: "(1 AND 2 AND 3 AND 4) OR (1 AND 2 AND 5) OR (1 AND 2 AND 6 AND 4) OR (1 AND 2 AND 7 AND (8 OR 9 OR 6)) OR (1 AND 2 AND 7 AND 3) OR (1 AND 2 AND 3 AND 5) OR (1 AND 2 AND 6)",
	}
}

// StandardMatchingRules returns the built-in matching rules.
func StandardMatchingRules() []MatchingRule {
	rules := []MatchingRule{
		{
			Object: "Account", Name: accountMatch, Label: "Standard Account Matching Rule",
			Description: "Match accounts that duplicate other accounts.", Active: true, Standard: true,
			Items: []Item{
				{Field: "Name", Method: CompanyName}, {Field: "BillingStreet", Method: Street}, {Field: "BillingCity", Method: City},
				{Field: "BillingState", Method: Exact}, {Field: "BillingPostalCode", Method: Zip}, {Field: "Phone", Method: Phone},
				{Field: "Website", Method: websiteURL},
			},
			Logic: "(1 AND 2) OR (1 AND 3 AND 4) OR (1 AND 5) OR (1 AND 6) OR (7 AND 6) OR (7 AND 2)",
		},
		person("Contact", "Account.Name", "MailingStreet", "MailingCity", "MailingPostalCode"),
		person("Lead", "Company", "Street", "City", "PostalCode"),
	}
	for i := range rules {
		if err := rules[i].compile(); err != nil {
			panic(err)
		}
	}
	return rules
}

// crossMapping maps the fields of one person rule to the other object's.
func crossMapping(from, to MatchingRule) map[string]string {
	m := map[string]string{}
	for i, item := range to.Items {
		m[strings.ToLower(item.Field)] = from.Items[i].Field
	}
	return m
}

// StandardDuplicateRules returns the built-in duplicate rules: an alert on
// create, nothing on edit but the report, with the user's sharing.
func StandardDuplicateRules() []DuplicateRule {
	matching := StandardMatchingRules()
	contact, lead := matching[1], matching[2]
	rule := func(object, description string, matches ...RuleMatch) DuplicateRule {
		return DuplicateRule{
			Object: object, Name: "Standard_" + object + "_Duplicate_Rule", Label: "Standard " + object + " Duplicate Rule",
			Description: description, AlertText: standardText, Active: true, SortOrder: 1,
			OnInsert: Action{Alert: true, Report: true}, OnUpdate: Action{Report: true}, Matches: matches,
		}
	}
	return []DuplicateRule{
		rule("Account", "Handle accounts that duplicate other accounts.", RuleMatch{Rule: accountMatch, Object: "Account"}),
		rule("Contact", "Handle contacts that duplicate other contacts and leads that duplicate contacts.",
			RuleMatch{Rule: contactMatch, Object: "Contact"}, RuleMatch{Rule: leadMatch, Object: "Lead", Mapping: crossMapping(contact, lead)}),
		rule("Lead", "Handle leads that duplicate other leads and contacts that duplicate leads.",
			RuleMatch{Rule: leadMatch, Object: "Lead"}, RuleMatch{Rule: contactMatch, Object: "Contact", Mapping: crossMapping(lead, contact)}),
	}
}

func text(name, value string) *mdapi.Node { return &mdapi.Node{Name: name, Text: value} }

// Node is the rule as a DuplicateRule component, for retrieve.
func (r DuplicateRule) Node() *mdapi.Node {
	act := func(a Action) string {
		if a.Block {
			return "Block"
		}
		return "Allow"
	}
	n := &mdapi.Node{Name: "DuplicateRule", Children: []*mdapi.Node{
		text("actionOnInsert", act(r.OnInsert)), text("actionOnUpdate", act(r.OnUpdate)), text("alertText", r.AlertText),
		text("description", r.Description),
		{Name: "duplicateRuleFilter", Children: []*mdapi.Node{text("booleanFilter", "")}},
	}}
	for _, m := range r.Matches {
		mapping := &mdapi.Node{Name: "objectMapping", Children: []*mdapi.Node{text("inputObject", r.Object)}}
		for _, rule := range StandardMatchingRules() {
			if rule.Name != m.Rule {
				continue
			}
			for _, item := range rule.Items {
				in := item.Field
				if mapped := m.Mapping[strings.ToLower(item.Field)]; mapped != "" {
					in = mapped
				}
				mapping.Children = append(mapping.Children, &mdapi.Node{Name: "mappingFields", Children: []*mdapi.Node{text("inputField", in), text("outputField", item.Field)}})
			}
		}
		mapping.Children = append(mapping.Children, text("outputObject", m.Object))
		n.Children = append(n.Children, &mdapi.Node{Name: "duplicateRuleMatchRules", Children: []*mdapi.Node{
			text("matchRuleSObjectType", m.Object), text("matchingRule", m.Rule), mapping,
		}})
	}
	n.Children = append(n.Children, text("isActive", fmt.Sprint(r.Active)), text("masterLabel", r.Label))
	for _, pair := range []struct {
		name string
		a    Action
	}{{"operationsOnInsert", r.OnInsert}, {"operationsOnUpdate", r.OnUpdate}} {
		if pair.a.Alert {
			n.Children = append(n.Children, text(pair.name, "Alert"))
		}
		if pair.a.Report {
			n.Children = append(n.Children, text(pair.name, "Report"))
		}
	}
	security := "EnforceSharingRules"
	if r.BypassSharing {
		security = "BypassSharingRules"
	}
	return appendNodes(n, text("securityOption", security), text("sortOrder", fmt.Sprint(r.SortOrder)))
}

func appendNodes(n *mdapi.Node, more ...*mdapi.Node) *mdapi.Node {
	n.Children = append(n.Children, more...)
	return n
}

// Node is the rule as a matchingRules element of a MatchingRules file. The
// standard-only methods are written as Exact.
func (r MatchingRule) Node() *mdapi.Node {
	n := &mdapi.Node{Name: "matchingRules", Children: []*mdapi.Node{text("fullName", r.Name)}}
	if r.Logic != "" {
		n.Children = append(n.Children, text("booleanFilter", r.Logic))
	}
	n.Children = append(n.Children, text("description", r.Description), text("label", r.Label))
	for _, item := range r.Items {
		method, blanks := item.Method, "NullNotAllowed"
		if method == email || method == websiteURL {
			method = Exact
		}
		if item.MatchBlanks {
			blanks = "MatchBlanks"
		}
		n.Children = append(n.Children, &mdapi.Node{Name: "matchingRuleItems", Children: []*mdapi.Node{
			text("blankValueBehavior", blanks), text("fieldName", item.Field), text("matchingMethod", string(method)),
		}})
	}
	status := "Inactive"
	if r.Active {
		status = "Active"
	}
	return appendNodes(n, text("ruleStatus", status))
}
