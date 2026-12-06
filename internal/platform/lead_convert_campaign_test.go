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

func TestConvertedCampaignMemberLifecycle(t *testing.T) {
	f := newWriteFixture(t)
	lead := conversionLead(t, f, f.user)
	a := ruleCampaign(t, f, "")
	member := conversionMember(t, f, a, lead, "Responded")
	owner := sharingUser(t, f, "new-campaign-owner", "Standard User")
	r, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified", OwnerID: owner})
	if err != nil {
		t.Fatal(err)
	}
	assertConversionFields(t, conversionRow(t, f, memberObject, member), map[string]any{"LeadOrContactOwnerId": owner})
	t.Run("lead-only create", func(t *testing.T) {
		_, err := createAs(t, f, f.user, memberObject, map[string]any{"CampaignId": ruleCampaign(t, f, ""), "LeadId": lead})
		wantConvertError(t, err, "CANNOT_UPDATE_CONVERTED_LEAD", "cannot reference converted lead")
	})
	if err := deleteAs(t, f, f.user, "Lead", lead); err != nil {
		t.Fatal(err)
	}
	assertConversionFields(t, conversionRow(t, f, memberObject, member), map[string]any{"LeadId": nil, "ContactId": r.ContactID, "Type": "Contact", "LeadOrContactId": r.ContactID})
	assertConversionFields(t, conversionRow(t, f, "Campaign", a), map[string]any{"NumberOfLeads": 0, "NumberOfConvertedLeads": 0, "NumberOfContacts": 1, "NumberOfResponses": 1})
}

func TestConversionCampaignDateTie(t *testing.T) {
	f := newWriteFixture(t)
	lead := conversionLead(t, f, f.user)
	a, b := ruleCampaign(t, f, ""), ruleCampaign(t, f, "")
	x, y := conversionMember(t, f, a, lead, "Sent"), conversionMember(t, f, b, lead, "Sent")
	conversionSQL(t, f, "UPDATE public.campaign_members SET created_date='2020-01-01' WHERE tenant_id=$1 AND lead_id=$2", lead)
	// Give the earlier insert the higher id. Numeric suffixes order the
	// same way under the database's locale and bytewise collations.
	conversionSQL(t, f, "UPDATE public.campaign_members SET id='00v000000000002AAA' WHERE tenant_id=$1 AND id=$2", x)
	conversionSQL(t, f, "UPDATE public.campaign_members SET id='00v000000000001AAA' WHERE tenant_id=$1 AND id=$2", y)
	r, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified"})
	if err != nil {
		t.Fatal(err)
	}
	assertConversionFields(t, conversionRow(t, f, "Opportunity", *r.OpportunityID), map[string]any{"CampaignId": a})
}

func TestConversionAttributesCampaignWithHiddenField(t *testing.T) {
	f := newWriteFixture(t)
	user := sharingUser(t, f, "custom-campaign-converter", "Standard User")
	lead := conversionLead(t, f, user)
	campaign := ruleCampaign(t, f, "")
	conversionMember(t, f, campaign, lead, "Sent")
	// Customize this tenant's converter profile while retaining its conversion grants.
	conversionSQL(t, f, "UPDATE sc_setup.profiles SET name='Campaign Converter' WHERE tenant_id=$1 AND name='Standard User'")
	conversionSQL(t, f, "DELETE FROM sc_setup.field_permissions WHERE tenant_id=$1 AND field='Opportunity.CampaignId' AND parent_id=(SELECT permission_set_id FROM sc_setup.profiles WHERE tenant_id=$1 AND name='Campaign Converter')")
	r, err := convertAs(t, f, user, records.ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified"})
	if err != nil {
		t.Fatal(err)
	}
	assertConversionFields(t, conversionRow(t, f, "Opportunity", *r.OpportunityID), map[string]any{"CampaignId": campaign})
}

func TestMemberCreatedDateWithinTransaction(t *testing.T) {
	f := newWriteFixture(t)
	lead := conversionLead(t, f, f.user)
	a, b := ruleCampaign(t, f, ""), ruleCampaign(t, f, "")
	err := as(t, f, f.user, func(s *Store, p Principal) error {
		tx := s.recordTx(p)
		first, err := tx.Create(t.Context(), memberObject, map[string]any{"CampaignId": a, "LeadId": lead})
		if err != nil {
			return err
		}
		second, err := tx.Create(t.Context(), memberObject, map[string]any{"CampaignId": b, "LeadId": lead})
		if err != nil {
			return err
		}
		var ordered bool
		err = s.tx.QueryRow(t.Context(), "SELECT x.created_date < y.created_date FROM public.campaign_members x JOIN public.campaign_members y USING(tenant_id) WHERE x.tenant_id=$1 AND x.id=$2 AND y.id=$3", f.tenant, first, second).Scan(&ordered)
		if err == nil && !ordered {
			t.Error("successive memberships did not advance CreatedDate")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestConversionCompatibleWithContactForeignKeyLock(t *testing.T) {
	f := newWriteFixture(t)
	lead := conversionLead(t, f, f.user)
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Existing", "AccountId": f.account})
	ctx := t.Context()
	tx, err := f.s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT id FROM public.contacts WHERE tenant_id=$1 AND id=$2 FOR KEY SHARE", f.tenant, contact); err != nil {
		t.Fatal(err)
	}
	err = as(t, f, f.user, func(s *Store, p Principal) error {
		if _, err := s.tx.Exec(ctx, "SET LOCAL lock_timeout='1s'"); err != nil {
			return err
		}
		_, err := s.recordTx(p).ConvertLead(ctx, records.ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified", AccountID: f.account, ContactID: contact, DoNotCreateOpportunity: true})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
