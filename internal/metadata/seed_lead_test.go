package metadata

import (
	"reflect"
	"testing"

	"salescompel/internal/fieldtype"
)

func TestLeadStatusesMatchRecord(t *testing.T) {
	want := []LeadStatus{
		{"Open", "Open", 1, true, false},
		{"Contacted", "Contacted", 2, false, false},
		{"Qualified", "Qualified", 3, false, true},
		{"Unqualified", "Unqualified", 4, false, false},
	}
	if got := LeadStatuses(); !reflect.DeepEqual(got, want) {
		t.Fatalf("statuses = %#v", got)
	}
}

func TestLeadCatalogShape(t *testing.T) {
	o := leadObject()
	if o.Name != "Lead" || o.Prefix != "00Q" || o.Schema != "public" || o.Table != "leads" || !o.Standard || !o.Queryable || !o.Createable || !o.Updateable || !o.Deletable {
		t.Fatalf("%+v", o)
	}
	type shape struct {
		kind              fieldtype.Kind
		length            int
		nillable, write   bool
		column, reference string
	}
	want := map[string]shape{
		"Id":                     {fieldtype.Id, 18, false, false, "id", ""},
		"Salutation":             {fieldtype.Picklist, 255, true, true, "salutation", ""},
		"FirstName":              {fieldtype.Text, 40, true, true, "first_name", ""},
		"LastName":               {fieldtype.Text, 80, false, true, "last_name", ""},
		"Name":                   {fieldtype.PersonName, 203, false, false, "name", ""},
		"Company":                {fieldtype.Text, 255, false, true, "company", ""},
		"Title":                  {fieldtype.Text, 128, true, true, "title", ""},
		"Email":                  {fieldtype.Email, 80, true, true, "email", ""},
		"Phone":                  {fieldtype.Phone, 40, true, true, "phone", ""},
		"MobilePhone":            {fieldtype.Phone, 40, true, true, "mobile_phone", ""},
		"Fax":                    {fieldtype.Phone, 40, true, true, "fax", ""},
		"Website":                {fieldtype.Url, 255, true, true, "website", ""},
		"Street":                 {fieldtype.TextArea, 255, true, true, "street", ""},
		"City":                   {fieldtype.Text, 40, true, true, "city", ""},
		"State":                  {fieldtype.Text, 80, true, true, "state", ""},
		"PostalCode":             {fieldtype.Text, 20, true, true, "postal_code", ""},
		"Country":                {fieldtype.Text, 80, true, true, "country", ""},
		"Address":                {fieldtype.Address, 0, true, false, "", ""},
		"Status":                 {fieldtype.Picklist, 255, false, true, "status", ""},
		"LeadSource":             {fieldtype.Picklist, 255, true, true, "lead_source", ""},
		"Rating":                 {fieldtype.Picklist, 255, true, true, "rating", ""},
		"Industry":               {fieldtype.Picklist, 255, true, true, "industry", ""},
		"AnnualRevenue":          {fieldtype.Currency, 0, true, true, "annual_revenue", ""},
		"NumberOfEmployees":      {fieldtype.Number, 0, true, true, "number_of_employees", ""},
		"Description":            {fieldtype.LongTextArea, 32000, true, true, "description", ""},
		"OwnerId":                {fieldtype.Lookup, 18, false, true, "owner_id", "User"},
		"IsConverted":            {fieldtype.Checkbox, 0, false, false, "is_converted", ""},
		"ConvertedDate":          {fieldtype.Date, 0, true, false, "converted_date", ""},
		"ConvertedAccountId":     {fieldtype.Lookup, 18, true, false, "converted_account_id", "Account"},
		"ConvertedContactId":     {fieldtype.Lookup, 18, true, false, "converted_contact_id", "Contact"},
		"ConvertedOpportunityId": {fieldtype.Lookup, 18, true, false, "converted_opportunity_id", "Opportunity"},
	}
	if len(o.Fields) != len(want) {
		t.Errorf("%d fields, want %d", len(o.Fields), len(want))
	}
	for _, f := range o.Fields {
		w, ok := want[f.Name]
		if !ok {
			t.Errorf("unexpected field %s", f.Name)
			continue
		}
		reference := ""
		if len(f.ReferenceTo) == 1 {
			reference = f.ReferenceTo[0]
		}
		// Id has no seeded length on any object.
		if f.Name == "Id" {
			w.length = f.Length
		}
		got := shape{f.Options.Kind, f.Length, f.Nillable, f.Createable && f.Updateable, f.Column, reference}
		if got != w || f.Createable != f.Updateable {
			t.Errorf("%s = %+v, want %+v", f.Name, got, w)
		}
		if reference != "" && f.Name != "OwnerId" && f.Options.DeleteBehavior != "SetNull" {
			t.Errorf("%s delete behavior %q", f.Name, f.Options.DeleteBehavior)
		}
		if _, e := EncodeDefinition(f); e != nil {
			t.Errorf("%s: %v", f.Name, e)
		}
	}
}

