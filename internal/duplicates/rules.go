package duplicates

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"salescompel/internal/mdapi"
)

// Item is one field comparison of a matching rule. Field may be a parent
// path such as "Account.Name".
type Item struct {
	Field       string
	Method      Method
	MatchBlanks bool
}

// MatchingRule says when two records of Object are alike.
type MatchingRule struct {
	Object, Name, Label, Description string
	Items                            []Item
	Logic                            string
	Active                           bool
	// Standard marks a built-in rule: a first and last name are also compared
	// the other way round, and a blank name is ignored in a group with Email.
	Standard bool
	groups   [][]int
}

// FullName is the rule's Metadata API name, "Object.DeveloperName".
func (r MatchingRule) FullName() string { return r.Object + "." + r.Name }

// Action is what a duplicate rule does on create or on edit.
type Action struct {
	Block  bool // refuse the save; otherwise it is allowed
	Alert  bool // an allowed save must be confirmed
	Report bool
}

// RuleMatch links a duplicate rule to a matching rule on Object, which may
// differ from the duplicate rule's object. Mapping gives, for a field of the
// matching rule (lowercase), the field of the saved record to compare.
type RuleMatch struct {
	Rule, Object string
	Mapping      map[string]string
}

// DuplicateRule says what happens when a saved record of Object matches.
type DuplicateRule struct {
	Object, Name, Label, Description, AlertText string
	OnInsert, OnUpdate                          Action
	BypassSharing, Active                       bool
	SortOrder                                   int
	Matches                                     []RuleMatch
	// Unsupported says why the rule can't run, or is blank.
	Unsupported string
}

// FullName is the rule's Metadata API name, "Object.DeveloperName".
func (r DuplicateRule) FullName() string { return r.Object + "." + r.Name }

// Runs reports whether the rule checks saves.
func (r DuplicateRule) Runs() bool { return r.Active && r.Unsupported == "" }

// DefaultAlert is the message of a rule without alert text.
const DefaultAlert = "You're creating a duplicate record. We recommend you use an existing record instead."

func flag(n *mdapi.Node, name string) bool {
	return strings.EqualFold(strings.TrimSpace(n.Value(name)), "true")
}

// ParseDuplicateRule reads a DuplicateRule component. fullName is
// "Object.DeveloperName".
func ParseDuplicateRule(fullName string, n *mdapi.Node) (DuplicateRule, error) {
	object, name, ok := strings.Cut(fullName, ".")
	if !ok || object == "" || name == "" {
		return DuplicateRule{}, errors.New("a duplicate rule is named Object.RuleName")
	}
	r := DuplicateRule{
		Object: object, Name: name, Label: n.Value("masterLabel"), Description: n.Value("description"),
		AlertText: n.Value("alertText"), Active: flag(n, "isActive"),
	}
	var err error
	if r.OnInsert, err = action(n, "Insert"); err != nil {
		return r, err
	}
	if r.OnUpdate, err = action(n, "Update"); err != nil {
		return r, err
	}
	switch option := n.Value("securityOption"); option {
	case "", "EnforceSharingRules":
	case "BypassSharingRules":
		r.BypassSharing = true
	default:
		return r, fmt.Errorf("securityOption: %q is not EnforceSharingRules or BypassSharingRules", option)
	}
	if order := strings.TrimSpace(n.Value("sortOrder")); order != "" {
		if r.SortOrder, err = strconv.Atoi(order); err != nil {
			return r, errors.New("sortOrder: not a number")
		}
	}
	for _, c := range n.Children {
		if c.Name != "duplicateRuleMatchRules" {
			continue
		}
		m := RuleMatch{Rule: c.Value("matchingRule"), Object: c.Value("matchRuleSObjectType"), Mapping: map[string]string{}}
		if m.Rule == "" {
			return r, errors.New("duplicateRuleMatchRules: matchingRule is required")
		}
		if m.Object == "" {
			m.Object = object
		}
		if mapping := c.Child("objectMapping"); mapping != nil {
			for _, f := range mapping.Children {
				if in, out := f.Value("inputField"), f.Value("outputField"); f.Name == "mappingFields" && in != "" && out != "" {
					m.Mapping[strings.ToLower(out)] = in
				}
			}
		}
		r.Matches = append(r.Matches, m)
	}
	if filter := n.Child("duplicateRuleFilter"); filter != nil && slices.ContainsFunc(filter.Children, func(c *mdapi.Node) bool { return c.Name == "duplicateRuleFilterItems" }) {
		r.Unsupported = "Its conditions (duplicateRuleFilter) are not supported."
	} else if len(r.Matches) == 0 {
		r.Unsupported = "It names no matching rule."
	}
	return r, nil
}

func action(n *mdapi.Node, on string) (Action, error) {
	var a Action
	switch v := n.Value("actionOn" + on); v {
	case "", "Allow":
	case "Block":
		a.Block = true
	default:
		return a, fmt.Errorf("actionOn%s: %q is not Allow or Block", on, v)
	}
	for _, c := range n.Children {
		if c.Name != "operationsOn"+on {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(c.Text)) {
		case "alert":
			a.Alert = true
		case "report":
			a.Report = true
		default:
			return a, fmt.Errorf("operationsOn%s: %q is not Alert or Report", on, c.Text)
		}
	}
	return a, nil
}

// ParseMatchingRules reads a MatchingRules file of one object.
func ParseMatchingRules(object string, n *mdapi.Node) ([]MatchingRule, error) {
	var out []MatchingRule
	for _, c := range n.Children {
		if c.Name != "matchingRules" {
			continue
		}
		r := MatchingRule{Object: object, Name: c.Value("fullName"), Label: c.Value("label"), Description: c.Value("description"), Logic: c.Value("booleanFilter")}
		if r.Name == "" {
			return nil, errors.New("matchingRules: fullName is required")
		}
		switch status := c.Value("ruleStatus"); status {
		case "Active":
			r.Active = true
		case "", "Inactive":
		default:
			return nil, fmt.Errorf("%s: ruleStatus %q can't be deployed; use Active or Inactive", r.Name, status)
		}
		for _, item := range c.Children {
			if item.Name != "matchingRuleItems" {
				continue
			}
			it := Item{Field: item.Value("fieldName"), Method: Method(item.Value("matchingMethod"))}
			if it.Field == "" {
				return nil, fmt.Errorf("%s: matchingRuleItems needs a fieldName", r.Name)
			}
			if !slices.Contains(Methods, it.Method) {
				return nil, fmt.Errorf("%s: %q is not a matching method", r.Name, it.Method)
			}
			switch blank := item.Value("blankValueBehavior"); blank {
			case "", "NullNotAllowed":
			case "MatchBlanks":
				it.MatchBlanks = true
			default:
				return nil, fmt.Errorf("%s: blankValueBehavior %q is not MatchBlanks or NullNotAllowed", r.Name, blank)
			}
			r.Items = append(r.Items, it)
		}
		if len(r.Items) == 0 {
			return nil, fmt.Errorf("%s: a matching rule needs at least one matchingRuleItems", r.Name)
		}
		if err := r.compile(); err != nil {
			return nil, fmt.Errorf("%s: %w", r.Name, err)
		}
		out = append(out, r)
	}
	return out, nil
}

func (r *MatchingRule) compile() (err error) {
	r.groups, err = groups(r.Logic, len(r.Items))
	return err
}
