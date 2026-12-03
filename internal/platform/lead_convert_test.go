package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

var convertNow = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func convertAs(f writeFixture, user string, in records.LeadConvert) (records.LeadConvertResult, error) {
	if in.ConvertedStatus == "" {
		in.ConvertedStatus = "Qualified"
	}
	return f.s.ConvertLead(context.Background(), Principal{Tenant: f.tenant, User: user}, in, convertNow)
}

func mustConvert(t *testing.T, f writeFixture, user string, in records.LeadConvert) records.LeadConvertResult {
	t.Helper()
	out, e := convertAs(f, user, in)
	if e != nil {
		t.Fatal(e)
	}
	return out
}

// storedJSON is a record as stored, past every permission.
func storedJSON(t *testing.T, f writeFixture, table, id string) map[string]any {
	t.Helper()
	var raw []byte
	if e := f.s.pool.QueryRow(context.Background(), "SELECT to_jsonb(r)-'tenant_id' FROM "+table+" r WHERE tenant_id=$1 AND id=$2", f.tenant, id).Scan(&raw); e != nil {
		t.Fatal(table, id, e)
	}
	out := map[string]any{}
	if e := json.Unmarshal(raw, &out); e != nil {
		t.Fatal(e)
	}
	return out
}

func fullLead() map[string]any {
	return map[string]any{
		"Salutation": "Ms.", "FirstName": "Pat", "LastName": "Prospect", "Company": "Acme", "Title": "CEO", "Email": "pat@example.com",
		"Phone": "1", "MobilePhone": "2", "Fax": "3", "Website": "acme.example", "Street": "Main 1", "City": "Berlin", "State": "BE",
		"PostalCode": "10115", "Country": "Germany", "LeadSource": "Web", "Rating": "Hot", "Industry": "Banking",
		"AnnualRevenue": json.Number("5000000"), "NumberOfEmployees": json.Number("12"), "Description": "Met at the fair",
	}
}

func wantStored(t *testing.T, what string, got map[string]any, want map[string]any) {
	t.Helper()
	for k, v := range want {
		if fmt.Sprint(got[k]) != fmt.Sprint(v) {
			t.Errorf("%s %s = %v, want %v", what, k, got[k], v)
		}
	}
}

