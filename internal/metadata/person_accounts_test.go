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
	if _, err = CreateField(t.Context(), p, "people", FieldInput{
		Object: "Contact", Name: "Foo__c", Label: "Foo", Type: "Lookup", ReferenceTo: "Account", ChildRelationshipName: "Foos__r",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = CreateField(t.Context(), p, "people", FieldInput{
		Object: "Contact", Name: "Bar__c", Label: "Bar", Type: "Lookup", ReferenceTo: "Account",
		RelationshipName: "Sponsor__r", ChildRelationshipName: "Sponsored__r",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Exec(t.Context(), "UPDATE sc_catalog.settings SET person_accounts=true WHERE tenant_id='people'"); err != nil {
		t.Fatal(err)
	}
	s := lifecycleSnapshot(t, p, "people")
	for name, want := range map[string]string{
		"PersonEmail": "person_email", "PersonMailingStreet": "person_mailing_street", "FirstName": "first_name",
		"PersonHasOptedOutOfEmail": "person_has_opted_out_of_email", "PersonEmailBouncedDate": "person_email_bounced_date",
		"PersonEmailBouncedReason": "person_email_bounced_reason",
	} {
		if f, err := s.Field("Account", name); err != nil || f.Column != want {
			t.Errorf("%s column = %q, want %q (%v)", name, f.Column, want, err)
		}
	}
	foo, err := s.Field("Account", "Foo__pc")
	if err != nil || foo.RelationshipName == nil || *foo.RelationshipName != "Foo__pr" || foo.Options.ChildRelationshipName != "" {
		t.Errorf("expected Foo__pr with no child name, got child %q (%v)", foo.Options.ChildRelationshipName, err)
	}
	bar, err := s.Field("Account", "Bar__pc")
	if err != nil || bar.RelationshipName == nil || *bar.RelationshipName != "Sponsor__pr" {
		t.Errorf("expected Bar__pc to preserve the Sponsor relationship stem (%v)", err)
	}
	count := 0
	for _, rel := range s.ChildRelationships("Account") {
		if rel.RelationshipName == "Foos__r" {
			count++
		}
		if rel.ChildSObject == "Account" && rel.Field == "Foo__pc" {
			t.Errorf("unexpected mirror relationship %s", rel.RelationshipName)
		}
	}
	if count != 1 {
		t.Errorf("got %d Foos__r relationships, want 1", count)
	}
	for _, rel := range s.ChildRelationships("Contact") {
		if rel.ChildSObject == "Account" && rel.Field == "PersonContactId" {
			t.Errorf("unexpected PersonContactId relationship %s", rel.RelationshipName)
		}
	}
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
	for _, source := range strings.Fields("FirstName LastName Salutation Email MobilePhone HomePhone OtherPhone Birthdate Title Department LeadSource HasOptedOutOfEmail DoNotCall EmailBouncedDate EmailBouncedReason MailingAddress MailingStreet MailingCity MailingState MailingPostalCode MailingCountry Tier__c") {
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
		if a.Nillable != (source != "HasOptedOutOfEmail") || a.Type != c.Type || a.Length != c.Length || a.Createable != c.Createable || a.Updateable != c.Updateable || !reflect.DeepEqual(a.PicklistValues, c.PicklistValues) {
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
