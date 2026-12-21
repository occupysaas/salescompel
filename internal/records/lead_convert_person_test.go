package records

import (
	"errors"
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

func convertPersonFixture(b *binDB, lead, account, contact string) (ConvertResult, error) {
	sys := b.p.Perms.System()
	sys.ConvertLeads = true
	b.p.Perms = policy.Union(policy.PermissionSet{System: sys})
	var r ConvertResult
	err := b.binTx(b.p, func(tx *Tx) error {
		tx.execution = policy.ExecutionContext{Principal: b.p, APIVersion: "65.0", SharingMode: "tenant", PrivilegeMode: "user"}
		var e error
		r, e = tx.ConvertLead(b.ctx, ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified", AccountID: account, ContactID: contact})
		return e
	})
	return r, err
}

func TestConvertLeadToPersonAccount(t *testing.T) {
	b, _ := personFixture(t, "")
	b.customObjects(nil, []metadata.FieldInput{{Object: "Lead", Name: "Tier__c", Label: "Tier", Type: "Text", Length: 40}})
	lead := b.create("Lead", map[string]any{"FirstName": "Jo", "LastName": "Lee", "Salutation": "Dr.", "Email": "jo@example.org", "Phone": "123", "MobilePhone": "456", "Title": "Director", "Street": "Main", "City": "Boston", "State": "MA", "PostalCode": "02110", "Country": "US", "Tier__c": "gold"})
	campaign := b.create("Campaign", map[string]any{"Name": "Spring"})
	member := b.create("CampaignMember", map[string]any{"CampaignId": campaign, "LeadId": lead})
	task := b.create("Task", map[string]any{"Subject": "Call", "WhoId": lead})
	r, err := convertPersonFixture(b, lead, "", "")
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"FirstName": "Jo", "LastName": "Lee", "Salutation": "Dr.", "PersonEmail": "jo@example.org", "Phone": "123", "PersonMobilePhone": "456", "PersonTitle": "Director", "PersonMailingStreet": "Main", "PersonMailingCity": "Boston", "PersonMailingState": "MA", "PersonMailingPostalCode": "02110", "PersonMailingCountry": "US", "Tier__pc": "gold", "PersonContactId": r.ContactID, "IsPersonAccount": "true"} {
		if got := b.stored("Account", k, r.AccountID); got != v {
			t.Errorf("%s=%q want %q", k, got, v)
		}
	}
	if b.stored("Lead", "ConvertedContactId", lead) != r.ContactID || b.stored("Lead", "ConvertedAccountId", lead) != r.AccountID || b.stored("CampaignMember", "ContactId", member) != r.ContactID || b.stored("Task", "WhoId", task) != r.ContactID {
		t.Fatal("conversion links", r)
	}
}

func TestConvertLeadWithCompanyStaysBusiness(t *testing.T) {
	b, _ := personFixture(t, "")
	lead := b.create("Lead", map[string]any{"LastName": "Lee", "Company": "Shop"})
	r, err := convertPersonFixture(b, lead, "", "")
	if err != nil || b.stored("Account", "IsPersonAccount", r.AccountID) != "false" || b.stored("Contact", "AccountId", r.ContactID) != r.AccountID {
		t.Fatal(r, err)
	}
	blank := b.create("Lead", map[string]any{"LastName": "Lee", "Company": "   "})
	next, err := convertPersonFixture(b, blank, r.AccountID, "")
	if err != nil || b.stored("Contact", "AccountId", next.ContactID) != r.AccountID {
		t.Fatal(next, err)
	}
}

func TestConvertLeadIntoExistingPersonAccount(t *testing.T) {
	b, d := personFixture(t, "")
	a := b.create("Account", d)
	lead := b.create("Lead", map[string]any{"LastName": "Lee", "Company": "Shop"})
	other := b.create("Contact", map[string]any{"LastName": "Other"})
	if _, err := convertPersonFixture(b, lead, a, other); err == nil {
		t.Fatal("accepted unrelated contact")
	}
	r, err := convertPersonFixture(b, lead, a, "")
	if err != nil || r.ContactID != b.stored("Account", "PersonContactId", a) || b.count("select count(*) from contacts where tenant_id=$1 and account_id=$2", a) != 1 {
		t.Fatal(r, err)
	}
}

func TestConvertLeadPersonWithoutSetting(t *testing.T) {
	b := ruleFixture(t)
	err := b.attempt(func(db database) error {
		_, e := create(b.ctx, db, b.p, "Lead", map[string]any{"LastName": "Lee"})
		return e
	})
	var api *APIError
	if !errors.As(err, &api) || api.Code != "REQUIRED_FIELD_MISSING" {
		t.Fatal(err)
	}
}
