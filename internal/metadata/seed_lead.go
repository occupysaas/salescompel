package metadata

import "salescompel/internal/fieldtype"

// leadObject is the Lead subset of docs/compat/plan-37-leads-conversion.md.
// The five conversion fields are written only by lead conversion.
func leadObject() Object {
	first := std("FirstName", "First Name", "first_name", fieldtype.Text, 40)
	last := std("LastName", "Last Name", "last_name", fieldtype.Text, 80)
	last.Nillable = false
	salutation := std("Salutation", "Salutation", "salutation", fieldtype.Picklist, 255)
	salutation.PicklistValues = salutations
	for _, f := range []*Field{&first, &last, &salutation} {
		f.CompoundFieldName = ptr("Name")
	}
	fullName := Field{Name: "Name", Label: "Full Name", Column: "name", Length: 203, NameField: true, Options: Options{Kind: fieldtype.PersonName, Generated: true, Components: []string{"Salutation", "FirstName", "LastName"}}}
	company := std("Company", "Company", "company", fieldtype.Text, 255)
	company.Nillable = false
	status := std("Status", "Status", "status", fieldtype.Picklist, 255)
	status.Nillable = false
	for _, s := range LeadStatuses() {
		status.PicklistValues = append(status.PicklistValues, PicklistValue{Active: true, DefaultValue: s.IsDefault, Label: s.Label, Value: s.APIName})
	}
	source := std("LeadSource", "Lead Source", "lead_source", fieldtype.Picklist, 255)
	source.PicklistValues = leadSources
	rating := std("Rating", "Rating", "rating", fieldtype.Picklist, 255)
	rating.PicklistValues = ratings
	industry := std("Industry", "Industry", "industry", fieldtype.Picklist, 255)
	industry.PicklistValues = industries
	revenue := std("AnnualRevenue", "Annual Revenue", "annual_revenue", fieldtype.Currency, 0)
	revenue.Precision = 18
	employees := std("NumberOfEmployees", "Employees", "number_of_employees", fieldtype.Number, 0)
	employees.Type, employees.Digits = "int", 8
	fields := []Field{
		{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}},
		first, last, salutation, fullName, company,
		std("Title", "Title", "title", fieldtype.Text, 128),
		std("Email", "Email", "email", fieldtype.Email, 80),
		std("Phone", "Phone", "phone", fieldtype.Phone, 40),
		std("MobilePhone", "Mobile Phone", "mobile_phone", fieldtype.Phone, 40),
		std("Fax", "Fax", "fax", fieldtype.Phone, 40),
		std("Website", "Website", "website", fieldtype.Url, 255),
		status, source, rating, industry, revenue, employees,
		std("Description", "Description", "description", fieldtype.LongTextArea, 32000),
	}
	fields = append(fields, leadAddress()...)
	fields = append(fields,
		setupField("IsConverted", "Converted", "is_converted", fieldtype.Checkbox, 0, false, false),
		setupField("ConvertedDate", "Converted Date", "converted_date", fieldtype.Date, 0, true, false),
		setupLookup("ConvertedAccountId", "Converted Account ID", "converted_account_id", "Account", "ConvertedAccount", "", "SetNull", true, false, false),
		setupLookup("ConvertedContactId", "Converted Contact ID", "converted_contact_id", "Contact", "ConvertedContact", "", "SetNull", true, false, false),
		setupLookup("ConvertedOpportunityId", "Converted Opportunity ID", "converted_opportunity_id", "Opportunity", "ConvertedOpportunity", "", "SetNull", true, false, false),
	)
	for i := range fields {
		fields[i] = Complete(fields[i])
		if fields[i].Name == "Status" {
			// Complete looks only at DefaultValue; Status defaults through
			// its picklist.
			fields[i].DefaultedOnCreate = true
		}
	}
	return Object{Name: "Lead", Searchable: true, Label: "Lead", PluralLabel: "Leads", Prefix: "00Q", Standard: true, Schema: "public", Table: "leads", Fields: append(fields, OwnerField()),
		Createable: true, Updateable: true, Deletable: true, Queryable: true}
}

// leadAddress is address() without a prefix: Lead has a single address.
func leadAddress() []Field {
	parts := []Field{
		std("Street", "Street", "street", fieldtype.TextArea, 255),
		std("City", "City", "city", fieldtype.Text, 40),
		std("State", "State/Province", "state", fieldtype.Text, 80),
		std("PostalCode", "Zip/Postal Code", "postal_code", fieldtype.Text, 20),
		std("Country", "Country", "country", fieldtype.Text, 80),
	}
	names := make([]string, len(parts))
	for i := range parts {
		parts[i].CompoundFieldName = ptr("Address")
		names[i] = parts[i].Name
	}
	return append(parts, Field{Name: "Address", Label: "Address", Nillable: true, Options: Options{Kind: fieldtype.Address, Components: names}})
}

func leadStatusObject() Object {
	return Object{Name: "LeadStatus", Label: "Lead Status Value", PluralLabel: "Lead Status Values", Table: "lead_statuses", Prefix: "01L", Fields: []Field{
		{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}},
		setupField("MasterLabel", "Master Label", "master_label", fieldtype.Text, 255, true, false),
		setupField("ApiName", "API Name", "api_name", fieldtype.Text, 255, false, false),
		setupField("SortOrder", "Sort Order", "sort_order", fieldtype.Number, 0, true, false),
		setupField("IsDefault", "Is Default", "is_default", fieldtype.Checkbox, 0, false, false),
		setupField("IsConverted", "Is Converted", "is_converted", fieldtype.Checkbox, 0, false, false),
	}}
}

// accountLeadFields and contactLeadFields are the documented targets of lead
// conversion that Account and Contact did not have before Plan 37. They come
// after OwnerId, so that existing fields keep their order.
func accountLeadFields() []Field {
	rating := std("Rating", "Account Rating", "rating", fieldtype.Picklist, 255)
	rating.PicklistValues = ratings
	source := std("AccountSource", "Account Source", "account_source", fieldtype.Picklist, 255)
	source.PicklistValues = leadSources
	return []Field{Complete(rating), Complete(source)}
}

func contactLeadFields() []Field {
	source := std("LeadSource", "Lead Source", "lead_source", fieldtype.Picklist, 255)
	source.PicklistValues = leadSources
	return []Field{Complete(source), Complete(std("Fax", "Business Fax", "fax", fieldtype.Phone, 40))}
}
