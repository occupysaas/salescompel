package metadata

import (
	"slices"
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
			"EmailBouncedDate", "EmailBouncedReason",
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
			if !strings.HasSuffix(source, "__c") || f.Kind() == fieldtype.AutoNumber || f.Options.Summary != nil {
				continue
			}
			f.Name = strings.TrimSuffix(source, "__c") + "__pc"
			f.Column = personColumn(f.Column)
			f.Unique, f.ExternalID = false, false
			// The catalog has no controller name to resolve against Account.
			if f.DependentPicklist {
				f.DependentPicklist = false
				f.PicklistValues = slices.Clone(f.PicklistValues)
				for i := range f.PicklistValues {
					f.PicklistValues[i].ValidFor = nil
				}
			}
			if f.Kind() == fieldtype.MasterDetail {
				f.Options.Kind = fieldtype.Lookup
				f.Options.DeleteBehavior = "SetNull"
				f.Options.Reparentable = false
				f.CascadeDelete, f.RestrictedDelete, f.RelationshipOrder = false, false, nil
			}
			if f.Options.Kind.Reference() {
				if f.RelationshipName != nil {
					f.RelationshipName = ptr(strings.TrimSuffix(*f.RelationshipName, "__r") + "__pr")
				}
				f.Options.ChildRelationshipName = ""
			}
		}
		// The opt-out stays a checkbox that is never blank, false by default,
		// also on a business account (D80-23); its live column is NOT NULL (0054).
		f.Nillable = source != "HasOptedOutOfEmail"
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
