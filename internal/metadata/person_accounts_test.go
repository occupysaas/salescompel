package metadata_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	. "salescompel/internal/metadata"
)

var personSystemFields = map[string][]string{"Account": {"IsPersonAccount", "PersonContactId"}, "Contact": {"IsPersonAccount"}, "RecordType": {"IsPersonType"}}

func TestSnapshotWithoutPersonAccounts(t *testing.T) {
	s := lifecycleSnapshot(t, lifecyclePool(t, "people"), "people")
	for object, names := range personSystemFields {
		for _, name := range names {
			if _, err := s.Field(object, name); err == nil {
				t.Errorf("unexpected %s.%s", object, name)
			}
		}
	}
	a, _ := s.Object("Account")
	for _, f := range a.Fields {
		if strings.HasPrefix(f.Name, "Person") || f.Name == "FirstName" || f.Name == "LastName" || f.Name == "Salutation" {
			t.Errorf("unexpected %s", f.Name)
		}
	}
}

func TestSnapshotWithPersonAccounts(t *testing.T) {
	p := lifecyclePool(t, "people")
	tier, err := CreateField(t.Context(), p, "people", FieldInput{Object: "Contact", Name: "Tier__c", Label: "Tier", Type: "Text", Length: 42})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Exec(t.Context(), "UPDATE sc_catalog.settings SET person_accounts=true WHERE tenant_id='people'"); err != nil {
		t.Fatal(err)
	}
	s := lifecycleSnapshot(t, p, "people")
	pairs := PersonFieldMap(s)
	for object, names := range personSystemFields {
		for _, name := range names {
			f, err := s.Field(object, name)
			if err != nil || f.Createable || f.Updateable {
				t.Errorf("expected read-only %s.%s: %v", object, name, err)
			}
			if name == "PersonContactId" && !reflect.DeepEqual(f.ReferenceTo, []string{"Contact"}) {
				t.Error("missing Contact reference")
			}
		}
	}
	name, _ := s.Field("Account", "Name")
	if !name.Createable || !name.Updateable {
		t.Error("business Name must remain writable")
	}
	for _, source := range strings.Fields("FirstName LastName Salutation Email MobilePhone HomePhone OtherPhone Birthdate Title Department LeadSource HasOptedOutOfEmail DoNotCall MailingAddress MailingStreet MailingCity MailingState MailingPostalCode MailingCountry Tier__c") {
		target := "Person" + source
		switch source {
		case "FirstName", "LastName", "Salutation":
			target = source
		case "Tier__c":
			target = "Tier__pc"
		}
		c, ce := s.Field("Contact", source)
		if slices.Contains(pairs, PersonField{Account: target, Contact: source}) != (ce == nil) {
			t.Errorf("wrong mapping for %s", source)
		}
		a, ae := s.Field("Account", target)
		if (ce == nil) != (ae == nil) {
			t.Errorf("%s presence differs from Contact.%s", target, source)
			continue
		}
		if ce != nil {
			continue
		}
		if !a.Nillable || a.Type != c.Type || a.Length != c.Length || a.Createable != c.Createable || a.Updateable != c.Updateable || !reflect.DeepEqual(a.PicklistValues, c.PicklistValues) {
			t.Errorf("wrong mirror for %s", source)
		}
	}
	pc, _ := s.Field("Account", "Tier__pc")
	if pc.Column != tier.Column+"_pc" {
		t.Errorf("column %q", pc.Column)
	}
	addr, _ := s.Field("Account", "PersonMailingAddress")
	if !reflect.DeepEqual(addr.Options.Components, strings.Fields("PersonMailingStreet PersonMailingCity PersonMailingState PersonMailingPostalCode PersonMailingCountry")) {
		t.Error(addr.Options.Components)
	}
}
