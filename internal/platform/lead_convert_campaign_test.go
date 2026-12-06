package platform

import (
	"testing"

	"salescompel/internal/records"
)

func conversionMember(t *testing.T, f writeFixture, campaign, lead, status string) string {
	t.Helper()
	return mustCreate(t, f, f.user, memberObject, map[string]any{"CampaignId": campaign, "LeadId": lead, "Status": status})
}

func TestConvertMovesMembership(t *testing.T) {
	f := newWriteFixture(t)
	lead := conversionLead(t, f, f.user)
	a, b := ruleCampaign(t, f, ""), ruleCampaign(t, f, "")
	first := conversionMember(t, f, a, lead, "Sent")
	second := conversionMember(t, f, b, lead, "Responded")
	r, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified"})
	if err != nil {
		t.Fatal(err)
	}
	for id, status := range map[string]string{first: "Sent", second: "Responded"} {
		assertConversionFields(t, conversionRow(t, f, memberObject, id), map[string]any{"LeadId": lead, "ContactId": r.ContactID, "LeadOrContactId": r.ContactID, "LeadOrContactOwnerId": f.user, "Type": "Contact", "Status": status, "Email": "lee@example.com"})
	}
	assertConversionFields(t, conversionRow(t, f, "Opportunity", *r.OpportunityID), map[string]any{"CampaignId": b})
	assertConversionFields(t, conversionRow(t, f, "Campaign", b), map[string]any{"NumberOfLeads": 1, "NumberOfConvertedLeads": 1, "NumberOfContacts": 1, "NumberOfOpportunities": 1})
}

func TestConvertSkipsUnreadableCampaign(t *testing.T) {
	f := newWriteFixture(t)
	user := sharingUser(t, f, "campaign-converter", "Standard User")
	lead := conversionLead(t, f, user)
	a, b := ruleCampaign(t, f, ""), ruleCampaign(t, f, "")
	mustChange(t, f, "Campaign", a, map[string]any{"OwnerId": user})
	conversionMember(t, f, a, lead, "Sent")
	hidden := conversionMember(t, f, b, lead, "Responded")
	setOWD(t, f, "Campaign", "None")
	r, err := convertAs(t, f, user, records.ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified"})
	if err != nil {
		t.Fatal(err)
	}
	assertConversionFields(t, conversionRow(t, f, "Opportunity", *r.OpportunityID), map[string]any{"CampaignId": a})
	assertConversionFields(t, conversionRow(t, f, memberObject, hidden), map[string]any{"ContactId": r.ContactID})
}

func TestConvertExistingContactAlreadyMember(t *testing.T) {
	f := newWriteFixture(t)
	lead := conversionLead(t, f, f.user)
	c := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Existing", "AccountId": f.account})
	a := ruleCampaign(t, f, "")
	m := conversionMember(t, f, a, lead, "Sent")
	mustCreate(t, f, f.user, memberObject, map[string]any{"ContactId": c, "CampaignId": a})
	_, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified", AccountID: f.account, ContactID: c})
	if err != nil {
		t.Fatal(err)
	}
	assertConversionFields(t, conversionRow(t, f, memberObject, m), map[string]any{"ContactId": nil, "LeadId": lead, "Type": "Lead"})
	assertConversionFields(t, conversionRow(t, f, "Campaign", a), map[string]any{"NumberOfContacts": 1, "NumberOfConvertedLeads": 1})
}

func TestConvertWithoutOpportunity(t *testing.T) {
	f := newWriteFixture(t)
	lead := conversionLead(t, f, f.user)
	a := ruleCampaign(t, f, "")
	m := conversionMember(t, f, a, lead, "Sent")
	r, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified", DoNotCreateOpportunity: true})
	if err != nil || r.OpportunityID != nil {
		t.Fatal(r, err)
	}
	assertConversionFields(t, conversionRow(t, f, memberObject, m), map[string]any{"ContactId": r.ContactID})
	assertConversionFields(t, conversionRow(t, f, "Campaign", a), map[string]any{"NumberOfOpportunities": 0, "NumberOfConvertedLeads": 1})
}

func TestConvertRollsBackCampaignChanges(t *testing.T) {
	f := newWriteFixture(t)
	lead := conversionLead(t, f, f.user)
	a := ruleCampaign(t, f, "")
	m := conversionMember(t, f, a, lead, "Sent")
	owner := sharingUser(t, f, "inactive-conversion-owner", "Standard User")
	conversionSQL(t, f, "UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1 AND id=$2", owner)
	_, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified", OwnerID: owner})
	wantCode(t, "owner transfer", err, "INVALID_CROSS_REFERENCE_KEY")
	assertConversionFields(t, conversionRow(t, f, memberObject, m), map[string]any{"LeadId": lead, "Type": "Lead", "ContactId": nil})
	assertConversionFields(t, conversionRow(t, f, "Campaign", a), map[string]any{"NumberOfOpportunities": 0, "NumberOfConvertedLeads": 0, "NumberOfContacts": 0, "NumberOfLeads": 1})
}

func TestConvertRacingMemberDelete(t *testing.T) {
	f := newWriteFixture(t)
	lead := conversionLead(t, f, f.user)
	a := ruleCampaign(t, f, "")
	member := conversionMember(t, f, a, lead, "Responded")
	start := make(chan struct{})
	results := make(chan error, 2)
	go func() {
		<-start
		_, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified"})
		results <- err
	}()
	go func() {
		<-start
		results <- deleteAs(t, f, f.user, memberObject, member)
	}()
	close(start)
	for range 2 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	// Either transaction may win. Only a conversion that saw the membership
	// creates an opportunity attributed to this campaign.
	opportunities := f.setupCount("SELECT count(*) FROM public.opportunities WHERE tenant_id=$1 AND campaign_id=$2", a)
	assertConversionFields(t, conversionRow(t, f, "Campaign", a), map[string]any{"NumberOfLeads": 0, "NumberOfConvertedLeads": 0, "NumberOfContacts": 0, "NumberOfResponses": 0, "NumberOfOpportunities": opportunities})
}
