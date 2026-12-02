package platform

import (
	"context"
	"testing"
)

func assertOpportunityHistoryActor(t *testing.T, f readFixture, id string, actor any, count int) {
	t.Helper()
	code, body := f.query("SELECT CreatedById FROM OpportunityHistory WHERE OpportunityId = '" + id + "'")
	if code != 200 {
		t.Fatal(code, body)
	}
	rows := body.(map[string]any)["records"].([]any)
	if len(rows) != count {
		t.Fatal("history count", len(rows), count)
	}
	for _, entry := range rows {
		row := entry.(map[string]any)
		value, present := row["CreatedById"]
		if !present || value != actor {
			t.Fatalf("history actor: got %v (present %v), want %v", value, present, actor)
		}
	}
}

func TestOpportunityHistoryProvisionedActor(t *testing.T) {
	f := newWriteFixture(t)
	const token = "opportunity-provisioned-history-token"
	if err := f.s.Provision(context.Background(), token, Principal{Tenant: f.tenant, User: "005000000000001AAA", Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	static := f.readFixture
	static.token = token
	id := static.created("Opportunity", opportunityJSON(t, opportunityData()))
	code, body := static.do("PATCH", "sobjects/Opportunity/"+id, `{"StageName":"Qualification"}`, false)
	if code != 204 {
		t.Fatal(code, body)
	}
	// The fixture has exactly one active System Administrator: the default owner.
	assertOpportunityHistoryActor(t, static, id, f.user, 2)
}

func TestOpportunityHistoryOAuthActor(t *testing.T) {
	f := newWriteFixture(t)
	normal := f.newUser("opportunity-history-actor", "Standard User")
	if normal.user == f.user {
		t.Fatal("test needs a user distinct from the default owner")
	}
	id := normal.created("Opportunity", opportunityJSON(t, opportunityData()))
	code, body := normal.do("PATCH", "sobjects/Opportunity/"+id, `{"StageName":"Qualification"}`, false)
	if code != 204 {
		t.Fatal(code, body)
	}
	assertOpportunityHistoryActor(t, normal, id, normal.user, 2)
}

func TestOpportunityHistoryProvisionedActorWithoutUsers(t *testing.T) {
	f := newWriteFixture(t)
	tenant := f.tenant + "-no-users"
	t.Cleanup(func() {
		if _, err := f.s.pool.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", tenant); err != nil {
			t.Error(err)
		}
	})
	const token = "opportunity-provisioned-no-users-token"
	if err := f.s.Provision(context.Background(), token, Principal{Tenant: tenant, User: "005000000000001AAA", Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	static := f.readFixture
	static.tenant, static.token = tenant, token
	id := static.created("Opportunity", opportunityJSON(t, opportunityData()))
	assertOpportunityHistoryActor(t, static, id, nil, 1)
}
