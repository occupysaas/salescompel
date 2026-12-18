package assignment

import (
	"bytes"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

const metadataNamespace = ` xmlns="http://soap.sforce.com/2006/04/metadata"`

func leadFile(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/Lead.assignmentRules")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func expectedLeadRules() []Rule {
	return []Rule{
		{Object: "Lead", Name: "Inbound Routing", Position: 0, DeclaredActive: true, Entries: []Entry{
			{Order: 1, AssignedTo: "rep1@example.com", AssignedToType: "User", BooleanFilter: "1 AND 2",
				Template: "unfiled$public/Lead_Notice", Criteria: []Criterion{
					{Field: "Lead.LeadSource", Operation: "equals", Value: "Web,Phone"},
					{Field: "Lead.Country", Operation: "equals", Value: "US"},
				}},
			{Order: 2, AssignedTo: "rep2@example.com", AssignedToType: "User"},
		}},
		{Object: "Lead", Name: "Fallback Routing", Position: 1, Entries: []Entry{
			{Order: 1, AssignedTo: "rep3@example.com", AssignedToType: "User",
				Formula: `AND(ISPICKVAL(Status, "Open"), AnnualRevenue > 1000)`, NotifyCcRecipients: "cc1@example.com"},
			{Order: 2, AssignedTo: "Synthetic_Queue", AssignedToType: "Queue", Criteria: []Criterion{
				{Field: "Lead.Rating", Operation: "notEqual"},
			}},
		}},
	}
}

func TestParseAssignmentRules(t *testing.T) {
	file := leadFile(t)
	got, err := Parse("Lead", file)
	if err != nil {
		t.Fatal(err)
	}
	if want := expectedLeadRules(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	bare := bytes.Replace(file, []byte(metadataNamespace), nil, 1)
	if bytes.Equal(bare, file) {
		t.Fatal("the fixture carries no namespace")
	}
	got, err = Parse("Lead", bare)
	if err != nil || !reflect.DeepEqual(got, expectedLeadRules()) {
		t.Fatalf("without the namespace: %+v, %v", got, err)
	}
	got, err = Parse("Lead", []byte(`<AssignmentRules/>`))
	if err != nil || len(got) != 0 {
		t.Fatal("an empty file:", got, err)
	}
}

func TestParseAssignmentRefusals(t *testing.T) {
	rule := func(name, active, entry string) string {
		return `<assignmentRule><fullName>` + name + `</fullName><active>` + active + `</active>` + entry + `</assignmentRule>`
	}
	file := func(rules ...string) []byte {
		return []byte(`<?xml version="1.0" encoding="UTF-8"?><AssignmentRules` + metadataNamespace + `>` +
			strings.Join(rules, "") + `</AssignmentRules>`)
	}
	both := `<ruleEntry><assignedTo>rep1@example.com</assignedTo><formula>ISNEW()</formula>` +
		`<criteriaItems><field>Lead.Country</field><operation>equals</operation><value>US</value></criteriaItems></ruleEntry>`
	for _, c := range []struct {
		name, mention string
		file          []byte
		twoActive     bool
	}{
		{"formula with criteria", `"Mixed"`, file(rule("Ok", "false", ""), rule("Mixed", "false", both)), false},
		{"two active", `"Second"`, file(rule("First", "true", ""), rule("Second", "true", "")), true},
		{"duplicate names", `"SAME"`, file(rule("Same", "false", ""), rule("SAME", "false", "")), false},
		{"missing fullName", "assignment rule 2 ", file(rule("Named", "false", ""),
			`<assignmentRule><active>false</active></assignmentRule>`), false},
		{"empty fullName", "assignment rule 1 ", file(rule(" ", "false", "")), false},
		{"active not a boolean", `"Odd"`, file(rule("Odd", "yes", "")), false},
		{"unknown assignee type", `"Typed"`, file(rule("Typed", "false",
			`<ruleEntry><assignedTo>rep1@example.com</assignedTo><assignedToType>Team</assignedToType></ruleEntry>`)), false},
		{"two actives", "assignment rule 1 has more than one active", file(`<assignmentRule><fullName>Twice</fullName><active>false</active><active>true</active></assignmentRule>`), false},
		{"two fullNames", "assignment rule 1 has more than one fullName", file(`<assignmentRule><fullName>A</fullName><fullName>B</fullName><active>false</active></assignmentRule>`), false},
		{"name too long", strings.Repeat("n", 121), file(rule(strings.Repeat("n", 121), "false", "")), false},
	} {
		_, err := Parse("Lead", c.file)
		if err == nil {
			t.Errorf("%s: accepted", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.mention) {
			t.Errorf("%s: %v does not name the rule (%s)", c.name, err, c.mention)
		}
		if errors.Is(err, ErrTwoActive) != c.twoActive {
			t.Errorf("%s: ErrTwoActive is %v", c.name, errors.Is(err, ErrTwoActive))
		}
	}
	for _, bad := range []string{`<Flow/>`, `<AssignmentRules>`, `not xml`, `<AssignmentRules/><AssignmentRules/>`} {
		if _, err := Parse("Lead", []byte(bad)); err == nil {
			t.Errorf("%q: accepted", bad)
		}
	}
}
