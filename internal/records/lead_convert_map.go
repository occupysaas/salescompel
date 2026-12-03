package records

import "time"

// fieldMap copies a lead field to a field of a converted record.
type fieldMap struct{ from, to string }

// The documented lead conversion mapping (docs/compat/plan-37-leads-conversion.md,
// "Field mapping"). Names, owners and links are set separately.
var (
	leadAccountMap = []fieldMap{
		{"Phone", "Phone"}, {"Fax", "Fax"}, {"Website", "Website"}, {"Industry", "Industry"}, {"Rating", "Rating"},
		{"LeadSource", "AccountSource"}, {"AnnualRevenue", "AnnualRevenue"}, {"NumberOfEmployees", "NumberOfEmployees"},
		{"Street", "BillingStreet"}, {"City", "BillingCity"}, {"State", "BillingState"}, {"PostalCode", "BillingPostalCode"}, {"Country", "BillingCountry"},
	}
	leadContactMap = []fieldMap{
		{"Salutation", "Salutation"}, {"FirstName", "FirstName"}, {"Title", "Title"}, {"Email", "Email"}, {"Phone", "Phone"},
		{"MobilePhone", "MobilePhone"}, {"Fax", "Fax"}, {"LeadSource", "LeadSource"}, {"Description", "Description"},
		{"Street", "MailingStreet"}, {"City", "MailingCity"}, {"State", "MailingState"}, {"PostalCode", "MailingPostalCode"}, {"Country", "MailingCountry"},
	}
	leadOpportunityMap = []fieldMap{{"LeadSource", "LeadSource"}}
)

func emptyValue(v any) bool { return v == nil || v == "" }

// mappedValues returns the values conversion copies from lead to a record of
// target. Only values the caller can read on the lead and edit on the target
// are copied (D37-05). With existing, only its empty fields are filled.
func mappedValues(p Principal, lead Object, values map[string]any, target Object, mapping []fieldMap, existing map[string]any) map[string]any {
	out := map[string]any{}
	for _, m := range mapping {
		v := values[m.from]
		if emptyValue(v) || existing != nil && !emptyValue(existing[m.to]) {
			continue
		}
		from, okFrom := objectField(lead, m.from)
		to, okTo := objectField(target, m.to)
		if okFrom && okTo && p.Perms.FieldRead(lead.Name, from) && p.Perms.FieldEdit(target.Name, to) {
			out[m.to] = v
		}
	}
	return out
}

func objectField(o Object, name string) (Field, bool) {
	for _, f := range o.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return Field{}, false
}

// quarterEnd is the last day of the calendar quarter that day is in.
func quarterEnd(day time.Time) time.Time {
	first := time.Month((int(day.Month())-1)/3*3 + 1)
	return time.Date(day.Year(), first+3, 0, 0, 0, 0, 0, time.UTC)
}
