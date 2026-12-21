package records

import (
	"strings"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// D37-06 / R9: source Lead field, target field. Missing catalog fields
// (currently Contact.LeadSource) are skipped. AccountSource and
// Opportunity.ContactId are absent from the candidate catalog (R9a).
var leadMappings = map[string][][2]string{
	"Account": {
		{"Company", "Name"}, {"Street", "BillingStreet"}, {"City", "BillingCity"},
		{"State", "BillingState"}, {"PostalCode", "BillingPostalCode"}, {"Country", "BillingCountry"},
		{"Phone", "Phone"}, {"Website", "Website"}, {"Industry", "Industry"},
		{"AnnualRevenue", "AnnualRevenue"}, {"NumberOfEmployees", "NumberOfEmployees"},
	},
	"Contact": {
		{"Salutation", "Salutation"}, {"FirstName", "FirstName"}, {"LastName", "LastName"},
		{"Title", "Title"}, {"Email", "Email"}, {"Phone", "Phone"},
		{"Description", "Description"}, {"LeadSource", "LeadSource"},
		{"Street", "MailingStreet"}, {"City", "MailingCity"}, {"State", "MailingState"},
		{"PostalCode", "MailingPostalCode"}, {"Country", "MailingCountry"},
	},
	"Opportunity": {{"Company", "Name"}, {"LeadSource", "LeadSource"}},
}

func (t *Tx) mappedLead(object string, lead map[string]any) map[string]any {
	data := map[string]any{}
	for _, pair := range leadMappings[object] {
		source, target := pair[0], pair[1]
		value := lead[source]
		field, err := t.catalog.Field(object, target)
		if err != nil || value == nil {
			continue
		}
		if text, ok := value.(string); ok {
			if field.Kind() == fieldtype.Picklist && !activeValue(field, text) {
				continue
			}
			if object == "Opportunity" && target == "Name" && field.Length > 0 {
				runes := []rune(text)
				if len(runes) > field.Length {
					value = string(runes[:field.Length])
				}
			}
		}
		data[target] = value
	}
	return data
}

// Conversion omits fields unavailable in the catalog or to the caller.
// Required fields still fail normal Create validation when omitted.
func (t *Tx) conversionFields(object string, data map[string]any) map[string]any {
	o, _ := t.catalog.Object(object)
	out := map[string]any{}
	for _, f := range o.Fields {
		if value, ok := data[f.Name]; ok && f.Createable && t.principal.Perms.FieldEdit(object, f) && t.principal.Perms.FieldRead(object, f) {
			out[f.Name] = value
		}
	}
	return out
}

// Map Contact targets through the same mirror definitions as Account saves.
// The static conversion catalog has no tenant mapping table. For custom
// fields without an explicit target mapping, match the Contact API name.
func (t *Tx) mappedPersonLead(lead map[string]any) map[string]any {
	contact := t.mappedLead("Contact", lead)
	data := map[string]any{"Phone": lead["Phone"]}
	for _, pair := range metadata.PersonFieldMap(t.catalog) {
		value := contact[pair.Contact]
		if value == nil && (pair.Contact == "MobilePhone" || strings.HasSuffix(pair.Contact, "__c")) {
			value = lead[pair.Contact]
		}
		if value != nil {
			data[pair.Account] = value
		}
	}
	return data
}
