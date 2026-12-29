package platform

import (
	"context"
	"maps"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/uiapi"
)

// uiListUI sends GET ui-api/list-ui/<path> as f.
func uiListUI(f readFixture, path string) (int, any) {
	f.t.Helper()
	return f.do("GET", "ui-api/list-ui/"+path, "", false)
}

// uiSummaryIDs is the list view ids of a List View Summary Collection.
func uiSummaryIDs(t *testing.T, m map[string]any) []string {
	t.Helper()
	lists, ok := m["lists"].([]any)
	if !ok {
		t.Fatalf("no lists: %v", m)
	}
	ids := []string{}
	for _, raw := range lists {
		ids = append(ids, raw.(map[string]any)["id"].(string))
	}
	return ids
}

// restViewIDs is the ids of REST's list view collection of object for f.
func restViewIDs(t *testing.T, f readFixture, object string) []string {
	t.Helper()
	out := lvRequest(t, f, "GET", "sobjects/"+object+"/listviews", nil, 200).(map[string]any)
	ids := []string{}
	for _, raw := range out["listviews"].([]any) {
		ids = append(ids, raw.(map[string]any)["id"].(string))
	}
	return ids
}

// TestUIListUI: list-ui of a view is list-records' info and records under
// one eTag (D100-22); list-ui of an object is its list view summaries
// (D100-07, D100-23).
func TestUIListUI(t *testing.T) {
	f := newWriteFixture(t)
	other := f.newUser("ui-list-ui", "Standard User")
	view := lvCreate(t, f.readFixture, "Account", "Everyone")
	theirs := lvNamed(t, other, "TheirUIPrivate", "Private")
	t.Run("view", func(t *testing.T) {
		for _, path := range []string{view, view[:15], "Account/SavedEveryone"} {
			code, body := uiListUI(f.readFixture, path+"?pageSize=2&sortBy=-Name")
			m := uiListBody(t, path, code, body)
			if keys := slices.Sorted(maps.Keys(m)); !reflect.DeepEqual(keys, []string{"eTag", "info", "records"}) {
				t.Fatal(path, keys)
			}
			code, records := uiList(f.readFixture, "GET", path+"?pageSize=2&sortBy=-Name", "")
			if !reflect.DeepEqual(m["records"], uiListBody(t, "list-records", code, records)) {
				t.Fatal(path, m["records"], records)
			}
			lp, err := uiapi.ParseListParams(url.Values{"pageSize": {"2"}, "sortBy": {"-Name"}}, uiapi.ListPaging, uiapi.MaxListSort)
			if err != nil {
				t.Fatal(err)
			}
			var info, collection map[string]any
			err = as(t, f, f.user, func(s *Store, p Principal) error {
				var e error
				info, collection, e = s.uiListTx(context.Background(), p, "", view, false, lp, uiapi.ListPaging)
				return e
			})
			infoJSON := jsonMap(t, info)
			if err != nil || !reflect.DeepEqual(m["info"], infoJSON) || m["records"].(map[string]any)["listInfoETag"] != infoJSON["eTag"] {
				t.Fatal(path, err, m["info"], infoJSON)
			}
			// The eTag is the hash of info and records together (D100-22).
			if tag, _ := m["eTag"].(string); tag == "" || tag == infoJSON["eTag"] || tag != uiapi.ListUI(info, collection)["eTag"] {
				t.Fatal(path, "eTag", m["eTag"])
			}
		}
		// The owner reads its own private view; another user reads it as an
		// unknown one, byte for byte (D100-03).
		code, body := uiListUI(other, theirs)
		uiListBody(t, "own private", code, body)
		const unknownBase = "00B000000000001"
		for _, path := range []string{theirs, "Account/TheirUIPrivate", unknownBase + idChecksum(unknownBase), "Account/NoSuchView", "NoSuch__c/AllAccounts"} {
			code, body := uiListUI(f.readFixture, path)
			wantUIBody(t, path, code, body, 404, uiNotFound)
		}
		// Its parameters are those of list-records, refused before any read.
		for _, q := range []string{"where=x", "searchTerm=a", "pageSize=0", "sortBy=Name,Phone", "fields=Name&sortBy=%zz", "bogus=a;b"} {
			for _, path := range []string{view, "Account/SavedEveryone"} {
				code, body := uiListUI(f.readFixture, path+"?"+q)
				wantFailure(t, path+"?"+q, code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
			}
		}
	})
	t.Run("summaries", func(t *testing.T) {
		for _, c := range []struct {
			as   readFixture
			want []string
		}{{f.readFixture, restViewIDs(t, f.readFixture, "Account")}, {other, restViewIDs(t, other, "Account")}} {
			code, body := uiListUI(c.as, "Account")
			m := uiListBody(t, "summaries", code, body)
			if ids := uiSummaryIDs(t, m); !reflect.DeepEqual(ids, c.want) || m["objectApiName"] != "Account" || m["recentListsOnly"] != false || m["queryString"] != nil || m["pageSize"] != float64(20) {
				t.Fatal(ids, c.want, m)
			}
		}
		// The list parameters are not read here, so none is refused (D100-23).
		// searchTerm matches no label, so a searchTerm read as q would empty
		// the list.
		code, body := uiListUI(f.readFixture, "Account?where=x&searchTerm=zzz&sortBy=Name,Phone&fields=NoSuch__c")
		m := uiListBody(t, "list parameters", code, body)
		if ids := uiSummaryIDs(t, m); !reflect.DeepEqual(ids, restViewIDs(t, f.readFixture, "Account")) || m["queryString"] != nil || m["pageSize"] != float64(20) {
			t.Fatal("list parameters", ids, m)
		}
		if ids := uiSummaryIDs(t, uiListBody(t, "other", 200, mustBody(t, other, "Account"))); !slices.Contains(ids, theirs) {
			t.Fatal("own private view missing", ids)
		}
		if ids := uiSummaryIDs(t, uiListBody(t, "admin", 200, mustBody(t, f.readFixture, "Account"))); slices.Contains(ids, theirs) {
			t.Fatal("another user's private view listed", ids)
		}
		// q keeps the labels that contain it, case ignored; the object name
		// is canonical whatever case the path gives.
		code, body = uiListUI(f.readFixture, "account?q=SAV")
		m = uiListBody(t, "q", code, body)
		if ids := uiSummaryIDs(t, m); !reflect.DeepEqual(ids, []string{view}) || m["queryString"] != "SAV" || m["objectApiName"] != "Account" {
			t.Fatal(ids, m)
		}
		// Paging: one view per page.
		all := restViewIDs(t, f.readFixture, "Account")
		code, body = uiListUI(f.readFixture, "Account?pageSize=1&pageToken=1")
		m = uiListBody(t, "page", code, body)
		if ids := uiSummaryIDs(t, m); !reflect.DeepEqual(ids, all[1:2]) || m["nextPageToken"] != "2" || m["previousPageToken"] != "0" {
			t.Fatal(ids, m)
		}
		for _, q := range []string{"pageSize=0", "pageSize=2001", "pageToken=2001", "recentListsOnly=yes", "bogus=a;b", "q=%zz"} {
			code, body := uiListUI(f.readFixture, "Account?"+q)
			wantFailure(t, q, code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
		}
	})
	t.Run("recent", func(t *testing.T) {
		// D100-10: the summaries record no use; a list-ui and a list-records
		// read do, newest first. The reads of the subtests above recorded
		// uses and the fixture viewed records, so the test starts from none.
		if _, e := f.s.pool.Exec(context.Background(), "DELETE FROM sc_ui.recent_list_views WHERE tenant_id=$1", f.tenant); e != nil {
			t.Fatal(e)
		}
		forgetViews(t, f.readFixture)
		recent := func() []string {
			code, body := uiListUI(f.readFixture, "Account?recentListsOnly=true")
			m := uiListBody(t, "recent", code, body)
			if m["recentListsOnly"] != true {
				t.Fatal(m)
			}
			return uiSummaryIDs(t, m)
		}
		if ids := recent(); len(ids) != 0 {
			t.Fatal("used before any read", ids)
		}
		all := lvViewID(t, f.readFixture, "Account", "AllAccounts")
		code, body := uiListUI(f.readFixture, view)
		uiListBody(t, "list-ui", code, body)
		code, body = uiList(f.readFixture, "GET", "Account/AllAccounts", "")
		uiListBody(t, "list-records", code, body)
		if ids := recent(); !reflect.DeepEqual(ids, []string{all, view}) {
			t.Fatal(ids, all, view)
		}
		// A refused list-ui read records nothing.
		if code, body := uiListUI(f.readFixture, "Account/SavedEveryone?fields=Account.NoSuch__c"); code != 400 {
			t.Fatal(code, body)
		}
		if ids := recent(); !reflect.DeepEqual(ids, []string{all, view}) {
			t.Fatal("refused read recorded", ids)
		}
		if ids := recentIDs(t, f.readFixture, ""); len(ids) != 0 {
			t.Fatal("records viewed", ids)
		}
	})
	t.Run("etag", func(t *testing.T) {
		for _, path := range []string{"list-ui/" + view, "list-ui/Account"} {
			w := uiGet(f.readFixture, path)
			etag := w.Header().Get("ETag")
			if w.Code != 200 || !regexp.MustCompile(`^"[0-9a-f]{16}"$`).MatchString(etag) {
				t.Fatal(path, w.Code, etag, w.Body.String())
			}
			if w := uiGet(f.readFixture, path, "If-None-Match", etag); w.Code != 304 || w.Body.Len() != 0 {
				t.Fatal(path, w.Code, w.Body.String())
			}
			if w := uiGet(f.readFixture, path+"?pageSize=1"); w.Code != 200 || w.Header().Get("ETag") == etag {
				t.Fatal(path, "another page kept the tag", w.Code)
			}
		}
	})
	t.Run("routes", func(t *testing.T) {
		// D100-07: the list view prefix makes a view id, so a malformed one
		// is 400; anything else is an object name.
		// A lower-case 00b is no list view id, so it names an object, and
		// no object has that name.
		for _, raw := range []string{"00Bbad", "00B0000000000011", f.account, "00b" + view[3:]} {
			code, body := uiListUI(f.readFixture, raw)
			if !strings.HasPrefix(raw, uiListViewPrefix) {
				wantUIBody(t, raw, code, body, 404, uiNotFound)
				continue
			}
			wantFailure(t, raw, code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
		}
		// An empty segment is not served; a trailing slash is trimmed from
		// every path (http.go), so list-ui/ is list-ui.
		for _, path := range []string{"ui-api/list-ui", "ui-api/list-ui/", "ui-api/list-ui//SavedEveryone", "ui-api/list-ui/Account/SavedEveryone/more"} {
			code, body := f.do("GET", path, "", false)
			wantUIBody(t, path, code, body, 404, uiNotServed)
		}
		// D100-48: another method answers 405 and writes nothing.
		for _, m := range []string{"POST", "PATCH", "DELETE", "PUT"} {
			for _, path := range []string{view, "Account", "Account/SavedEveryone"} {
				code, body := f.do(m, "ui-api/list-ui/"+path, "{}", false)
				wantFailure(t, m+" "+path, code, body, 405, "METHOD_NOT_ALLOWED")
			}
		}
	})
	t.Run("hidden object", func(t *testing.T) {
		code, unknown := uiListUI(other, "NoSuch__c")
		wantUIBody(t, "unknown object", code, unknown, 404, uiNotFound)
		contacts := lvViewID(t, f.readFixture, "Contact", "AllContacts")
		f.revoke("Standard User", "Contact")
		for _, path := range []string{"Contact", "Contact?recentListsOnly=true", contacts, "Contact/AllContacts"} {
			code, body := uiListUI(other, path)
			wantUIBody(t, path, code, body, 404, uiNotFound)
		}
	})
}

// mustBody is the body of GET ui-api/list-ui/<path> as f, which must be 200.
func mustBody(t *testing.T, f readFixture, path string) any {
	t.Helper()
	code, body := uiListUI(f, path)
	uiListBody(t, path, code, body)
	return body
}

// TestUIListInfoHiddenFilterAndSort: List Info names no field the caller
// can't read (Security 2, D100-20): a filter on one is REST's 400, a stored
// sort on one shows the fallback sort, and a hidden column has no entry.
func TestUIListInfoHiddenFilterAndSort(t *testing.T) {
	f := newWriteFixture(t)
	user := f.newUser("ui-list-info", "Standard User")
	lvDefine(t, f.readFixture, "UiInfoWide", map[string]any{"columns": []string{"Name", "Compat_Text__c"}})
	lvDefine(t, f.readFixture, "UiInfoSort", map[string]any{"columns": []string{"Compat_Text__c", "Name"}, "sortField": "Compat_Text__c", "sortDirection": "DESC"})
	filtered := lvDefine(t, f.readFixture, "UiInfoFiltered", map[string]any{"filters": []map[string]any{{"field": "Compat_Text__c", "operation": "equals", "value": "secret"}}})
	restCode, restBody := user.do("GET", "sobjects/Account/listviews/"+filtered+"/results", "", false)
	wantUIBody(t, "REST", restCode, restBody, 400, uiFieldRefused)
	for _, path := range []string{filtered, "Account/UiInfoFiltered"} {
		code, body := uiListUI(user, path)
		wantUIBody(t, path, code, body, restCode, restBody.([]any))
	}
	// The admin reads the hidden field: its filter, sort and column show.
	code, body := uiListUI(f.readFixture, "Account/UiInfoFiltered")
	if info := uiListBody(t, "admin", code, body)["info"].(map[string]any); !strings.Contains(stringJSON(info["filteredByInfo"]), "Compat_Text__c") {
		t.Fatal(info)
	}
	// Labels come from the caller's describe, never from the stored view.
	nameLabel := ""
	describeCode, describe := user.do("GET", "sobjects/Account/describe", "", false)
	if describeCode != 200 {
		t.Fatal(describeCode, describe)
	}
	for _, raw := range describe.(map[string]any)["fields"].([]any) {
		if field := raw.(map[string]any); field["name"] == "Name" {
			nameLabel, _ = field["label"].(string)
		}
	}
	if nameLabel == "" {
		t.Fatal("no label for Name")
	}
	for _, c := range []struct {
		view  string
		order []any
	}{
		{"UiInfoWide", []any{map[string]any{"fieldApiName": "Name", "isAscending": true, "label": nameLabel}}},
		{"UiInfoSort", []any{map[string]any{"fieldApiName": "Name", "isAscending": true, "label": nameLabel}}},
	} {
		code, body := uiListUI(user, "Account/"+c.view)
		m := uiListBody(t, c.view, code, body)
		info := m["info"].(map[string]any)
		if text := stringJSON(m); strings.Contains(text, "Compat_Text__c") {
			t.Fatal(c.view, text)
		}
		columns := []string{}
		for _, raw := range info["displayColumns"].([]any) {
			columns = append(columns, raw.(map[string]any)["fieldApiName"].(string))
		}
		if !reflect.DeepEqual(columns, []string{"Name"}) || !reflect.DeepEqual(info["orderedByInfo"], c.order) {
			t.Fatal(c.view, columns, info["orderedByInfo"])
		}
		if m["records"].(map[string]any)["sortBy"] != "Account.Name" {
			t.Fatal(c.view, m["records"])
		}
	}
	code, body = uiListUI(f.readFixture, "Account/UiInfoSort")
	if info := uiListBody(t, "admin sort", code, body)["info"].(map[string]any); !strings.Contains(stringJSON(info["orderedByInfo"]), `"fieldApiName":"Compat_Text__c"`) {
		t.Fatal(info["orderedByInfo"])
	}
}
