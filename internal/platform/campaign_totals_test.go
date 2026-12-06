package platform

import "testing"

func checkCampaignTotals(t *testing.T, f writeFixture, c, want string) {
	t.Helper()
	got := storedText(t, f, `SELECT concat_ws('/',number_of_leads,number_of_converted_leads,number_of_contacts,number_of_responses,
 number_of_opportunities,number_of_won_opportunities,amount_all_opportunities::numeric(18,2),amount_won_opportunities::numeric(18,2))
 FROM campaigns WHERE tenant_id=$1 AND id=$2`, c)
	if got != want {
		t.Errorf("totals %s, want %s", got, want)
	}
}
func TestCampaignTotals(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	other := ruleCampaign(t, f, "")
	lead := memberLead(t, f)
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Contact"})
	member := func(field, id string) string {
		return mustCreate(t, f, f.user, memberObject, map[string]any{"CampaignId": c, field: id})
	}
	remove := func(object, id string) {
		if err := deleteAs(t, f, f.user, object, id); err != nil {
			t.Fatal(err)
		}
	}
	var lm, cm, opp string
	for _, step := range []struct {
		name string
		run  func()
		want string
	}{
		{"lead member", func() { lm = member("LeadId", lead) }, "1/0/0/0/0/0/0.00/0.00"},
		{"member responds", func() { mustChange(t, f, memberObject, lm, map[string]any{"Status": "Responded"}) }, "1/0/0/1/0/0/0.00/0.00"},
		{"status changes", func() {
			mustChange(t, f, statusObject, ruleStatus(t, f, c, "Responded"), map[string]any{"HasResponded": false})
		}, "1/0/0/0/0/0/0.00/0.00"},
		{"contact member", func() { cm = member("ContactId", contact) }, "1/0/1/0/0/0/0.00/0.00"},
		{"remove member", func() { remove(memberObject, cm) }, "1/0/0/0/0/0/0.00/0.00"},
		{"remove lead", func() { remove("Lead", lead) }, "0/0/0/0/0/0/0.00/0.00"},
		{"contact cascade", func() { member("ContactId", contact); remove("Contact", contact) }, "0/0/0/0/0/0/0.00/0.00"},
		{"null amount", func() { d := opportunityData(); d["CampaignId"] = c; opp = mustCreate(t, f, f.user, "Opportunity", d) }, "0/0/0/0/1/0/0.00/0.00"},
		{"amount", func() { opportunityUpdate(t, f, opp, map[string]any{"Amount": "24.61"}) }, "0/0/0/0/1/0/24.61/0.00"},
		{"won", func() { opportunityUpdate(t, f, opp, map[string]any{"StageName": "Closed Won"}) }, "0/0/0/0/1/1/24.61/24.61"},
		{"move", func() {
			opportunityUpdate(t, f, opp, map[string]any{"CampaignId": other})
			checkCampaignTotals(t, f, other, "0/0/0/0/1/1/24.61/24.61")
		}, "0/0/0/0/0/0/0.00/0.00"},
		{"delete opportunity", func() { remove("Opportunity", opp); checkCampaignTotals(t, f, other, "0/0/0/0/0/0/0.00/0.00") }, "0/0/0/0/0/0/0.00/0.00"},
	} {
		t.Run(step.name, func(t *testing.T) { step.run(); checkCampaignTotals(t, f, c, step.want) })
	}
}
func TestCampaignTotalsConcurrent(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	start := make(chan struct{})
	results := make(chan error, 20)
	for range 20 {
		lead := memberLead(t, f)
		go func() {
			<-start
			_, err := createAs(t, f, f.user, memberObject, map[string]any{"CampaignId": c, "LeadId": lead})
			results <- err
		}()
	}
	close(start)
	for range 20 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	d := opportunityData()
	d["CampaignId"] = c
	opp := mustCreate(t, f, f.user, "Opportunity", d)
	status := ruleStatus(t, f, c, "Sent")
	go func() { results <- updateAs(t, f, f.user, statusObject, status, map[string]any{"HasResponded": true}) }()
	go func() { results <- updateAs(t, f, f.user, "Opportunity", opp, map[string]any{"Amount": "32.19"}) }()
	for range 2 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	checkCampaignTotals(t, f, c, "20/0/0/20/1/0/32.19/0.00")
	got := storedText(t, f, "SELECT concat_ws('/',count(*),count(*) FILTER (WHERE has_responded)) FROM campaign_members WHERE tenant_id=$1 AND campaign_id=$2", c)
	if got != "20/20" {
		t.Fatal(got)
	}
}
func TestTotalsNotWritable(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	wantCode(t, "total", updateAs(t, f, f.user, "Campaign", c, map[string]any{"NumberOfLeads": 4}), "INVALID_FIELD_FOR_INSERT_UPDATE")
}

func TestCampaignTotalsIgnoreSharing(t *testing.T) {
	f := newWriteFixture(t)
	peer := f.newUser("total-peer", "Standard User")
	c := ruleCampaign(t, f, "")
	ruleMember(t, f, c)
	setOWD(t, f, "Lead", "None")
	if got := queryAs(t, f, peer.user, "SELECT Id FROM CampaignMember").TotalSize; got != 0 {
		t.Fatal(got)
	}
	d := opportunityData()
	d["CampaignId"] = c
	mustCreate(t, f, peer.user, "Opportunity", d)
	checkCampaignTotals(t, f, c, "1/0/0/1/1/0/0.00/0.00")
}

func TestCampaignTotalsFromLines(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	shop := newLineShop(t, f)
	opportunityUpdate(t, f, shop.opportunity, map[string]any{"CampaignId": c, "StageName": "Closed Won"})
	newLineItem(t, f, shop.opportunity, shop.entry, "Quantity", "1", "UnitPrice", "7")
	line := newLineItem(t, f, shop.opportunity, shop.entry, "Quantity", "2", "UnitPrice", "12.50")
	checkCampaignTotals(t, f, c, "0/0/0/0/1/1/32.00/32.00")
	if err := deleteAs(t, f, f.user, "OpportunityLineItem", line); err != nil {
		t.Fatal(err)
	}
	checkCampaignTotals(t, f, c, "0/0/0/0/1/1/7.00/7.00")
}
