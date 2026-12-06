package platform

import (
	"context"
	"testing"
	"time"
)

const memberObject = "CampaignMember"

func memberLead(t *testing.T, f writeFixture) string {
	t.Helper()
	return mustCreate(t, f, f.user, "Lead", map[string]any{"LastName": "Person", "Company": "Company"})
}
func mustChange(t *testing.T, f writeFixture, obj, id string, d map[string]any) {
	t.Helper()
	if err := updateAs(t, f, f.user, obj, id, d); err != nil {
		t.Fatal(err)
	}
}
func checkMemberStatus(t *testing.T, f writeFixture, id, expected string) {
	t.Helper()
	got := storedText(t, f, "SELECT concat_ws('/',status,has_responded::text,first_responded_date::text) FROM campaign_members WHERE tenant_id=$1 AND id=$2", id)
	if got != expected {
		t.Fatalf("member status = %q, want %q", got, expected)
	}
}
func TestMemberStatusDefaults(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	for _, status := range []string{"", "Nope"} {
		d := map[string]any{"CampaignId": c, "LeadId": memberLead(t, f)}
		if status != "" {
			d["Status"] = status
		}
		id := mustCreate(t, f, f.user, memberObject, d)
		checkMemberStatus(t, f, id, "Sent/false")
		mustChange(t, f, memberObject, id, map[string]any{"Status": "Responded"})
		checkMemberStatus(t, f, id, "Responded/true/"+time.Now().UTC().Format(time.DateOnly))
		label := "Yes" + status
		mustCreate(t, f, f.user, statusObject, map[string]any{"CampaignId": c, "Label": label, "HasResponded": true})
		if _, err := f.s.pool.Exec(t.Context(), "UPDATE campaign_members SET first_responded_date='2020-01-01' WHERE tenant_id=$1 AND id=$2", f.tenant, id); err != nil {
			t.Fatal(err)
		}
		mustChange(t, f, memberObject, id, map[string]any{"Status": label})
		checkMemberStatus(t, f, id, label+"/true/2020-01-01")
		mustChange(t, f, memberObject, id, map[string]any{"Status": "Nope"})
		checkMemberStatus(t, f, id, "Sent/false")
	}
}
func TestMemberRequiresPerson(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	_, err := createAs(t, f, f.user, memberObject, map[string]any{"CampaignId": c})
	wantProblem(t, "missing", err, "REQUIRED_FIELD_MISSING", "Attempted to add a campaign member where either the member id 'null' or the campaign id '"+c[:15]+"' is null.", "")
}
func TestMemberDuplicate(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	for field, id := range map[string]string{"LeadId": memberLead(t, f), "ContactId": mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Contact"})} {
		d := map[string]any{"CampaignId": c, field: id}
		results := make(chan error, 2)
		for range 2 {
			go func() { _, e := createAs(t, f, f.user, memberObject, d); results <- e }()
		}
		a, b := <-results, <-results
		if a != nil {
			a, b = b, a
		}
		if a != nil {
			t.Fatal(a)
		}
		wantProblem(t, "duplicate", b, "DUPLICATE_VALUE", "Already a campaign member.", "")
	}
}
func TestMemberBothIds(t *testing.T) {
	f := newWriteFixture(t)
	peer := f.newUser("member-peer", "Standard User")
	c := ruleCampaign(t, f, "")
	lead := memberLead(t, f)
	contact := mustCreate(t, f, peer.user, "Contact", map[string]any{"LastName": "Contact"})
	d := map[string]any{"CampaignId": c, "LeadId": lead, "ContactId": contact}
	_, err := createAs(t, f, f.user, memberObject, d)
	wantCode(t, "unrelated", err, integrityError)
	if _, err := f.s.pool.Exec(t.Context(), "UPDATE leads SET is_converted=true,converted_contact_id=$3 WHERE tenant_id=$1 AND id=$2", f.tenant, lead, contact); err != nil {
		t.Fatal(err)
	}
	setOWD(t, f, "Lead", "None")
	mustCreate(t, f, peer.user, memberObject, d)
	checkCampaignTotals(t, f, c, "1/1/1/0/0/0/0.00/0.00")
}
func TestMemberReferencesCreateOnly(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	l := memberLead(t, f)
	id := mustCreate(t, f, f.user, memberObject, map[string]any{"CampaignId": c, "LeadId": l})
	err := updateAs(t, f, f.user, memberObject, id, map[string]any{"LeadId": l})
	wantProblem(t, "update", err, "INVALID_FIELD_FOR_INSERT_UPDATE", "Unable to create/update fields: LeadId. Please check the security settings of this field and verify that it is read/write for your profile or permission set.", "LeadId")
}
func TestStatusRespondedChangeRefreshesMembers(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	id := mustCreate(t, f, f.user, memberObject, map[string]any{"CampaignId": c, "LeadId": memberLead(t, f)})
	sid := ruleStatus(t, f, c, "Sent")
	mustChange(t, f, statusObject, sid, map[string]any{"HasResponded": true})
	checkMemberStatus(t, f, id, "Sent/true/"+time.Now().UTC().Format(time.DateOnly))
	mustChange(t, f, statusObject, sid, map[string]any{"HasResponded": false})
	checkMemberStatus(t, f, id, "Sent/false")
}