func TestLeadPicklists(t *testing.T) {
	field := func(objects []Object, object, name string) Field {
		t.Helper()
		f, e := Snapshot{Objects: objects}.Field(object, name)
		if e != nil {
			t.Fatal(e)
		}
		return f
	}
	all := StandardObjects()
	status := field(all, "Lead", "Status")
	var defaults []string
	for i, v := range status.PicklistValues {
		if v.Value != LeadStatuses()[i].APIName || !v.Active {
			t.Fatal(status.PicklistValues)
		}
		if v.DefaultValue {
			defaults = append(defaults, v.Value)
		}
	}
	if len(status.PicklistValues) != len(LeadStatuses()) || !reflect.DeepEqual(defaults, []string{"Open"}) || !status.DefaultedOnCreate || status.RestrictedPicklist {
		t.Fatalf("status = %+v", status)
	}
	// Conversion copies these values, so source and target lists must match.
	for _, pair := range [][4]string{
		{"Lead", "LeadSource", "Opportunity", "LeadSource"},
		{"Lead", "Industry", "Account", "Industry"},
		{"Lead", "Salutation", "Contact", "Salutation"},
	} {
		a, b := field(all, pair[0], pair[1]), field(all, pair[2], pair[3])
		if len(a.PicklistValues) == 0 || !reflect.DeepEqual(a.PicklistValues, b.PicklistValues) {
			t.Errorf("%v differ", pair)
		}
	}
	var rating []string
	for _, v := range field(all, "Lead", "Rating").PicklistValues {
		rating = append(rating, v.Value)
	}
	if !reflect.DeepEqual(rating, []string{"Hot", "Warm", "Cold"}) {
		t.Fatal(rating)
	}
}

func TestLeadPrefixesAreUnique(t *testing.T) {
	seen := map[string]string{}
	for _, o := range StandardObjects() {
		if other, ok := seen[o.Prefix]; ok {
			t.Errorf("%s and %s share prefix %s", o.Name, other, o.Prefix)
		}
		seen[o.Prefix] = o.Name
	}
	if seen["00Q"] != "Lead" || seen["01L"] != "LeadStatus" || seen["01o"] != "LeadShare" {
		t.Fatal(seen)
	}
	if parent, ok := ShareParent("LeadShare"); !ok || parent != "Lead" {
		t.Fatal(parent, ok)
	}
}

// Storing a seeded field must not change what describe reports for it.
func TestStoredDefinitionsMatchSeeds(t *testing.T) {
	for _, o := range StandardObjects() {
		for _, f := range o.Fields {
			if got := completeStored(f); !reflect.DeepEqual(got, f) {
				t.Errorf("%s.%s changes when stored: %+v, want %+v", o.Name, f.Name, got, f)
			}
		}
	}
}

func TestLeadConversionLookupsExposeNoChildRelationship(t *testing.T) {
	s := Snapshot{Objects: StandardObjects()}
	for _, parent := range []string{"Account", "Contact", "Opportunity"} {
		for _, c := range s.ChildRelationships(parent) {
			if c.ChildSObject == "Lead" {
				t.Errorf("%s exposes %+v", parent, c)
			}
		}
		if _, _, e := s.ChildRelationship(parent, "Leads"); e == nil {
			t.Errorf("%s.Leads resolves", parent)
		}
	}
}
