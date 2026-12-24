package duplicates

import (
	"fmt"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

func TestDuplicateFilterLogic(t *testing.T) {
	for logic, want := range map[string]string{
		"":                                       "[[1 2 3]]",
		"1":                                      "[[1]]",
		"1 and 2":                                "[[1 2]]",
		"(1 AND 2) OR 3":                         "[[1 2] [3]]",
		"1 AND (2 OR 3)":                         "[[1 2] [1 3]]",
		"(1 OR 2) AND (2 OR 3)":                  "[[1 2] [1 3] [2] [2 3]]",
		"1 AND 2 AND (3 OR 1)":                   "[[1 2 3] [1 2]]",
		"((1))":                                  "[[1]]",
		"1 OR":                                   "filter logic: incomplete",
		"1 AND 4":                                "filter logic: unexpected 4",
		")":                                      "filter logic: unexpected )",
		"(1 OR 2":                                "filter logic: missing )",
		"1 2":                                    "filter logic: unexpected 2",
		"NOT 1":                                  "filter logic: unexpected NOT",
		"1 AND 0":                                "filter logic: unexpected 0",
		strings.Repeat("(1 OR 2) AND ", 7) + "3": "filter logic: too many combinations",
	} {
		got, err := groups(logic, 3)
		text := fmt.Sprint(got)
		if err != nil {
			text = err.Error()
		}
		if text != want {
			t.Errorf("%q: %s, want %s", logic, text, want)
		}
	}
}

func parse(t *testing.T, xml string) *mdapi.Node {
	t.Helper()
	n, err := mdapi.ParseTree("test", []byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestParseDuplicateRule(t *testing.T) {
	r, err := ParseDuplicateRule("Contact.To_Lead", parse(t, `<DuplicateRule><actionOnInsert>Block</actionOnInsert><actionOnUpdate>Allow</actionOnUpdate><alertText>Hm</alertText>
<duplicateRuleFilter><booleanFilter/></duplicateRuleFilter>
<duplicateRuleMatchRules><matchRuleSObjectType>Lead</matchRuleSObjectType><matchingRule>Lead_Rule</matchingRule>
<objectMapping><inputObject>Contact</inputObject><mappingFields><inputField>MailingCity</inputField><outputField>City</outputField></mappingFields><outputObject>Lead</outputObject></objectMapping></duplicateRuleMatchRules>
<isActive>true</isActive><masterLabel>To lead</masterLabel><operationsOnUpdate>alert</operationsOnUpdate><operationsOnUpdate>Report</operationsOnUpdate><securityOption>BypassSharingRules</securityOption><sortOrder>3</sortOrder></DuplicateRule>`))
	if err != nil {
		t.Fatal(err)
	}
	if !r.Runs() || !r.OnInsert.Block || r.OnInsert.Alert || r.OnUpdate.Block || !r.OnUpdate.Alert || !r.OnUpdate.Report || !r.BypassSharing || r.SortOrder != 3 || r.AlertText != "Hm" ||
		len(r.Matches) != 1 || r.Matches[0].Object != "Lead" || r.Matches[0].Rule != "Lead_Rule" || r.Matches[0].Mapping["city"] != "MailingCity" {
		t.Fatalf("%+v", r)
	}
	if _, err := ParseDuplicateRule("NoObject", parse(t, `<DuplicateRule/>`)); err == nil {
		t.Fatal("a name without an object was accepted")
	}
	// What the standard rules write, the parser reads back.
	set := Build(nil)
	for _, standard := range StandardDuplicateRules() {
		again, err := ParseDuplicateRule(standard.FullName(), parse(t, string(standard.Node().Marshal())))
		if err != nil || !again.Runs() || again.OnInsert != standard.OnInsert || again.OnUpdate != standard.OnUpdate || len(again.Matches) != len(standard.Matches) || again.AlertText != standard.AlertText {
			t.Fatalf("%s: %+v %v", standard.Name, again, err)
		}
		for i, m := range again.Matches {
			want := standard.Matches[i]
			if _, ok := set.MatchingRule(m.Object, m.Rule); !ok || m.Object != want.Object {
				t.Fatal(m)
			}
			for field, in := range want.Mapping {
				if m.Mapping[field] != in {
					t.Fatalf("%s: mapping of %s is %q, want %q", standard.Name, field, m.Mapping[field], in)
				}
			}
		}
	}
	if got := len(set.For("contact")); got != 1 || len(set.For("Opportunity")) != 0 {
		t.Fatal(got)
	}
}

func TestCandidates(t *testing.T) {
	text := func(names ...string) (o metadata.Object) {
		for _, name := range names {
			o.Fields = append(o.Fields, metadata.Field{Name: name, Type: "string", Filterable: true})
		}
		return o
	}
	account := text("Name", "BillingCity", "BillingState", "BillingPostalCode", "Phone", "Website")
	account.Fields = append(account.Fields, metadata.Field{Name: "BillingStreet", Type: "textarea"})
	standard := StandardMatchingRules()[0]
	// Name, BillingStreet, BillingCity, BillingState, BillingPostalCode, Phone, Website
	got := strings.Join(candidates(account, standard, []string{"O'Brien & Sons Ltd", "", "San Francisco", "", "94105-5188", "", ""}), " OR ")
	if want := `((Name LIKE '%o%' OR Name LIKE '%obs%') AND (BillingPostalCode LIKE '941%'))`; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if got = strings.Join(candidates(account, standard, []string{"", "", "", "", "", "", ""}), " OR "); got != "" {
		t.Fatal(got)
	}
	custom := MatchingRule{Object: "Account", Name: "C", Items: []Item{{Field: "Name", Method: Exact}, {Field: "Phone", Method: Exact, MatchBlanks: true}, {Field: "Website", Method: LastName}}, Logic: "(1 AND 2) OR 3"}
	if err := custom.compile(); err != nil {
		t.Fatal(err)
	}
	got = strings.Join(candidates(account, custom, []string{`50%_off\ 'x'`, "", "Smith"}), " OR ")
	if want := `(Name = '50%_off\\ \'x\'' AND Phone = null) OR ((Website LIKE 's%'))`; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
