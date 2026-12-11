package platform

import (
	"context"
	"net/url"
	"reflect"
	"strings"
	"testing"

	apicontract "salescompel/api"
	soqleng "salescompel/internal/soql"
)

func recentIDs(t *testing.T, f readFixture, suffix string) []string {
	t.Helper()
	rows := lvRequest(t, f, "GET", "recent"+suffix, nil, 200).([]any)
	ids := []string{}
	for _, raw := range rows {
		row := raw.(map[string]any)
		id := row["Id"].(string)
		attrs := row["attributes"].(map[string]any)
		if len(row) != 3 || row["Name"] == nil || attrs["url"] != apiBase+"sobjects/"+attrs["type"].(string)+"/"+id {
			t.Fatal(row)
		}
		ids = append(ids, id)
	}
	return ids
}

// forgetViews empties the tenant's recent records. Creating a record views
// it (Plan 58), so a test about FOR VIEW alone starts from an empty list.
func forgetViews(t *testing.T, f readFixture) {
	t.Helper()
	if _, e := f.s.pool.Exec(context.Background(), "DELETE FROM sc_ui.recent_views WHERE tenant_id=$1", f.tenant); e != nil {
		t.Fatal(e)
	}
}

func viewQuery(t *testing.T, f readFixture, q string) map[string]any {
	t.Helper()
	return lvRequest(t, f, "GET", "query?q="+url.QueryEscape(q), nil, 200).(map[string]any)
}

func TestRecentViews(t *testing.T) {
	f := newWriteFixture(t)
	user := f.newUser("recent-user", "Standard User")
	if ids := recentIDs(t, user, ""); len(ids) != 0 {
		t.Fatal(ids)
	}
	a := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "First"})
	b := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Second"})
	forgetViews(t, f.readFixture)
	for _, id := range []string{a, b} {
		// No Id projection: recording must use the actual hidden root identity.
		viewQuery(t, user, "SELECT Name FROM Account WHERE Id = '"+id+"' FOR VIEW")
	}
	if ids := recentIDs(t, user, ""); !reflect.DeepEqual(ids, []string{b, a}) {
		t.Fatal(ids)
	}
	if ids := recentIDs(t, user, "?limit=1"); !reflect.DeepEqual(ids, []string{b}) {
		t.Fatal(ids)
	}
	if ids := recentIDs(t, f.readFixture, ""); len(ids) != 0 {
		t.Fatal(ids)
	}
	// Another tenant sees only the account its own fixture created.
	other := newWriteFixture(t)
	if ids := recentIDs(t, other.readFixture, ""); !reflect.DeepEqual(ids, []string{other.account}) {
		t.Fatal(ids)
	}
	viewQuery(t, user, "SELECT Name FROM Account WHERE Id = '"+a+"' FOR VIEW")
	if ids := recentIDs(t, user, ""); !reflect.DeepEqual(ids, []string{a, b}) {
		t.Fatal(ids)
	}
	views := lvRequest(t, user, "GET", "sobjects/Account/listviews", nil, 200).(map[string]any)["listviews"].([]any)
	for _, raw := range views {
		v := raw.(map[string]any)
		if v["developerName"] == "RecentlyViewedAccounts" {
			base := "sobjects/Account/listviews/" + v["id"].(string)
			out := lvRequest(t, user, "GET", base+"/results", nil, 200).(map[string]any)
			if !reflect.DeepEqual(listViewIDs(out), []string{a, b}) {
				t.Fatal(out)
			}
			compiled := lvRequest(t, user, "GET", "candidate/"+base+"/soql", nil, 200).(map[string]any)
			if !reflect.DeepEqual(compiled["recentIds"], []any{a, b}) {
				t.Fatal(compiled)
			}
		}
	}
	// Put the soon-to-be-hidden row first, proving limit applies after visibility.
	viewQuery(t, user, "SELECT Id FROM Account WHERE Id = '"+b+"' FOR VIEW")
	// Changing ownership under private sharing revokes access to just one row.
	setOWD(t, f, "Account", "None")
	lvRequest(t, f.readFixture, "PATCH", "sobjects/Account/"+a, map[string]any{"OwnerId": user.user}, 204)
	if ids := recentIDs(t, user, "?limit=1"); !reflect.DeepEqual(ids, []string{a}) {
		t.Fatal(ids)
	}
	viewQuery(t, user, "SELECT Id FROM Account WHERE Id = '"+b+"' FOR VIEW")
	if ids := recentIDs(t, user, ""); !reflect.DeepEqual(ids, []string{a}) {
		t.Fatal(ids)
	}
	user.revoke("Standard User", "Account")
	if ids := recentIDs(t, user, ""); len(ids) != 0 {
		t.Fatal(ids)
	}
}

