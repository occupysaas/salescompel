package records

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
		if value := lead[pair[0]]; value != nil {
			data[pair[1]] = value
		}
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