func TestMemberPersonCopies(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	lead := memberLead(t, f)
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Smith"})
	account := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Acme"})
	check := func(id, want string) {
		t.Helper()
		got := storedText(t, f, "SELECT concat_ws('/',type,name,email,company_or_account,lead_or_contact_id) FROM campaign_members WHERE tenant_id=$1 AND id=$2", id)
		if got != want {
			t.Fatalf("copy = %s, want %s", got, want)
		}
	}
	lm := mustCreate(t, f, f.user, memberObject, map[string]any{"CampaignId": c, "LeadId": lead})
	check(lm, "Lead/Person/Company/"+lead)
	mustChange(t, f, "Lead", lead, map[string]any{"Email": "lead@example.test"})
	check(lm, "Lead/Person/lead@example.test/Company/"+lead)
	cm := mustCreate(t, f, f.user, memberObject, map[string]any{"CampaignId": c, "ContactId": contact})
	check(cm, "Contact/Smith/"+contact)
	mustChange(t, f, "Contact", contact, map[string]any{"AccountId": account})
	check(cm, "Contact/Smith/Acme/"+contact)
	mustChange(t, f, "Account", account, map[string]any{"Name": "Renamed"})
	check(cm, "Contact/Smith/Acme/"+contact)
}

func TestMemberMissingAndHiddenCampaign(t *testing.T) {
	f := newWriteFixture(t)
	peer := f.newUser("member-campaign-peer", "Standard User")
	lead := mustCreate(t, f, peer.user, "Lead", map[string]any{"LastName": "Peer", "Company": "Acme"})
	hidden := ruleCampaign(t, f, "")
	missing := ruleCampaign(t, f, "")
	if err := deleteAs(t, f, f.user, "Campaign", missing); err != nil {
		t.Fatal(err)
	}
	setOWD(t, f, "Campaign", "None")
	for _, id := range []string{hidden, missing} {
		_, err := createAs(t, f, peer.user, memberObject, map[string]any{"CampaignId": id, "LeadId": lead})
		wantProblem(t, "unavailable campaign", err, "INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced", "")
	}
}

func TestMemberAccountTransfer(t *testing.T) {
	f := newWriteFixture(t)
	peer := f.newUser("member-owner", "Standard User")
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Smith", "AccountId": f.account})
	member := mustCreate(t, f, f.user, memberObject, map[string]any{"CampaignId": ruleCampaign(t, f, ""), "ContactId": contact})
	mustChange(t, f, "Account", f.account, map[string]any{"OwnerId": peer.user})
	wantStored(t, f, "member owner", "SELECT lead_or_contact_owner_id FROM campaign_members WHERE tenant_id=$1 AND id=$2", member, peer.user)
}

func TestMemberUnchangedCopies(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	for _, person := range []string{"Lead", "Contact"} {
		d := map[string]any{"LastName": "Smith"}
		if person == "Lead" {
			d["Company"] = "Acme"
		}
		id := mustCreate(t, f, f.user, person, d)
		member := mustCreate(t, f, f.user, memberObject, map[string]any{"CampaignId": c, person + "Id": id})
		const version = "SELECT xmin::text FROM campaign_members WHERE tenant_id=$1 AND id=$2"
		before := storedText(t, f, version, member)
		mustChange(t, f, person, id, map[string]any{"LastName": "Smith"})
		wantStored(t, f, person+" unchanged copies", version, member, before)
	}
}

func TestMemberSharesStatusLock(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	lead := memberLead(t, f)
	ctx := context.Background()
	lock, err := f.s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(ctx)
	if _, err := lock.Exec(ctx, "SELECT pg_advisory_xact_lock_shared(hashtextextended('campaign statuses:' || $1::text || ':' || $2::text,0))", f.tenant, c); err != nil {
		t.Fatal(err)
	}
	err = as(t, f, f.user, func(s *Store, p Principal) error {
		if _, err := s.tx.Exec(ctx, "SET LOCAL lock_timeout='1s'"); err != nil {
			return err
		}
		_, err := s.recordTx(p).Create(ctx, memberObject, map[string]any{"CampaignId": c, "LeadId": lead})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
