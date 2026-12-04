package platform

import (
	"context"
	"net/url"
	"slices"
	"testing"

	"salescompel/internal/records"
	"salescompel/internal/search"
)

// A conversion writes through the records service, so the lead and the records
// it becomes stay searchable. The Leads tab lists unconverted leads only.
func TestLeadSearchAndListViews(t *testing.T) {
	f := newWriteFixture(t)
	seller := f.newUser("lead-search", "Standard User")
	found := func(term string, class search.FieldClass, object, id string) {
		t.Helper()
		if ids := searchIDs(searchAs(t, f, seller.user, term, class, "SELECT Id FROM "+object)); !slices.Contains(ids, id) {
			t.Errorf("%s in %s: %v, want %s", term, object, ids, id)
		}
	}
	lead := seller.created("Lead", `{"FirstName":"Zephyrine","LastName":"Prospect","Company":"Quillworks","Email":"zeph@quill.invalid"}`)
	open := seller.created("Lead", `{"LastName":"Stillopen","Company":"Other"}`)
	found("zephyrine", search.ClassName, "Lead", lead)
	found("quillworks", "", "Lead", lead)
	found("zeph", search.ClassEmail, "Lead", lead)

	views := lvRequest(t, seller, "GET", "candidate/sobjects/Lead/listviews", nil, 200).(map[string]any)["listviews"].([]any)
	listed := func(builtin string) []string {
		t.Helper()
		for _, entry := range views {
			v := entry.(map[string]any)
			if v["builtin"] != builtin {
				continue
			}
			compiled := lvRequest(t, seller, "GET", "candidate/sobjects/Lead/listviews/"+v["id"].(string)+"/soql", nil, 200).(map[string]any)
			code, body := seller.do("GET", "query?q="+url.QueryEscape(compiled["query"].(string)), "", true)
			if code != 200 {
				t.Fatal(code, body)
			}
			ids := []string{}
			for _, row := range body.(map[string]any)["records"].([]any) {
				ids = append(ids, row.(map[string]any)["Id"].(string))
			}
			return ids
		}
		t.Fatalf("no %s view in %v", builtin, views)
		return nil
	}
	if code, body := seller.query("SELECT Id FROM Lead WHERE Id = '" + lead + "' FOR VIEW"); code != 200 {
		t.Fatal(code, body)
	}
	for _, builtin := range []string{"All", "Mine"} {
		if ids := listed(builtin); len(ids) != 2 || !slices.Contains(ids, lead) || !slices.Contains(ids, open) {
			t.Errorf("%s before the conversion: %v", builtin, ids)
		}
	}
	out := mustConvert(t, f, seller.user, records.LeadConvert{LeadID: lead, ConvertedStatus: "Qualified"})
	for _, builtin := range []string{"All", "Mine"} {
		if ids := listed(builtin); !slices.Equal(ids, []string{open}) {
			t.Errorf("%s after the conversion: %v", builtin, ids)
		}
	}
	if ids := listed("Recent"); !slices.Equal(ids, []string{lead}) {
		t.Errorf("recently viewed: %v", ids)
	}
	found("quillworks", search.ClassName, "Account", out.AccountID)
	found("zephyrine", search.ClassName, "Contact", out.ContactID)
	found("zephyrine", search.ClassName, "Lead", lead)
	// Values that a conversion fills into existing records are indexed too.
	account := seller.created("Account", `{"Name":"Existing"}`)
	contact := seller.created("Contact", `{"LastName":"Existing","AccountId":"`+account+`"}`)
	second := seller.created("Lead", `{"FirstName":"Barnaby","LastName":"Filled","Company":"Filled","Website":"fillmark.invalid"}`)
	mustConvert(t, f, seller.user, records.LeadConvert{LeadID: second, ConvertedStatus: "Qualified", AccountID: account, ContactID: contact, DoNotCreateOpportunity: true})
	found("fillmark.invalid", "", "Account", account)
	found("barnaby", search.ClassName, "Contact", contact)
	if e := deleteAs(t, f, f.user, "Lead", lead); e != nil {
		t.Fatal(e)
	}
	if n := searchCount(t, f.s.pool, f.tenant, lead); n != 0 {
		t.Errorf("the deleted lead left %d terms", n)
	}
	// LeadStatus and LeadShare are not searchable.
	var other int
	if e := f.s.pool.QueryRow(context.Background(), "SELECT count(*) FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name LIKE 'Lead%' AND searchable", f.tenant).Scan(&other); e != nil || other != 1 {
		t.Errorf("%d searchable lead objects (%v)", other, e)
	}
}
