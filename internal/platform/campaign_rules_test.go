package platform

import (
	"context"
	"testing"
)

const statusObject = "CampaignMemberStatus"

func ruleCampaign(t *testing.T, f writeFixture, parent string) string {
	t.Helper()
	d := map[string]any{"Name": "Campaign"}
	if parent != "" {
		d["ParentId"] = parent
	}
	return mustCreate(t, f, f.user, "Campaign", d)
}

func ruleStatus(t *testing.T, f writeFixture, c, label string) string {
	t.Helper()
	return storedText(t, f, "SELECT id FROM campaign_member_statuses WHERE tenant_id=$1 AND campaign_id=$2 AND label=$3", c, label)
}

func TestCampaignCreateSeedsStatuses(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	if got := storedText(t, f, "SELECT type||' '||status||' '||is_active||' '||owner_id FROM campaigns WHERE tenant_id=$1 AND id=$2", c); got != "Advertisement Planned false "+f.user {
		t.Fatal(got)
	}
	if got := storedText(t, f, "SELECT string_agg(label||' '||sort_order||' '||is_default||' '||has_responded, ',' ORDER BY sort_order) FROM campaign_member_statuses WHERE tenant_id=$1 AND campaign_id=$2", c); got != "Sent 1 true false,Responded 2 false true" {
		t.Fatal(got)
	}
}

func TestCampaignHierarchy(t *testing.T) {
	f := newWriteFixture(t)
	root := ruleCampaign(t, f, "")
	child := ruleCampaign(t, f, root)
	for _, p := range []string{root, child} {
		err := updateAs(t, f, f.user, "Campaign", root, map[string]any{"ParentId": p})
		wantProblem(t, "cycle", err, integrityError, "Campaign hierarchy cannot contain a cycle", "ParentId")
	}
	tail := child
	for range 3 {
		tail = ruleCampaign(t, f, tail)
	}
	_, err := createAs(t, f, f.user, "Campaign", map[string]any{"Name": "Sixth", "ParentId": tail})
	wantProblem(t, "depth", err, integrityError, "Campaign hierarchy cannot exceed five levels", "ParentId")
	other := ruleCampaign(t, f, "")
	err = updateAs(t, f, f.user, "Campaign", root, map[string]any{"ParentId": other})
	wantProblem(t, "subtree depth", err, integrityError, "Campaign hierarchy cannot exceed five levels", "ParentId")
	if err := deleteAs(t, f, f.user, "Campaign", root); err != nil {
		t.Fatal(err)
	}
	if got := storedText(t, f, "SELECT (parent_id IS NULL)::text FROM campaigns WHERE tenant_id=$1 AND id=$2", child); got != "true" {
		t.Fatal(got)
	}
}

func TestStatusLabelUnique(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	for _, label := range []string{"Sent", "sent"} {
		_, err := createAs(t, f, f.user, statusObject, map[string]any{"Label": label, "CampaignId": c})
		wantProblem(t, label, err, integrityError, "Name already exists. Enter a unique name.: Member Status", "Label")
	}
}

func TestStatusDefaultMoves(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	id := ruleStatus(t, f, c, "Responded")
	if err := updateAs(t, f, f.user, statusObject, id, map[string]any{"IsDefault": true}); err != nil {
		t.Fatal(err)
	}
	if got := storedText(t, f, "SELECT string_agg(label,',') FROM campaign_member_statuses WHERE tenant_id=$1 AND campaign_id=$2 AND is_default", c); got != "Responded" {
		t.Fatal(got)
	}
	err := updateAs(t, f, f.user, statusObject, id, map[string]any{"IsDefault": false})
	wantProblem(t, "clear", err, "FIELD_NOT_UPDATABLE", "You must have a default campaign member status. Set another status as the default and try again.", "")
}

func ruleMember(t *testing.T, f writeFixture, c string) {
	t.Helper()
	lead := mustCreate(t, f, f.user, "Lead", map[string]any{"LastName": "Test", "Company": "Test"})
	mustCreate(t, f, f.user, "CampaignMember", map[string]any{"LeadId": lead, "CampaignId": c, "Status": "Responded"})
}

