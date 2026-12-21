package metadata

import (
	"strings"

	"salescompel/internal/fieldtype"
)

const PersonRecordTypeName = "PersonAccount"

// PersonField pairs an Account API name with its Contact source.
type PersonField struct{ Account, Contact string }

// PersonFieldMap includes the compound address and its individual parts.
// The compound PersonMailingAddress pair has no column. Callers write its five parts.
func PersonFieldMap(s Snapshot) []PersonField {
	var pairs []PersonField
	for _, f := range personMirrors(s) {
		pairs = append(pairs, PersonField{f.account.Name, f.contact})
	}
	return pairs
}

type personMirror struct {
	account Field
	contact string
}

// Copy the tenant's actual Contact definitions, including picklist values.
func personMirrors(s Snapshot) []personMirror {
	if !s.PersonAccounts {
		return nil
	}
	contact, _ := s.Object("Contact")
	var mirrors []personMirror
	for _, f := range contact.Fields {
		source := f.Name
		switch source {
		case "FirstName":
			f.Label = "First Name"
		case "LastName":
			f.Label = "Last Name"
		case "Salutation":
		// Same name and column on both objects.
		case "Email", "MobilePhone", "HomePhone", "OtherPhone", "Birthdate", "Title", "Department", "LeadSource", "HasOptedOutOfEmail", "DoNotCall",
			"MailingStreet", "MailingCity", "MailingState", "MailingPostalCode", "MailingCountry":
			f.Name = "Person" + source
			f.Column = "person_" + f.Column
			if strings.HasPrefix(source, "Mailing") {
				f.CompoundFieldName = ptr("PersonMailingAddress")
			}
		case "MailingAddress":
			f.Name = "PersonMailingAddress"
			parts := f.Options.Components
			f.Options.Components = nil
			for _, part := range parts {
				f.Options.Components = append(f.Options.Components, "Person"+part)
			}
		default:
			if !strings.HasSuffix(source, "__c") {
				continue
			}
			f.Name = strings.TrimSuffix(source, "__c") + "__pc"
			f.Column = personColumn(f.Column)
			if f.Options.Kind.Reference() {
				if f.RelationshipName != nil {
					f.RelationshipName = ptr(strings.TrimSuffix(*f.RelationshipName, "__r") + "__pr")
				}
				f.Options.ChildRelationshipName = ""
			}
		}
		f.Nillable = true
		mirrors = append(mirrors, personMirror{f, source})
	}
	return mirrors
}

func loadPersonAccounts(s *Snapshot) {
	if !s.PersonAccounts {
		return
	}
	for i := range s.Objects {
		o := &s.Objects[i]
		add := func(f Field) { o.Fields = append(o.Fields, withID(f, o.ID)) }
		switch o.Name {
		case "RecordType":
			add(Complete(setupField("IsPersonType", "Person Type", "is_person_type", fieldtype.Checkbox, 0, false, false)))
		case "Account", "Contact":
			add(Complete(setupField("IsPersonAccount", "Person Account", "is_person_account", fieldtype.Checkbox, 0, false, false)))
			if o.Name == "Account" {
				add(Complete(setupLookup("PersonContactId", "Person Contact ID", "person_contact_id", "Contact", "PersonContact", "", "Restrict", true, false, false)))
				for _, m := range personMirrors(*s) {
					add(m.account)
				}
			}
		}
	}
}

func personColumn(column string) string { return column + "_pc" }
