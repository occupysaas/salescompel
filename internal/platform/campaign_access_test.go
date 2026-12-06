package platform

import (
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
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
	const attachLead = "UPDATE campaign_members SET lead_id=$1 WHERE tenant_id=$2 AND id=$3"
	_, err := f.s.pool.Exec(t.Context(), attachLead, lead, f.tenant, visible)
	var duplicate *pgconn.PgError
	if !errors.As(err, &duplicate) || duplicate.Code != "23505" || duplicate.ConstraintName != "campaign_members_lead" {
		t.Fatalf("expected duplicate campaign lead: %v", err)
	}
	otherLead := memberLead(t, f)
	if _, err := f.s.pool.Exec(t.Context(), attachLead, otherLead, f.tenant, visible); err != nil {
		t.Fatal(err)
	}
	if code, body := peer.do("GET", "sobjects/CampaignMember/"+visible, "", false); code != 200 {
		t.Fatal("converted member follows readable contact", code, body)
	}
	setOWD(t, f, "Campaign", "Read")
	const denied = "INSUFFICIENT_ACCESS_OR_READONLY"
	wantCode(t, "member update without campaign edit", updateAs(t, f, peer.user, "CampaignMember", visible, map[string]any{"Status": "Sent"}), denied)
	wantCode(t, "member delete without campaign edit", deleteAs(t, f, peer.user, "CampaignMember", visible), denied)
	_, e := createAs(t, f, peer.user, "CampaignMemberStatus", map[string]any{"CampaignId": campaign, "Label": "Other"})
	wantCode(t, "status create without campaign edit", e, denied)
	setOWD(t, f, "Campaign", "Edit")
	if e := updateAs(t, f, peer.user, "CampaignMember", visible, map[string]any{"Status": "Sent"}); e != nil {
		t.Fatal("member update with campaign edit:", e)
	}
	if _, e := createAs(t, f, peer.user, "CampaignMemberStatus", map[string]any{"CampaignId": campaign, "Label": "Other"}); e != nil {
		t.Fatal("status create with campaign edit:", e)
	}
	if e := deleteAs(t, f, peer.user, "CampaignMember", visible); e != nil {
		t.Fatal("member delete with campaign edit:", e)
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
	wantCode(t, "status update without campaign edit", updateAs(t, f, peer.user, "CampaignMemberStatus", status, map[string]any{"Label": "Invited"}), "INSUFFICIENT_ACCESS_OR_READONLY")
	setOWD(t, f, "Campaign", "Edit")
	if e := updateAs(t, f, peer.user, "CampaignMemberStatus", status, map[string]any{"Label": "Invited"}); e != nil {
		t.Fatal("status update with campaign edit:", e)
	}
}
