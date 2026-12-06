package platform

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCampaignMemberTwoParentAccess(t *testing.T) {
	f := newWriteFixture(t)
	peer := f.newUser("campaign-peer", "Standard User")
	campaign := mustCreate(t, f, f.user, "Campaign", map[string]any{"Name": "Conference", "ExpectedResponse": "15.25", "NumberSent": "50"})
	lead := mustCreate(t, f, f.user, "Lead", map[string]any{"LastName": "Hidden", "Company": "Acme"})
	contact := mustCreate(t, f, peer.user, "Contact", map[string]any{"LastName": "Visible"})
	hidden := mustCreate(t, f, f.user, "CampaignMember", map[string]any{"CampaignId": campaign, "LeadId": lead})
	visible := mustCreate(t, f, f.user, "CampaignMember", map[string]any{"CampaignId": campaign, "ContactId": contact})
	if _, err := f.s.pool.Exec(t.Context(), "UPDATE campaign_members SET email='hidden@example.test' WHERE tenant_id=$1 AND id=$2", f.tenant, hidden); err != nil {
		t.Fatal(err)
	}
	setOWD(t, f, "Lead", "None")
	for _, q := range []string{"SELECT Id FROM CampaignMember", "SELECT Id,(SELECT Id FROM CampaignMembers) FROM Campaign"} {
		raw, err := json.Marshal(queryAs(t, f, peer.user, q))
		if err != nil || strings.Contains(string(raw), hidden) || !strings.Contains(string(raw), visible) {
			t.Fatalf("%s: %s %v", q, raw, err)
		}
	}
	for q, want := range map[string]int{"SELECT COUNT() FROM CampaignMember": 1, "SELECT Id FROM CampaignMember WHERE Email='hidden@example.test'": 0} {
		if got := queryAs(t, f, peer.user, q).TotalSize; got != want {
			t.Fatalf("%s: %d", q, got)
		}
	}
	code, body := peer.do("GET", "sobjects/CampaignMember/"+hidden, "", false)
	raw, _ := json.Marshal(body)
	if code != 404 || !strings.Contains(string(raw), "NOT_FOUND") {
		t.Fatal(code, body)
	}
	if _, err := f.s.pool.Exec(t.Context(), "UPDATE campaign_members SET lead_id=$1 WHERE tenant_id=$2 AND id=$3", lead, f.tenant, visible); err != nil {
		t.Fatal(err)
	}
	if code, body := peer.do("GET", "sobjects/CampaignMember/"+visible, "", false); code != 200 {
		t.Fatal("converted member follows readable contact", code, body)
	}
	setOWD(t, f, "Campaign", "Read")
	if e := updateAs(t, f, peer.user, "CampaignMember", visible, map[string]any{"Status": "Sent"}); e == nil {
		t.Fatal("updated member without campaign edit")
	}
	if e := deleteAs(t, f, peer.user, "CampaignMember", visible); e == nil {
		t.Fatal("deleted member without campaign edit")
	}
	if _, e := createAs(t, f, peer.user, "CampaignMemberStatus", map[string]any{"CampaignId": campaign, "Label": "Other"}); e == nil {
		t.Fatal("created status without campaign edit")
	}
}

func TestCampaignMemberStatusFollowsCampaign(t *testing.T) {
	f := newWriteFixture(t)
	peer := f.newUser("status-peer", "Standard User")
	campaign := mustCreate(t, f, f.user, "Campaign", map[string]any{"Name": "Conference"})
	status := mustCreate(t, f, f.user, "CampaignMemberStatus", map[string]any{"CampaignId": campaign, "Label": "Registered"})
	setOWD(t, f, "Campaign", "None")
	if got := queryAs(t, f, peer.user, "SELECT Id FROM CampaignMemberStatus").TotalSize; got != 0 {
		t.Fatal(got)
	}
	setOWD(t, f, "Campaign", "Read")
	if e := updateAs(t, f, peer.user, "CampaignMemberStatus", status, map[string]any{"Label": "Invited"}); e == nil {
		t.Fatal("updated status without campaign edit")
	}
}
