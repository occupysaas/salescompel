package validation

import (
	"strings"
	"testing"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// A field VLOOKUP names on its lookup object can't be deleted while a rule
// names it, nor can the object (S1: "You can't delete the custom field or
// custom object referenced in this function").
func TestValidationVlookupReferences(t *testing.T) {
	tx, s := ruleDB(t)
	text := func(name string) metadata.Field {
		return metadata.Field{Name: name, Column: strings.ToLower(name), Options: metadata.Options{Kind: fieldtype.Text}}
	}
	name := text("Name")
	name.NameField = true
	s.Objects = append(s.Objects, metadata.Object{Name: "Zip__c", Schema: "sc_data", Table: "zip", Fields: []metadata.Field{name, text("City__c"), text("Pop__c")}})
	lookup := "VLOOKUP($ObjectType.Zip__c.Fields.City__c, $ObjectType.Zip__c . fields . NAME, Name)"
	for rule, src := range map[string]string{"Lookup": lookup + ` <> "x"`, "Broken": "Bogus(" + lookup + ")"} {
		r := sample()
		r.Name = rule
		r.Formula = src
		p, e := Save(t.Context(), tx, s, s.Tenant, "actor", r)
		if e != nil || (len(p) > 0) != (rule == "Broken") {
			t.Fatal(rule, p, e)
		}
	}
	for _, tc := range [][3]string{
		{"Zip__c", "City__c", "Account.Broken,Account.Lookup"}, {"Zip__c", "Name", "Account.Broken,Account.Lookup"},
		{"Zip__c", "", "Account.Broken,Account.Lookup"}, {"Zip__c", "Pop__c", ""},
	} {
		got, e := Referencing(t.Context(), tx, s, tc[0], tc[1])
		if e != nil || strings.Join(got, ",") != tc[2] {
			t.Errorf("%v: got %v, %v", tc, got, e)
		}
	}
}
