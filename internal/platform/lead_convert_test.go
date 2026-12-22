package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"salescompel/internal/duplicates"
	"strings"
	"testing"
	"time"

	"salescompel/internal/records"
)

func convertAs(t *testing.T, f writeFixture, user string, req records.ConvertRequest) (records.ConvertResult, error) {
	t.Helper()
	var result records.ConvertResult
	err := as(t, f, user, func(s *Store, p Principal) error {
		var err error
		result, err = s.recordTx(p).ConvertLead(context.Background(), req)
		return err
	})
	return result, err
}
func conversionLead(t *testing.T, f writeFixture, user string) string {
	t.Helper()
	// A test may create this lead again after converting it; the standard
	// duplicate rule would alert on the contact it became, so accept that.
	var id string
	err := as(t, f, user, func(s *Store, p Principal) (e error) {
		ctx := duplicates.WithOptions(context.Background(), duplicates.Options{AllowSave: true})
		id, e = s.recordTx(p).Create(ctx, "Lead", map[string]any{"Salutation": "Dr.", "FirstName": "Lee", "LastName": "Turner", "Company": "Example", "Title": "Director", "Email": "lee@example.com", "Phone": "555-0100", "Website": "https://example.com", "Industry": "Technology", "AnnualRevenue": json.Number("1000"), "NumberOfEmployees": json.Number("10"), "Street": "1 Example St", "City": "Example City", "State": "CA", "PostalCode": "90001", "Country": "US", "Description": "Lead notes", "LeadSource": "Partner"})
		return e
	})
	if err != nil {
		t.Fatalf("create Lead as %s: %v", user, err)
	}
	return id
}
func conversionRow(t *testing.T, f writeFixture, object, id string) map[string]any {
	t.Helper()
	var row map[string]any
	if err := as(t, f, f.user, func(s *Store, p Principal) error {
		var err error
		row, err = s.recordTx(p).Read(context.Background(), object, id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return row
}
func assertConversionFields(t *testing.T, row map[string]any, want map[string]any) {
	t.Helper()
	for k, v := range want {
		if fmt.Sprint(row[k]) != fmt.Sprint(v) {
			t.Errorf("%s = %v, want %v", k, row[k], v)
		}
	}
}
func TestConvertNewRecords(t *testing.T) {
	for _, profile := range []string{"System Administrator", "Standard User"} {
		t.Run(profile, func(t *testing.T) {
			f := newWriteFixture(t)
			user := sharingUser(t, f, "convert-new", profile)
			id := conversionLead(t, f, user)
			result, err := convertAs(t, f, user, records.ConvertRequest{LeadID: id, ConvertedStatus: "Qualified"})
			if err != nil {
				t.Fatal(err)
			}
			if result.LeadID != id || result.OpportunityID == nil {
				t.Fatal(result)
			}
			a := conversionRow(t, f, "Account", result.AccountID)
			assertConversionFields(t, a, map[string]any{"Name": "Example", "Phone": "555-0100", "Website": "https://example.com", "Industry": "Technology", "AnnualRevenue": json.Number("1000"), "NumberOfEmployees": json.Number("10"), "BillingStreet": "1 Example St", "BillingCity": "Example City", "BillingState": "CA", "BillingPostalCode": "90001", "BillingCountry": "US", "Description": nil, "OwnerId": user})
			c := conversionRow(t, f, "Contact", result.ContactID)
			assertConversionFields(t, c, map[string]any{"Salutation": "Dr.", "FirstName": "Lee", "LastName": "Turner", "Title": "Director", "Email": "lee@example.com", "Phone": "555-0100", "Description": "Lead notes", "MailingStreet": "1 Example St", "MailingCity": "Example City", "MailingState": "CA", "MailingPostalCode": "90001", "MailingCountry": "US", "AccountId": result.AccountID, "OwnerId": user, "MobilePhone": nil})
			now := time.Now().UTC()
			end := time.Date(now.Year(), (now.Month()-1)/3*3+4, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
			assertConversionFields(t, conversionRow(t, f, "Opportunity", *result.OpportunityID), map[string]any{"Name": "Example", "AccountId": result.AccountID, "LeadSource": "Partner", "StageName": "Qualify", "CloseDate": end, "OwnerId": user})
			roles := queryAs(t, f, f.user, "SELECT ContactId,Role,IsPrimary FROM OpportunityContactRole WHERE OpportunityId = '"+*result.OpportunityID+"'").Records
			if len(roles) != 1 {
				t.Fatal(roles)
			}
			assertConversionFields(t, roles[0], map[string]any{"ContactId": result.ContactID, "Role": nil, "IsPrimary": true})
			assertConversionFields(t, conversionRow(t, f, "Lead", id), map[string]any{"IsConverted": true, "Status": "Qualified", "ConvertedDate": now.Format("2006-01-02"), "ConvertedAccountId": result.AccountID, "ConvertedContactId": result.ContactID, "ConvertedOpportunityId": *result.OpportunityID})
		})
	}
}
func TestConvertExistingAccountAndContact(t *testing.T) {
	f := newWriteFixture(t)
	c := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Existing", "Title": "Keep", "AccountId": f.account})
	for _, overwrite := range []bool{false, true} {
		id := conversionLead(t, f, f.user)
		result, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: id, ConvertedStatus: "Qualified", AccountID: f.account, ContactID: c, OverwriteLeadSource: overwrite, OpportunityName: "Named deal"})
		if err != nil {
			t.Fatal(err)
		}
		if result.AccountID != f.account || result.ContactID != c {
			t.Fatal(result)
		}
		assertConversionFields(t, conversionRow(t, f, "Contact", c), map[string]any{"LastName": "Existing", "Title": "Keep", "Phone": nil})
		assertConversionFields(t, conversionRow(t, f, "Account", f.account), map[string]any{"Phone": nil})
		assertConversionFields(t, conversionRow(t, f, "Opportunity", *result.OpportunityID), map[string]any{"Name": "Named deal"})
	}
}
func TestConvertDoNotCreateOpportunity(t *testing.T) {
	f := newWriteFixture(t)
	id := conversionLead(t, f, f.user)
	result, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: id, ConvertedStatus: "Qualified", DoNotCreateOpportunity: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.OpportunityID != nil {
		t.Fatal(result)
	}
	assertConversionFields(t, conversionRow(t, f, "Lead", id), map[string]any{"ConvertedOpportunityId": nil})
	if n := f.setupCount("SELECT count(*) FROM public.opportunities WHERE tenant_id=$1"); n != 0 {
		t.Fatal(n)
	}
	var date string
	var null bool
	if err := f.s.pool.QueryRow(context.Background(), "SELECT converted_date::text,converted_opportunity_id IS NULL FROM public.leads WHERE tenant_id=$1 AND id=$2", f.tenant, id).Scan(&date, &null); err != nil {
		t.Fatal(err)
	}
	if !null || date != time.Now().UTC().Format("2006-01-02") {
		t.Fatal(date, null)
	}
}
func TestConvertTwice(t *testing.T) {
	f := newWriteFixture(t)
	id := conversionLead(t, f, f.user)
	req := records.ConvertRequest{LeadID: id, ConvertedStatus: "Qualified"}
	if _, err := convertAs(t, f, f.user, req); err != nil {
		t.Fatal(err)
	}
	_, err := convertAs(t, f, f.user, req)
	wantConvertError(t, err, "CANNOT_UPDATE_CONVERTED_LEAD", "This lead was already converted.")
}

func TestConvertPrivateTargetOwner(t *testing.T) {
	f := newWriteFixture(t)
	caller := sharingUser(t, f, "converter", "Standard User")
	owner := sharingUser(t, f, "recipient", "Standard User")
	for _, obj := range []string{"Account", "Contact", "Opportunity"} {
		setOWD(t, f, obj, "None")
	}
	r, err := convertAs(t, f, caller, records.ConvertRequest{LeadID: conversionLead(t, f, caller), ConvertedStatus: "Qualified", OwnerID: owner})
	if err != nil {
		t.Fatal(err)
	}
	for obj, id := range map[string]string{"Account": r.AccountID, "Contact": r.ContactID, "Opportunity": *r.OpportunityID} {
		assertConversionFields(t, conversionRow(t, f, obj, id), map[string]any{"OwnerId": owner})
	}
	roles := queryAs(t, f, owner, "SELECT ContactId FROM OpportunityContactRole WHERE OpportunityId = '"+*r.OpportunityID+"'").Records
	if len(roles) != 1 || roles[0]["ContactId"] != r.ContactID {
		t.Fatal(roles)
	}
}

func TestConvertMappedDefaults(t *testing.T) {
	f := newWriteFixture(t)
	for _, tc := range []struct {
		company, source, wantName string
		wantSource                any
	}{
		{strings.Repeat("界", 200), "Partner", strings.Repeat("界", 120), "Partner"},
		{"Example", "Seminar - Internal", "Example", nil},
	} {
		t.Run(tc.source, func(t *testing.T) {
			id := mustCreate(t, f, f.user, "Lead", map[string]any{"LastName": "Example", "Company": tc.company, "LeadSource": tc.source})
			r, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: id, ConvertedStatus: "Qualified"})
			if err != nil {
				t.Fatal(err)
			}
			assertConversionFields(t, conversionRow(t, f, "Opportunity", *r.OpportunityID), map[string]any{"Name": tc.wantName, "LeadSource": tc.wantSource})
		})
	}
}

func TestConvertNoOpenStage(t *testing.T) {
	f := newWriteFixture(t)
	conversionSQL(t, f, "UPDATE sc_setup.opportunity_stages SET is_active=false WHERE tenant_id=$1 AND NOT is_closed")
	_, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: conversionLead(t, f, f.user), ConvertedStatus: "Qualified"})
	wantConvertError(t, err, "FIELD_INTEGRITY_EXCEPTION", "No open opportunity stage is available.")
}