func TestStatusDeleteRefused(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	ruleMember(t, f, c)
	for label, msg := range map[string]string{"Sent": "We couldn't delete the selected campaign member status because it's the default. Select a new default status first.", "Responded": "We couldn't delete the selected campaign member status because it's assigned to members of this campaign. Change those members' statuses first."} {
		err := deleteAs(t, f, f.user, statusObject, ruleStatus(t, f, c, label))
		wantProblem(t, label, err, "DELETE_FAILED", msg, "")
	}
}

func TestStatusRenameInUseRefused(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	ruleMember(t, f, c)
	err := updateAs(t, f, f.user, statusObject, ruleStatus(t, f, c, "Responded"), map[string]any{"Label": "Yes"})
	wantProblem(t, "rename", err, integrityError, "Can’t rename a status assigned to a campaign member. Assign members another status and try again.: Member Status", "Label")
	if err := updateAs(t, f, f.user, statusObject, ruleStatus(t, f, c, "Sent"), map[string]any{"Label": "New"}); err != nil {
		t.Fatal(err)
	}
}

func TestStatusSortOrderDefaults(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	id := mustCreate(t, f, f.user, statusObject, map[string]any{"CampaignId": c, "Label": "New"})
	if got := storedText(t, f, "SELECT sort_order::text FROM campaign_member_statuses WHERE tenant_id=$1 AND id=$2", id); got != "3" {
		t.Fatal(got)
	}
}

func TestStatusCampaignCreateOnly(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	err := updateAs(t, f, f.user, statusObject, ruleStatus(t, f, c, "Sent"), map[string]any{"CampaignId": c})
	wantCode(t, "CampaignId", err, "INVALID_FIELD_FOR_INSERT_UPDATE")
}

func TestStatusConcurrentDefaults(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	third := mustCreate(t, f, f.user, statusObject, map[string]any{"CampaignId": c, "Label": "Third"})
	ready := make(chan struct{}, 2)
	start := make(chan struct{})
	result := make(chan error, 2)
	for _, id := range []string{third, ruleStatus(t, f, c, "Responded")} {
		go func() {
			result <- as(t, f, f.user, func(s *Store, p Principal) error {
				ready <- struct{}{}
				<-start
				return s.recordTx(p).Update(context.Background(), statusObject, id, map[string]any{"IsDefault": true})
			})
		}()
	}
	<-ready
	<-ready
	close(start)
	for range 2 {
		if err := <-result; err != nil {
			t.Error(err)
		}
	}
	if got := storedText(t, f, "SELECT string_agg(label,',') FROM campaign_member_statuses WHERE tenant_id=$1 AND campaign_id=$2 AND is_default", c); got != "Third" && got != "Responded" {
		t.Fatal(got)
	}
}

func TestStatusCreateDefaultAndRename(t *testing.T) {
	f := newWriteFixture(t)
	c := ruleCampaign(t, f, "")
	id := mustCreate(t, f, f.user, statusObject, map[string]any{"CampaignId": c, "Label": "Registered", "IsDefault": true})
	const defaults = "SELECT string_agg(label,',') FROM campaign_member_statuses WHERE tenant_id=$1 AND campaign_id=$2 AND is_default"
	wantStored(t, f, "new default", defaults, c, "Registered")
	mustChange(t, f, statusObject, id, map[string]any{"Label": "Attending"})
	wantStored(t, f, "renamed default", defaults, c, "Attending")
	old := ruleStatus(t, f, c, "Sent")
	if err := deleteAs(t, f, f.user, statusObject, old); err != nil {
		t.Fatal(err)
	}
	if got := f.setupCount("SELECT count(*) FROM campaign_member_statuses WHERE tenant_id=$1 AND id=$2", old); got != 0 {
		t.Fatal(got)
	}
}

func TestStatusNullSortOrder(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, statusObject, map[string]any{"CampaignId": ruleCampaign(t, f, ""), "Label": "Next", "IsDefault": true, "SortOrder": nil})
	wantStored(t, f, "null sort order", "SELECT coalesce(sort_order::text,'null') FROM campaign_member_statuses WHERE tenant_id=$1 AND id=$2", id, "3")
}