func TestRecentForViewSemantics(t *testing.T) {
	f := newWriteFixture(t)
	child := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Child", "AccountId": f.account})
	forgetViews(t, f.readFixture)
	viewQuery(t, f.readFixture, "SELECT Id FROM User FOR VIEW")
	viewQuery(t, f.readFixture, "SELECT COUNT() FROM Account FOR VIEW")
	viewQuery(t, f.readFixture, "SELECT Industry, COUNT(Id) FROM Account GROUP BY Industry FOR VIEW")
	if ids := recentIDs(t, f.readFixture, ""); len(ids) != 0 {
		t.Fatal(ids)
	}
	viewQuery(t, f.readFixture, "SELECT Name, (SELECT Id FROM Contacts) FROM Account FOR VIEW")
	if ids := recentIDs(t, f.readFixture, ""); !reflect.DeepEqual(ids, []string{f.account}) {
		t.Fatal(ids)
	}
	viewQuery(t, f.readFixture, "SELECT Account.Name FROM Contact FOR VIEW")
	if ids := recentIDs(t, f.readFixture, ""); !reflect.DeepEqual(ids, []string{child, f.account}) {
		t.Fatal(ids)
	}
	lvRequest(t, f.readFixture, "DELETE", "sobjects/Contact/"+child, nil, 204)
	if ids := recentIDs(t, f.readFixture, ""); !reflect.DeepEqual(ids, []string{f.account}) {
		t.Fatal(ids)
	}
	// A failed query and a failed enclosing transaction must preserve recent state.
	before := recentIDs(t, f.readFixture, "")
	lvRequest(t, f.readFixture, "GET", "query?q="+url.QueryEscape("SELECT Missing FROM Account FOR VIEW"), nil, 400)
	if ids := recentIDs(t, f.readFixture, ""); !reflect.DeepEqual(ids, before) {
		t.Fatal(ids)
	}
	p, e := f.s.Authenticate(context.Background(), f.token)
	if e != nil {
		t.Fatal(e)
	}
	e = f.s.within(context.Background(), p, func(s *Store, p Principal) error {
		if _, err := s.recordTx(p).Query(context.Background(), "SELECT Id FROM Account FOR VIEW", soqleng.Options{}); err != nil {
			return err
		}
		return invalid("ROLLBACK_TEST", "rollback")
	})
	if e == nil {
		t.Fatal("transaction succeeded")
	}
	if ids := recentIDs(t, f.readFixture, ""); !reflect.DeepEqual(ids, before) {
		t.Fatal(ids)
	}
	for _, suffix := range []string{"?limit=-1", "?limit=nope"} {
		lvRequest(t, f.readFixture, "GET", "recent"+suffix, nil, 400)
	}
	if ids := recentIDs(t, f.readFixture, "?limit=0"); len(ids) != 0 {
		t.Fatal(ids)
	}
	lvRequest(t, f.readFixture, "POST", "recent", nil, 405)
	lvRequest(t, f.readFixture, "GET", "recent/nope", nil, 404)
	root := lvRequest(t, f.readFixture, "GET", "", nil, 200).(map[string]any)
	if root["recent"] != apiBase+"recent" {
		t.Fatal(root)
	}
}

func TestRecentOpenAPI(t *testing.T) {
	for _, marker := range []string{"/services/data/v65.0/recent:", "candidateRecent", "resources_recent_items.htm"} {
		if !strings.Contains(apicontract.CandidateOpenAPI(), marker) {
			t.Errorf("missing %s", marker)
		}
	}
}

func TestRecentPruningAndPages(t *testing.T) {
	f := newTypedFixture(t)
	bulkItems(t, f, 201)
	ctx := context.Background()
	first, e := f.s.Query(ctx, f.p, "SELECT Txt__c FROM Item__c ORDER BY Txt__c FOR VIEW", 200)
	if e != nil {
		t.Fatal(e)
	}
	if len(first.ViewedIDs) != 200 || first.NextLocator == "" {
		t.Fatal(first)
	}
	var n int
	count := func() int {
		t.Helper()
		if e := f.s.pool.QueryRow(ctx, "SELECT count(*) FROM sc_ui.recent_views WHERE tenant_id=$1 AND user_id=$2 AND object_id=$3", f.p.Tenant, f.p.User, f.items.ID).Scan(&n); e != nil {
			t.Fatal(e)
		}
		return n
	}
	if count() != 200 {
		t.Fatal(n)
	}
	next, e := f.s.QueryMore(ctx, f.p, first.NextLocator, 200)
	if e != nil || len(next.ViewedIDs) != 1 {
		t.Fatal(next, e)
	}
	if count() != 200 {
		t.Fatal(n)
	}
	var retained bool
	if e := f.s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM sc_ui.recent_views WHERE tenant_id=$1 AND user_id=$2 AND record_id=$3)", f.p.Tenant, f.p.User, next.ViewedIDs[0]).Scan(&retained); e != nil || !retained {
		t.Fatal("newest row pruned", retained, e)
	}
	res, e := f.s.Query(ctx, f.p, "SELECT Id FROM Item__c FOR VIEW", 2000)
	if e != nil || len(res.ViewedIDs) != 201 || count() != 200 {
		t.Fatal(res, e, n)
	}
	// The cross-object feed defaults to 200, with an explicit larger limit accepted.
	account, e := f.s.Create(ctx, f.p, "Account", map[string]any{"Name": "Other object"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.Query(ctx, f.p, "SELECT Id FROM Account FOR VIEW", 200); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		suffix string
		want   int
	}{{"", 200}, {"?limit=201", 201}} {
		code, body, _ := apiCall(t, NewHandler(f.s, ""), "GET", apiBase+"recent"+tc.suffix, "", "token-"+f.p.Tenant)
		if code != 200 || len(body.([]any)) != tc.want || body.([]any)[0].(map[string]any)["Id"] != account {
			t.Fatal(code, body)
		}
	}
	// OFFSET and columns=true both record the returned root even without Id.
	res, _, e = f.s.QueryColumns(ctx, f.p, "SELECT Txt__c FROM Item__c LIMIT 1 OFFSET 1 FOR VIEW", 200)
	if e != nil || len(res.ViewedIDs) != 1 || count() != 200 {
		t.Fatal(res, e, n)
	}
}