func TestConvertLeadCreatesEverything(t *testing.T) {
	f := newWriteFixture(t)
	owner := sharingUser(t, f, "lead-owner", "Standard User")
	data := fullLead()
	data["OwnerId"] = owner
	lead := mustCreate(t, f, f.user, "Lead", data)
	out := mustConvert(t, f, f.user, records.LeadConvert{LeadID: lead[:15]})
	if out.LeadID != lead || out.AccountID == "" || out.ContactID == "" || out.OpportunityID == "" {
		t.Fatal(out)
	}
	wantStored(t, "account", storedJSON(t, f, "accounts", out.AccountID), map[string]any{
		"name": "Acme", "owner_id": owner, "phone": "1", "fax": "3", "website": "acme.example", "industry": "Banking", "rating": "Hot",
		"account_source": "Web", "annual_revenue": 5e6, "number_of_employees": 12, "billing_street": "Main 1", "billing_city": "Berlin",
		"billing_state": "BE", "billing_postal_code": "10115", "billing_country": "Germany", "description": nil, "shipping_city": nil,
	})
	wantStored(t, "contact", storedJSON(t, f, "contacts", out.ContactID), map[string]any{
		"salutation": "Ms.", "first_name": "Pat", "last_name": "Prospect", "account_id": out.AccountID, "owner_id": owner, "title": "CEO",
		"email": "pat@example.com", "phone": "1", "mobile_phone": "2", "fax": "3", "lead_source": "Web", "description": "Met at the fair",
		"mailing_street": "Main 1", "mailing_city": "Berlin", "mailing_state": "BE", "mailing_postal_code": "10115", "mailing_country": "Germany",
	})
	wantStored(t, "opportunity", storedJSON(t, f, "opportunities", out.OpportunityID), map[string]any{
		"name": "Acme", "account_id": out.AccountID, "owner_id": owner, "lead_source": "Web", "stage_name": "Qualify", "probability": 10,
		"close_date": "2026-12-31", "is_closed": false, "amount": nil,
	})
	wantStored(t, "lead", storedJSON(t, f, "leads", lead), map[string]any{
		"status": "Qualified", "is_converted": true, "converted_date": "2026-12-03", "converted_account_id": out.AccountID,
		"converted_contact_id": out.ContactID, "converted_opportunity_id": out.OpportunityID, "owner_id": owner, "company": "Acme",
	})
	var roles, history int
	if e := f.s.pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM opportunity_contact_roles WHERE tenant_id=$1 AND opportunity_id=$2 AND contact_id=$3 AND is_primary AND role IS NULL),
 (SELECT count(*) FROM opportunity_history WHERE tenant_id=$1 AND opportunity_id=$2)`, f.tenant, out.OpportunityID, out.ContactID).Scan(&roles, &history); e != nil || roles != 1 || history != 1 {
		t.Fatal(roles, history, e)
	}
	// A converted lead can't be converted again.
	_, e := convertAs(f, f.user, records.LeadConvert{LeadID: lead})
	wantCode(t, "second conversion", e, "CANNOT_UPDATE_CONVERTED_LEAD")
}

func TestConvertLeadIntoExistingRecords(t *testing.T) {
	f := newWriteFixture(t)
	account := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Kept", "Phone": "kept", "BillingCity": "Munich"})
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Kept", "AccountId": account, "Email": "kept@example.com", "LeadSource": "Partner", "MailingCountry": "Austria"})
	lead := mustCreate(t, f, f.user, "Lead", fullLead())
	owner := sharingUser(t, f, "ignored-owner", "Standard User")
	out := mustConvert(t, f, f.user, records.LeadConvert{LeadID: lead, AccountID: account[:15], ContactID: contact, OwnerID: owner, DoNotCreateOpportunity: true})
	if out.AccountID != account || out.ContactID != contact || out.OpportunityID != "" {
		t.Fatal(out)
	}
	// Only empty fields are filled, each address part on its own.
	wantStored(t, "account", storedJSON(t, f, "accounts", account), map[string]any{
		"name": "Kept", "owner_id": f.user, "phone": "kept", "billing_city": "Munich", "billing_street": "Main 1", "billing_country": "Germany", "website": "acme.example", "rating": "Hot",
	})
	wantStored(t, "contact", storedJSON(t, f, "contacts", contact), map[string]any{
		"last_name": "Kept", "first_name": "Pat", "owner_id": f.user, "email": "kept@example.com", "lead_source": "Partner", "mailing_country": "Austria", "mailing_city": "Berlin", "title": "CEO",
	})
	if row := storedJSON(t, f, "leads", lead); row["converted_opportunity_id"] != nil || row["is_converted"] != true {
		t.Fatal(row)
	}
	// overwriteLeadSource replaces that one value and nothing else.
	lead = mustCreate(t, f, f.user, "Lead", fullLead())
	mustConvert(t, f, f.user, records.LeadConvert{LeadID: lead, AccountID: account, ContactID: contact, OverwriteLeadSource: true, DoNotCreateOpportunity: true})
	wantStored(t, "contact", storedJSON(t, f, "contacts", contact), map[string]any{"lead_source": "Web", "email": "kept@example.com"})
	// A lead without a source leaves the contact's source alone.
	lead = mustCreate(t, f, f.user, "Lead", leadData())
	mustConvert(t, f, f.user, records.LeadConvert{LeadID: lead, AccountID: account, ContactID: contact, OverwriteLeadSource: true, DoNotCreateOpportunity: true})
	wantStored(t, "contact", storedJSON(t, f, "contacts", contact), map[string]any{"lead_source": "Web"})
}

func TestConvertLeadOpportunityAndRoles(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	account := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Deal account"})
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Buyer", "AccountId": account})
	data := opportunityData()
	data["AccountId"] = account
	opportunity := mustCreate(t, f, f.user, "Opportunity", data)
	before := storedJSON(t, f, "opportunities", opportunity)
	roles := func() string {
		var out string
		if e := f.s.pool.QueryRow(ctx, "SELECT coalesce(string_agg(c.last_name||':'||r.is_primary,',' ORDER BY r.is_primary DESC,c.last_name),'') FROM opportunity_contact_roles r JOIN contacts c ON c.tenant_id=r.tenant_id AND c.id=r.contact_id WHERE r.tenant_id=$1 AND r.opportunity_id=$2", f.tenant, opportunity).Scan(&out); e != nil {
			t.Fatal(e)
		}
		return out
	}
	convert := func(in records.LeadConvert) records.LeadConvertResult {
		t.Helper()
		in.LeadID, in.AccountID, in.OpportunityID = mustCreate(t, f, f.user, "Lead", fullLead()), account, opportunity
		return mustConvert(t, f, f.user, in)
	}
	convert(records.LeadConvert{ContactID: contact})
	if got := roles(); got != "Buyer:true" {
		t.Fatal(got)
	}
	// An existing role is not repeated, and an existing primary stays.
	convert(records.LeadConvert{ContactID: contact})
	convert(records.LeadConvert{})
	if got := roles(); got != "Buyer:true,Prospect:false" {
		t.Fatal(got)
	}
	want := maps.Clone(before)
	want["lead_source"] = "Web"
	wantStored(t, "existing opportunity", storedJSON(t, f, "opportunities", opportunity), want)

	out := mustConvert(t, f, f.user, records.LeadConvert{LeadID: mustCreate(t, f, f.user, "Lead", leadData()), OpportunityName: "Big deal"})
	wantStored(t, "named", storedJSON(t, f, "opportunities", out.OpportunityID), map[string]any{"name": "Big deal"})
	// Company may be longer than an opportunity name: refused, not cut.
	long := leadData()
	long["Company"] = strings.Repeat("x", 121)
	lead := mustCreate(t, f, f.user, "Lead", long)
	_, e := convertAs(f, f.user, records.LeadConvert{LeadID: lead})
	wantCode(t, "long company", e, "STRING_TOO_LONG")
	mustConvert(t, f, f.user, records.LeadConvert{LeadID: lead, OpportunityName: "Short"})
}

func TestConvertLeadDatesUseOrganizationZone(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	if _, e := f.s.pool.Exec(ctx, "UPDATE sc_catalog.settings SET time_zone_sid_key='Asia/Tokyo' WHERE tenant_id=$1", f.tenant); e != nil {
		t.Fatal(e)
	}
	lead := mustCreate(t, f, f.user, "Lead", leadData())
	// 31 March in UTC is already 1 April in Tokyo.
	out, e := f.s.ConvertLead(ctx, Principal{Tenant: f.tenant, User: f.user}, records.LeadConvert{LeadID: lead, ConvertedStatus: "Qualified"}, time.Date(2026, 3, 31, 23, 30, 0, 0, time.UTC))
	if e != nil {
		t.Fatal(e)
	}
	wantStored(t, "lead", storedJSON(t, f, "leads", lead), map[string]any{"converted_date": "2026-04-01"})
	wantStored(t, "opportunity", storedJSON(t, f, "opportunities", out.OpportunityID), map[string]any{"close_date": "2026-06-30"})
}

func TestConvertLeadArguments(t *testing.T) {
	f := newWriteFixture(t)
	lead := mustCreate(t, f, f.user, "Lead", leadData())
	account := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "A"})
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "C", "AccountId": account})
	data := opportunityData()
	data["AccountId"] = account
	opportunity := mustCreate(t, f, f.user, "Opportunity", data)
	const integrity, unknown = "FIELD_INTEGRITY_EXCEPTION", "INVALID_CROSS_REFERENCE_KEY"
	for name, c := range map[string]struct {
		in   records.LeadConvert
		code string
	}{
		"open status":                  {records.LeadConvert{ConvertedStatus: "Open"}, integrity},
		"unknown status":               {records.LeadConvert{ConvertedStatus: "Nope"}, integrity},
		"contact without account":      {records.LeadConvert{ContactID: contact}, integrity},
		"opportunity without account":  {records.LeadConvert{OpportunityID: opportunity}, integrity},
		"opportunity id and name":      {records.LeadConvert{AccountID: account, OpportunityID: opportunity, OpportunityName: "N"}, integrity},
		"declined with id":             {records.LeadConvert{AccountID: account, OpportunityID: opportunity, DoNotCreateOpportunity: true}, integrity},
		"declined with name":           {records.LeadConvert{OpportunityName: "N", DoNotCreateOpportunity: true}, integrity},
		"overwrite without contact":    {records.LeadConvert{OverwriteLeadSource: true}, integrity},
		"opportunity name too long":    {records.LeadConvert{OpportunityName: strings.Repeat("ä", 81)}, "STRING_TOO_LONG"},
		"malformed account":            {records.LeadConvert{AccountID: "nope"}, "MALFORMED_ID"},
		"contact id as account":        {records.LeadConvert{AccountID: contact}, "MALFORMED_ID"},
		"malformed owner":              {records.LeadConvert{OwnerID: account}, "MALFORMED_ID"},
		"unknown owner":                {records.LeadConvert{OwnerID: "005000000000001AAA"}, unknown},
		"unknown account":              {records.LeadConvert{AccountID: "001000000000001AAA"}, unknown},
		"contact of another account":   {records.LeadConvert{AccountID: f.account, ContactID: contact}, unknown},
		"opportunity of other account": {records.LeadConvert{AccountID: f.account, OpportunityID: opportunity}, unknown},
		"unknown lead":                 {records.LeadConvert{LeadID: "00Q000000000001AAA"}, "NOT_FOUND"},
		"malformed lead":               {records.LeadConvert{LeadID: account}, "NOT_FOUND"},
	} {
		if c.in.LeadID == "" {
			c.in.LeadID = lead
		}
		_, e := convertAs(f, f.user, c.in)
		wantCode(t, name, e, c.code)
	}
	_, e := f.s.ConvertLead(context.Background(), Principal{Tenant: f.tenant, User: f.user}, records.LeadConvert{LeadID: lead}, convertNow)
	wantCode(t, "no status", e, "REQUIRED_FIELD_MISSING")
	if row := storedJSON(t, f, "leads", lead); row["is_converted"] != false || row["status"] != "Open" {
		t.Fatal(row)
	}
	// Exactly 80 characters fit, counted as characters.
	mustConvert(t, f, f.user, records.LeadConvert{LeadID: lead, OpportunityName: strings.Repeat("ä", 80)})
}

// A role made by conversion gets the defaults of a tenant's custom fields, as
// one made through the API does.
func TestConvertLeadRoleDefaults(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	tierDefault := "B"
	field, e := metadata.CreateField(ctx, f.s.pool, f.tenant, metadata.FieldInput{Object: "OpportunityContactRole", Name: "Tier__c", Label: "Tier", Type: "Picklist",
		Values: []metadata.PicklistValue{{Active: true, Label: "A", Value: "A"}, {Active: true, Label: "B", Value: "B"}}, Default: &tierDefault})
	if e != nil {
		t.Fatal(e)
	}
	out := mustConvert(t, f, f.user, records.LeadConvert{LeadID: mustCreate(t, f, f.user, "Lead", leadData())})
	var tier string
	if e := f.s.pool.QueryRow(ctx, "SELECT "+field.Column+" FROM opportunity_contact_roles WHERE tenant_id=$1 AND opportunity_id=$2", f.tenant, out.OpportunityID).Scan(&tier); e != nil || tier != "B" {
		t.Fatal(tier, e)
	}
}
