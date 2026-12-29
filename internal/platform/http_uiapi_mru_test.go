package platform

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/listviews"
	"salescompel/internal/uiapi"
)

// uiMRU sends GET ui-api/<path> as f.
func uiMRU(f readFixture, path string) (int, any) {
	f.t.Helper()
	return f.do("GET", "ui-api/"+path, "", false)
}

// uiMRUIDs is the ids of a 200 answer of mru-list-records/<object>?<query>
// as f, and its nextPageToken.
func uiMRUIDs(t *testing.T, f readFixture, object, query string) ([]string, any) {
	t.Helper()
	code, body := uiMRU(f, "mru-list-records/"+object+"?"+query)
	m := uiListBody(t, "mru "+query, code, body)
	return uiListIDs(t, m), m["nextPageToken"]
}

// forgetListUses deletes the list view uses of f's tenant.
func forgetListUses(t *testing.T, f readFixture) {
	t.Helper()
	if _, e := f.s.pool.Exec(context.Background(), "DELETE FROM sc_ui.recent_list_views WHERE tenant_id=$1", f.tenant); e != nil {
		t.Fatal(e)
	}
}

// TestUIMRULists: mru-list-info, mru-list-records and mru-list-ui answer as
// list-ui and list-records do for __Recent (D100-24): the caller's recent
// records, newest first. mru-list-info records no use, the other two do
// (D100-10); sortBy is refused (D100-19).
func TestUIMRULists(t *testing.T) {
	f := newWriteFixture(t)
	other := f.newUser("ui-mru-lists", "Standard User")
	ids := make([]string, 3)
	for i := range ids {
		ids[i] = mustCreate(t, f, f.user, "Account", map[string]any{"Name": fmt.Sprintf("Recent %d", i)})
	}
	forgetViews(t, f.readFixture)
	for _, id := range ids {
		if code, body := uiRecord(f.readFixture, id, "fields=Account.Name&updateMru=true"); code != 200 {
			t.Fatal(code, body)
		}
	}
	newest := []string{ids[2], ids[1], ids[0]}
	recentView := lvViewID(t, f.readFixture, "Account", "RecentlyViewedAccounts")
	t.Run("records", func(t *testing.T) {
		for _, q := range []string{"", "?pageSize=2", "?pageSize=2&pageToken=2", "?fields=Account.Phone&optionalFields=Account.NoSuch__c"} {
			code, body := uiMRU(f.readFixture, "mru-list-records/Account"+q)
			m := uiListBody(t, "mru"+q, code, body)
			code, same := uiList(f.readFixture, "GET", "Account/__Recent"+q, "")
			if !reflect.DeepEqual(m, uiListBody(t, "__Recent"+q, code, same)) {
				t.Fatal(q, m, same)
			}
		}
		// The object name is canonical whatever case the path gives.
		code, body := uiMRU(f.readFixture, "mru-list-records/account")
		m := uiListBody(t, "mru", code, body)
		ref, _ := m["listReference"].(map[string]any)
		if got := uiListIDs(t, m); !reflect.DeepEqual(got, newest) || m["sortBy"] != nil || ref["listViewApiName"] != "__Recent" || ref["type"] != "mru" || ref["objectApiName"] != "Account" {
			t.Fatal(got, newest, m)
		}
		if got, next := uiMRUIDs(t, f.readFixture, "Account", "pageSize=2"); !reflect.DeepEqual(got, newest[:2]) || next != "2" {
			t.Fatal(got, next)
		}
		if got, next := uiMRUIDs(t, f.readFixture, "Account", "pageSize=2&pageToken=2"); !reflect.DeepEqual(got, newest[2:]) || next != nil {
			t.Fatal(got, next)
		}
	})
	t.Run("ui and info", func(t *testing.T) {
		code, body := uiMRU(f.readFixture, "mru-list-ui/Account?pageSize=2")
		ui := uiListBody(t, "mru-list-ui", code, body)
		code, same := uiListUI(f.readFixture, "Account/__Recent?pageSize=2")
		if !reflect.DeepEqual(ui, uiListBody(t, "list-ui __Recent", code, same)) {
			t.Fatal(ui, same)
		}
		if got := uiListIDs(t, ui["records"].(map[string]any)); !reflect.DeepEqual(got, newest[:2]) {
			t.Fatal(got)
		}
		code, body = uiMRU(f.readFixture, "mru-list-info/Account")
		info := uiListBody(t, "mru-list-info", code, body)
		ref, _ := info["listReference"].(map[string]any)
		if !reflect.DeepEqual(info, ui["info"]) || ref["listViewApiName"] != "__Recent" || ref["type"] != "mru" {
			t.Fatal(info, ui["info"])
		}
		// It takes no parameter: list parameters are ignored, a query that
		// does not parse is refused.
		code, body = uiMRU(f.readFixture, "mru-list-info/account?sortBy=Name&where=x&searchTerm=a&pageSize=0&fields=Account.NoSuch__c")
		if !reflect.DeepEqual(uiListBody(t, "ignored", code, body), info) {
			t.Fatal("parameters read", body)
		}
		code, body = uiMRU(f.readFixture, "mru-list-info/Account?bogus=a;b")
		wantFailure(t, "unparsed", code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
	})
	t.Run("use", func(t *testing.T) {
		recentLists := func() []string {
			code, body := uiListUI(f.readFixture, "Account?recentListsOnly=true")
			return uiSummaryIDs(t, uiListBody(t, "recent lists", code, body))
		}
		viewed := recentIDs(t, f.readFixture, "")
		for _, c := range []struct {
			path   string
			status int
		}{{"mru-list-info/Account", 200}, {"mru-list-records/Account", 200}, {"mru-list-ui/Account", 200}, {"mru-list-records/Account?sortBy=Name", 400}, {"mru-list-ui/Account?fields=Account.NoSuch__c", 400}} {
			forgetListUses(t, f.readFixture)
			if code, body := uiMRU(f.readFixture, c.path); code != c.status {
				t.Fatal(c.path, code, body)
			}
			// Only a list read that answered records a use; mru-list-info
			// and a refused read record none.
			var want []string
			if c.status == 200 && c.path != "mru-list-info/Account" {
				want = []string{recentView}
			}
			if got := recentLists(); !slices.Equal(got, want) {
				t.Fatal(c.path, got, want)
			}
		}
		// No list read records a record view.
		if got := recentIDs(t, f.readFixture, ""); !reflect.DeepEqual(got, viewed) {
			t.Fatal("records viewed", got, viewed)
		}
	})
	t.Run("refused", func(t *testing.T) {
		for _, path := range []string{"mru-list-records/Account", "mru-list-ui/Account"} {
			for _, q := range []string{"sortBy=Name", "sortBy=-Name", "where=x", "searchTerm=a", "pageSize=0", "pageSize=2001", "pageToken=2001", "bogus=a;b"} {
				code, body := uiMRU(f.readFixture, path+"?"+q)
				wantFailure(t, path+"?"+q, code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
			}
			code, body := uiMRU(f.readFixture, path+"?fields=Account.NoSuch__c")
			wantFailure(t, path+" fields", code, body, 400, "INVALID_FIELD")
		}
	})
	t.Run("routes", func(t *testing.T) {
		for _, resource := range []string{"mru-list-info", "mru-list-records", "mru-list-ui"} {
			code, body := uiMRU(f.readFixture, resource+"/NoSuch__c")
			wantUIBody(t, resource+" unknown", code, body, 404, uiNotFound)
			for _, path := range []string{"ui-api/" + resource, "ui-api/" + resource + "/Account/__Recent", "ui-api/" + resource + "//x"} {
				code, body := f.do("GET", path, "", false)
				wantUIBody(t, path, code, body, 404, uiNotServed)
			}
			// D100-48: another method answers 405 and writes nothing.
			forgetListUses(t, f.readFixture)
			for _, m := range []string{"POST", "PATCH", "DELETE", "PUT"} {
				code, body := f.do(m, "ui-api/"+resource+"/Account", "{}", false)
				wantFailure(t, m+" "+resource, code, body, 405, "METHOD_NOT_ALLOWED")
			}
			var uses int
			if e := f.s.pool.QueryRow(context.Background(), "SELECT count(*) FROM sc_ui.recent_list_views WHERE tenant_id=$1", f.tenant).Scan(&uses); e != nil || uses != 0 {
				t.Fatal(resource, "use recorded", uses, e)
			}
		}
	})
	t.Run("etag", func(t *testing.T) {
		for _, path := range []string{"mru-list-info/Account", "mru-list-records/Account", "mru-list-ui/Account"} {
			w := uiGet(f.readFixture, path)
			etag := w.Header().Get("ETag")
			if w.Code != 200 || !regexp.MustCompile(`^"[0-9a-f]{16}"$`).MatchString(etag) {
				t.Fatal(path, w.Code, etag, w.Body.String())
			}
			if w := uiGet(f.readFixture, path, "If-None-Match", etag); w.Code != 304 || w.Body.Len() != 0 {
				t.Fatal(path, w.Code, w.Body.String())
			}
		}
	})
	t.Run("hidden object", func(t *testing.T) {
		// other reads Contact first, so the 404 below comes from the revoke.
		for _, resource := range []string{"mru-list-info", "mru-list-records", "mru-list-ui"} {
			if code, body := uiMRU(other, resource+"/Contact"); code != 200 {
				t.Fatal(resource, "before revoke", code, body)
			}
		}
		f.revoke("Standard User", "Contact")
		for _, resource := range []string{"mru-list-info", "mru-list-records", "mru-list-ui"} {
			code, unknown := uiMRU(other, resource+"/NoSuch__c")
			code2, hidden := uiMRU(other, resource+"/Contact")
			wantUIBody(t, resource+" unknown", code, unknown, 404, uiNotFound)
			wantUIBody(t, resource+" hidden", code2, hidden, 404, uiNotFound)
		}
	})
}

// TestUIMRUOwnAndVisible (Security 4, D100-25): the Recent list holds only
// the caller's own recent records, and a record sharing now hides is absent
// and takes no place on a page.
func TestUIMRUOwnAndVisible(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Account", "Read")
	user := f.newUser("ui-mru-own", "Standard User")
	other := f.newUser("ui-mru-other", "Standard User")
	one := mustCreate(t, f, user.user, "Account", map[string]any{"Name": "Own one"})
	two := mustCreate(t, f, user.user, "Account", map[string]any{"Name": "Own two"})
	hidden := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Hidden later"})
	forgetViews(t, f.readFixture)
	for _, id := range []string{one, hidden, two} {
		if code, body := uiRecord(user, id, "fields=Account.Name&updateMru=true"); code != 200 {
			t.Fatal(code, body)
		}
	}
	if code, body := uiRecord(other, f.account, "fields=Account.Name&updateMru=true"); code != 200 {
		t.Fatal(code, body)
	}
	// user can read f.account, which only other has read.
	if got, _ := uiMRUIDs(t, user, "Account", ""); !reflect.DeepEqual(got, []string{two, hidden, one}) {
		t.Fatal("user", got)
	}
	if got, _ := uiMRUIDs(t, other, "Account", ""); !reflect.DeepEqual(got, []string{f.account}) {
		t.Fatal("other", got)
	}
	setOWD(t, f, "Account", "None")
	for _, c := range []struct {
		query string
		want  []string
		next  any
	}{{"pageSize=2", []string{two, one}, nil}, {"pageSize=1", []string{two}, "1"}, {"pageSize=1&pageToken=1", []string{one}, nil}} {
		if got, next := uiMRUIDs(t, user, "Account", c.query); !reflect.DeepEqual(got, c.want) || next != c.next {
			t.Fatal(c.query, got, next)
		}
		code, body := uiMRU(user, "mru-list-ui/Account?"+c.query)
		records := uiListBody(t, "mru-list-ui", code, body)["records"].(map[string]any)
		if got := uiListIDs(t, records); !reflect.DeepEqual(got, c.want) || records["nextPageToken"] != c.next {
			t.Fatal("mru-list-ui", c.query, got)
		}
	}
	if got, _ := uiMRUIDs(t, other, "Account", ""); len(got) != 0 {
		t.Fatal("other after sharing", got)
	}
}

// TestUIListTenantIsolationMRU (Security 8): a recent id that names another
// tenant's record is absent from the Recent list, also on the records role,
// where row-level security binds.
func TestUIListTenantIsolationMRU(t *testing.T) {
	f, g := newReadFixture(t), newReadFixture(t)
	if f.tenant == g.tenant {
		t.Fatal("one tenant", f.tenant)
	}
	forgetViews(t, f)
	forgetViews(t, g)
	if code, body := uiRecord(g, g.account, "fields=Account.Name&updateMru=true"); code != 200 {
		t.Fatal(code, body)
	}
	if code, body := uiRecord(f, f.account, "fields=Account.Name&updateMru=true"); code != 200 {
		t.Fatal(code, body)
	}
	// A forged row: f's user, f's Account object, g's record.
	tag, e := f.s.pool.Exec(context.Background(), `INSERT INTO sc_ui.recent_views(tenant_id,user_id,object_id,record_id,viewed_at)
		SELECT $1,$2,id,$3,clock_timestamp() FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Account'`, f.tenant, f.user, g.account)
	if e != nil || tag.RowsAffected() != 1 {
		t.Fatal("forged row", tag.RowsAffected(), e)
	}
	if got, _ := uiMRUIDs(t, f, "Account", ""); !reflect.DeepEqual(got, []string{f.account}) {
		t.Fatal("f", got)
	}
	if got, _ := uiMRUIDs(t, g, "Account", ""); !reflect.DeepEqual(got, []string{g.account}) {
		t.Fatal("g", got)
	}
	rt, e := OpenRuntime(context.Background(), StoreConfig{RecordsURL: os.Getenv("TEST_RECORDS_URL"), IdentityURL: os.Getenv("TEST_IDENTITY_URL")})
	if e != nil {
		t.Fatal(e)
	}
	defer rt.Close()
	lp := uiapi.ListParams{Page: uiapi.Page{Size: 2}}
	for _, c := range []struct {
		p    Principal
		want string
	}{{Principal{Tenant: f.tenant, User: f.user}, f.account}, {Principal{Tenant: g.tenant, User: g.user}, g.account}} {
		var coll map[string]any
		e := rt.within(context.Background(), c.p, func(s *Store, p Principal) error {
			var got error
			_, coll, got = s.uiListTx(context.Background(), p, "Account", listviews.RecentName, true, lp, uiapi.ListPaging)
			return got
		})
		if e != nil {
			t.Fatal(c.p.Tenant, e)
		}
		if got := uiListIDs(t, jsonMap(t, coll)); !reflect.DeepEqual(got, []string{c.want}) {
			t.Fatal(c.p.Tenant, got)
		}
	}
}

// TestUIMRUHiddenColumnAndFilter (Security 2, D100-20): the Recent list names
// no field the caller can't read. A hidden column has no entry, and a filter
// on a hidden field answers REST's 400, on mru-list-info, mru-list-records
// and mru-list-ui alike.
func TestUIMRUHiddenColumnAndFilter(t *testing.T) {
	f := newWriteFixture(t)
	user := f.newUser("ui-mru-hidden", "Standard User")
	recent := lvViewID(t, f.readFixture, "Account", "RecentlyViewedAccounts")
	resources := []string{"mru-list-info", "mru-list-records", "mru-list-ui"}
	columns := func(t *testing.T, as readFixture) []string {
		t.Helper()
		code, body := uiMRU(as, "mru-list-info/Account")
		names := []string{}
		for _, raw := range uiListBody(t, "info", code, body)["displayColumns"].([]any) {
			names = append(names, raw.(map[string]any)["fieldApiName"].(string))
		}
		return names
	}
	lvRequest(t, f.readFixture, "PATCH", "candidate/sobjects/Account/listviews/"+recent, map[string]any{"columns": []string{"Name", "Compat_Text__c"}}, 204)
	if got := columns(t, f.readFixture); !reflect.DeepEqual(got, []string{"Name", "Compat_Text__c"}) {
		t.Fatal("admin columns", got)
	}
	if got := columns(t, user); !reflect.DeepEqual(got, []string{"Name"}) {
		t.Fatal("user columns", got)
	}
	// Both read one Account whose hidden field holds a value, so the user's
	// rows are not empty and the admin's rows show the field.
	setOWD(t, f, "Account", "Read")
	held := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Holds hidden text", "Compat_Text__c": "mru-hidden-value"})
	for _, as := range []readFixture{f.readFixture, user} {
		if code, body := uiRecord(as, held, "fields=Account.Name&updateMru=true"); code != 200 {
			t.Fatal(code, body)
		}
	}
	for _, resource := range resources {
		for _, c := range []struct {
			as   readFixture
			name string
			show bool
		}{{f.readFixture, "admin", true}, {user, "user", false}} {
			code, body := uiMRU(c.as, resource+"/Account")
			m := uiListBody(t, resource, code, body)
			text := stringJSON(m)
			if resource != "mru-list-info" {
				if records, ok := m["records"].(map[string]any); ok {
					m = records
				}
				if got := uiListIDs(t, m); !slices.Contains(got, held) {
					t.Fatal(resource, c.name, "rows", got)
				}
				// A readable column still comes through for both.
				if !strings.Contains(text, "Holds hidden text") {
					t.Fatal(resource, c.name, "readable column", text)
				}
				if strings.Contains(text, "mru-hidden-value") != c.show {
					t.Fatal(resource, c.name, "value", text)
				}
			}
			if strings.Contains(text, "Compat_Text__c") != c.show {
				t.Fatal(resource, c.name, "field", text)
			}
		}
	}
	lvRequest(t, f.readFixture, "PATCH", "candidate/sobjects/Account/listviews/"+recent, map[string]any{"filters": []map[string]any{{"field": "Compat_Text__c", "operation": "equals", "value": "secret"}}}, 204)
	restCode, restBody := user.do("GET", "sobjects/Account/listviews/"+recent+"/results", "", false)
	wantUIBody(t, "REST", restCode, restBody, 400, uiFieldRefused)
	for _, resource := range resources {
		code, body := uiMRU(user, resource+"/Account")
		wantUIBody(t, resource, code, body, restCode, restBody.([]any))
	}
	// The admin reads the field: the filter shows.
	code, body := uiMRU(f.readFixture, "mru-list-info/Account")
	if info := uiListBody(t, "admin", code, body); !strings.Contains(stringJSON(info["filteredByInfo"]), "Compat_Text__c") {
		t.Fatal(info)
	}
}
