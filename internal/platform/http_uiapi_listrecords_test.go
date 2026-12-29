package platform

import (
	"context"
	"fmt"
	"maps"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/uiapi"
)

// uiList sends method ui-api/list-records/<path> as f with body.
func uiList(f readFixture, method, path, body string) (int, any) {
	f.t.Helper()
	return f.do(method, "ui-api/list-records/"+path, body, false)
}

// uiListBody is the List Record Collection of an answer that must be 200.
func uiListBody(t *testing.T, what string, code int, body any) map[string]any {
	t.Helper()
	m, ok := body.(map[string]any)
	if code != 200 || !ok {
		t.Fatalf("%s: %d %v", what, code, body)
	}
	return m
}

// uiListIDs is the record ids of a List Record Collection, in order.
func uiListIDs(t *testing.T, m map[string]any) []string {
	t.Helper()
	recs, ok := m["records"].([]any)
	if !ok {
		t.Fatalf("no records: %v", m)
	}
	ids := []string{}
	for _, raw := range recs {
		rec, _ := raw.(map[string]any)
		id, _ := rec["id"].(string)
		ids = append(ids, id)
	}
	return ids
}

// lvViewID is the id of the list view of object named name, as f lists them.
func lvViewID(t *testing.T, f readFixture, object, name string) string {
	t.Helper()
	out := lvRequest(t, f, "GET", "sobjects/"+object+"/listviews", nil, 200).(map[string]any)
	for _, raw := range out["listviews"].([]any) {
		if entry := raw.(map[string]any); entry["developerName"] == name {
			return entry["id"].(string)
		}
	}
	t.Fatalf("no list view %s of %s", name, object)
	return ""
}

// restListIDs is the ids REST listviews/{id}/results gives f, with query.
func restListIDs(t *testing.T, f readFixture, object, id, query string) []string {
	t.Helper()
	out := lvRequest(t, f, "GET", "sobjects/"+object+"/listviews/"+id+"/results?"+query, nil, 200)
	return listViewIDs(out.(map[string]any))
}

func TestUIListRecords(t *testing.T) {
	f := newWriteFixture(t)
	for i := range 4 {
		mustCreate(t, f, f.user, "Account", map[string]any{"Name": fmt.Sprintf("List %d", i)})
	}
	// With the fixture's account the view holds five records, by Name.
	view := lvCreate(t, f.readFixture, "Account", "Everyone")
	all := restListIDs(t, f.readFixture, "Account", view, "limit=2000")
	if len(all) != 5 {
		t.Fatal("five records", all)
	}
	code, raw := uiList(f.readFixture, "GET", view, "")
	byID := uiListBody(t, "by id", code, raw)
	t.Run("collection", func(t *testing.T) {
		want := []string{"count", "currentPageToken", "currentPageUrl", "fields", "listInfoETag", "listReference", "nextPageToken", "nextPageUrl", "optionalFields", "pageSize", "previousPageToken", "previousPageUrl", "records", "searchTerm", "sortBy", "where"}
		if keys := slices.Sorted(maps.Keys(byID)); !reflect.DeepEqual(keys, want) {
			t.Fatal(keys)
		}
		ref := map[string]any{"id": view, "listViewApiName": "SavedEveryone", "objectApiName": "Account", "type": "listView"}
		if !reflect.DeepEqual(byID["listReference"], ref) || byID["count"] != float64(5) || byID["pageSize"] != float64(50) || byID["currentPageToken"] != "0" {
			t.Fatal(byID)
		}
		// D100-14: the sort that applied; searchTerm and where are null.
		if byID["sortBy"] != "Account.Name" || byID["searchTerm"] != nil || byID["where"] != nil || byID["nextPageToken"] != nil || byID["previousPageToken"] != nil {
			t.Fatal(byID)
		}
		if etag, _ := byID["listInfoETag"].(string); etag == "" || !reflect.DeepEqual(byID["fields"], []any{}) || !reflect.DeepEqual(byID["optionalFields"], []any{}) {
			t.Fatal(byID)
		}
		if ids := uiListIDs(t, byID); !reflect.DeepEqual(ids, all) {
			t.Fatal(ids, all)
		}
		rec := byID["records"].([]any)[0].(map[string]any)
		name, _ := uiFields(t, rec)["Name"].(map[string]any)
		if rec["apiName"] != "Account" || name["value"] == nil || rec["eTag"] == nil {
			t.Fatal(rec)
		}
	})
	t.Run("forms", func(t *testing.T) {
		// The same list by name, by a 15-character id and by POST.
		for _, c := range []struct{ method, path, body string }{
			{"GET", "Account/SavedEveryone", ""},
			{"GET", "account/SavedEveryone", ""},
			{"GET", view[:15], ""},
			{"POST", view, "{}"},
			{"POST", "Account/SavedEveryone", `{"fields":null,"where":null}`},
		} {
			code, body := uiList(f.readFixture, c.method, c.path, c.body)
			if got := uiListBody(t, c.method+" "+c.path, code, body); !reflect.DeepEqual(got, byID) {
				t.Fatalf("%s %s: %v, want %v", c.method, c.path, got, byID)
			}
		}
	})
	t.Run("fields", func(t *testing.T) {
		code, body := uiList(f.readFixture, "GET", "Account/SavedEveryone?fields=Name,Owner.Name&optionalFields=Account.Phone,NoSuch__c", "")
		m := uiListBody(t, "fields", code, body)
		// D100-11: the names as qualified, in request order.
		if !reflect.DeepEqual(m["fields"], []any{"Account.Name", "Account.Owner.Name"}) || !reflect.DeepEqual(m["optionalFields"], []any{"Account.Phone", "Account.NoSuch__c"}) {
			t.Fatal(m["fields"], m["optionalFields"])
		}
		for _, raw := range m["records"].([]any) {
			fields := uiFields(t, raw)
			owner, _ := fields["Owner"].(map[string]any)
			parent, _ := owner["value"].(map[string]any)
			_, phone := fields["Phone"]
			_, unknown := fields["NoSuch__c"]
			if fields["Name"] == nil || parent["apiName"] != "User" || !phone || unknown {
				t.Fatal(fields)
			}
		}
		code, body = uiList(f.readFixture, "POST", view, `{"fields":["Account.NoSuch__c"]}`)
		wantUIBody(t, "unknown field", code, body, 400, uiFieldRefused)
	})
	t.Run("sortBy", func(t *testing.T) {
		reversed := slices.Clone(all)
		slices.Reverse(reversed)
		for _, c := range []struct {
			method, path, body, echo string
			want                     []string
		}{
			{"GET", view + "?sortBy=-Name", "", "-Account.Name", reversed},
			{"GET", "Account/SavedEveryone?sortBy=Account.Name", "", "Account.Name", all},
			{"POST", view, `{"sortBy":["-Name"]}`, "-Account.Name", reversed},
		} {
			code, body := uiList(f.readFixture, c.method, c.path, c.body)
			m := uiListBody(t, c.path, code, body)
			if ids := uiListIDs(t, m); !reflect.DeepEqual(ids, c.want) || m["sortBy"] != c.echo {
				t.Fatal(c.path, ids, m["sortBy"])
			}
		}
	})
	t.Run("paging", func(t *testing.T) {
		// pageSize=2 over five records: three pages, followed by their URLs.
		var seen []string
		path := "Account/SavedEveryone?pageSize=2"
		for page := 0; ; page++ {
			code, body := uiList(f.readFixture, "GET", path, "")
			m := uiListBody(t, path, code, body)
			ids := uiListIDs(t, m)
			var previous any
			if page > 0 {
				previous = fmt.Sprint((page - 1) * 2)
			}
			if m["count"] != float64(len(ids)) || m["pageSize"] != float64(2) || m["currentPageToken"] != fmt.Sprint(page*2) || m["previousPageToken"] != previous {
				t.Fatal(page, m)
			}
			seen = append(seen, ids...)
			next, _ := m["nextPageUrl"].(string)
			if next == "" {
				if m["nextPageToken"] != nil || page != 2 || len(ids) != 1 {
					t.Fatal(page, m)
				}
				break
			}
			base := apiBase + "ui-api/list-records/"
			if !strings.HasPrefix(next, base) || page >= 2 {
				t.Fatal(page, next)
			}
			path = strings.TrimPrefix(next, base)
		}
		if !reflect.DeepEqual(seen, all) {
			t.Fatal(seen, all)
		}
	})
	t.Run("seam", func(t *testing.T) {
		// A smaller Paging through uiListTx: default 2, at most 3 rows, offsets
		// up to 4 (D100-16, D100-17).
		pg := uiapi.Paging{Default: 2, Max: 3, MaxOffset: 4}
		for _, c := range []struct {
			query string
			next  any
			want  []string
		}{
			{"", "2", all[0:2]},
			{"pageSize=3", "3", all[0:3]},
			{"pageToken=2", "4", all[2:4]},
			{"pageToken=4", nil, all[4:]},
		} {
			q, _ := url.ParseQuery(c.query)
			lp, err := uiapi.ParseListParams(q, pg, uiapi.MaxListSort)
			if err != nil {
				t.Fatal(c.query, err)
			}
			var info, coll map[string]any
			err = as(t, f, f.user, func(s *Store, p Principal) error {
				var e error
				info, coll, e = s.uiListTx(context.Background(), p, "", view, false, lp, pg)
				return e
			})
			if err != nil {
				t.Fatal(c.query, err)
			}
			m := jsonMap(t, coll)
			if ids := uiListIDs(t, m); !reflect.DeepEqual(ids, c.want) || m["nextPageToken"] != c.next || m["listInfoETag"] != info["eTag"] {
				t.Fatal(c.query, ids, m)
			}
		}
		// D100-16: more rows exist, but the next page would start past
		// MaxOffset, so there is no next token, and no next URL.
		short := uiapi.Paging{Default: 2, Max: 3, MaxOffset: 3}
		q, _ := url.ParseQuery("pageToken=2")
		lp, err := uiapi.ParseListParams(q, short, uiapi.MaxListSort)
		if err != nil {
			t.Fatal(err)
		}
		var coll map[string]any
		err = as(t, f, f.user, func(s *Store, p Principal) error {
			var e error
			_, coll, e = s.uiListTx(context.Background(), p, "", view, false, lp, short)
			return e
		})
		if m := jsonMap(t, coll); err != nil || !reflect.DeepEqual(uiListIDs(t, m), all[2:4]) || m["nextPageToken"] != nil || m["nextPageUrl"] != nil {
			t.Fatal(err, m)
		}
		for _, query := range []string{"pageSize=4", "pageToken=5"} {
			q, _ := url.ParseQuery(query)
			if _, err := uiapi.ParseListParams(q, pg, uiapi.MaxListSort); err == nil {
				t.Fatal(query, "accepted")
			}
		}
	})
	t.Run("etag", func(t *testing.T) {
		w := uiGet(f.readFixture, "list-records/"+view)
		etag := w.Header().Get("ETag")
		if w.Code != 200 || !regexp.MustCompile(`^"[0-9a-f]{16}"$`).MatchString(etag) {
			t.Fatal(w.Code, etag, w.Body.String())
		}
		if w := uiGet(f.readFixture, "list-records/"+view, "If-None-Match", etag); w.Code != 304 || w.Body.Len() != 0 {
			t.Fatal(w.Code, w.Body.String())
		}
		if w := uiGet(f.readFixture, "list-records/"+view+"?pageSize=2"); w.Code != 200 || w.Header().Get("ETag") == etag {
			t.Fatal("another page kept the tag", w.Code)
		}
		// D100-45: a POST answer has no ETag and no 304.
		r := httptest.NewRequest("POST", apiBase+"ui-api/list-records/"+view, strings.NewReader("{}"))
		r.Header.Set("Authorization", "Bearer "+f.token)
		r.Header.Set("If-None-Match", etag)
		pw := httptest.NewRecorder()
		f.h.ServeHTTP(pw, r)
		if pw.Code != 200 || pw.Header().Get("ETag") != "" {
			t.Fatal(pw.Code, pw.Header())
		}
	})
	t.Run("routes", func(t *testing.T) {
		for _, path := range []string{"ui-api/list-records", "ui-api/list-records/Account/SavedEveryone/more"} {
			code, body := f.do("GET", path, "", false)
			wantUIBody(t, path, code, body, 404, uiNotServed)
		}
		// D100-48: another method answers 405 and writes nothing.
		for _, m := range []string{"PATCH", "DELETE", "PUT"} {
			for _, path := range []string{view, "Account/SavedEveryone"} {
				code, body := uiList(f.readFixture, m, path, "{}")
				wantFailure(t, m+" "+path, code, body, 405, "METHOD_NOT_ALLOWED")
			}
		}
	})
}

func TestUIListRefusedOptions(t *testing.T) {
	f := newReadFixture(t)
	view := lvCreate(t, f, "Account", "Everyone")
	recent := lvViewID(t, f, "Account", "RecentlyViewedAccounts")
	code, illegal := uiList(f, "GET", view+"?where=x", "")
	wantFailure(t, "where", code, illegal, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
	// D100-46, D100-47: refused before any rows are read, so a client never
	// takes an unfiltered or differently sorted list for the one it asked
	// for. The tooLong names are refused after the view lookup, once the
	// view's object is known to qualify them.
	// A pair url.URL.Query would drop (";", a bad escape) is refused, never
	// read as absent; a relative name is one hop too many once qualified.
	const tooLong = "A.B.C.D.E.F.G"
	for _, q := range []string{"where=", "searchTerm=Acme", "sortBy=Name,Phone", "sortBy=Name&sortBy=Phone", "pageSize=0", "pageSize=2001", "pageSize=abc", "pageSize=", "pageToken=2001", "pageToken=-1", "fields=Bad-Name",
		"where=a;b", "searchTerm=100%", "fields=Name&sortBy=%zz", "fields=" + tooLong, "optionalFields=" + tooLong, "sortBy=-" + tooLong} {
		for _, path := range []string{view, "Account/SavedEveryone"} {
			code, body := uiList(f, "GET", path+"?"+q, "")
			wantFailure(t, path+"?"+q, code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
		}
	}
	// D100-02, D100-46: a bad or repeated body member, also a name one hop
	// too many, is the body's INVALID_INPUT.
	for _, b := range []string{`{"where":"x"}`, `{"searchTerm":"Acme"}`, `{"sortBy":["Name","Phone"]}`, `{"pageSize":0}`, `{"pageSize":"2"}`, `{"pageToken":""}`, `{"limit":2}`, `{"pageSize":5,"pageSize":7}`, `{"where":"x","where":null}`,
		`{"fields":["` + tooLong + `"]}`, `{"optionalFields":["` + tooLong + `"]}`, `{"sortBy":["-` + tooLong + `"]}`} {
		for _, path := range []string{view, "Account/SavedEveryone"} {
			code, body := uiList(f, "POST", path, b)
			wantFailure(t, path+" "+b, code, body, 400, "INVALID_INPUT")
		}
	}
	// D100-46: also in the query of a POST, whatever the body.
	// A neutral key that does not parse is refused the same way.
	for _, q := range []string{"where=x", "where=", "searchTerm=Acme", "where=a;b", "searchTerm=100%", "pageSize=%zz", "bogus=a;b"} {
		code, body := uiList(f, "POST", view+"?"+q, "{}")
		wantFailure(t, "POST ?"+q, code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
	}
	// The control: a POST query that parses is ignored but for where and
	// searchTerm (D100-48), so the refusals above come from the parse. The
	// page is the one a POST without a query gives: pageSize=1, pageToken=1
	// and sortBy=-Name leave the default page size, every row and its order.
	f.created("Account", `{"Name":"Second row"}`)
	code, body := uiList(f, "POST", view, "{}")
	plain := uiListBody(t, "POST", code, body)
	if len(uiListIDs(t, plain)) < 2 {
		t.Fatal("the control needs two rows", plain)
	}
	for _, q := range []string{"bogus=a", "pageSize=abc", "pageSize=1", "pageToken=1", "sortBy=-Name"} {
		code, body := uiList(f, "POST", view+"?"+q, "{}")
		m := uiListBody(t, "POST ?"+q, code, body)
		if m["pageSize"] != plain["pageSize"] || !reflect.DeepEqual(uiListIDs(t, m), uiListIDs(t, plain)) {
			t.Fatal("POST ?"+q, m["pageSize"], plain["pageSize"], uiListIDs(t, m))
		}
	}
	code, body = uiList(f, "POST", view, `{"fields":`)
	wantFailure(t, "malformed JSON", code, body, 400, "JSON_PARSER_ERROR")
	// D100-19: the Recent list is always in recency order.
	for _, c := range []struct{ method, path, body string }{
		{"GET", "Account/__Recent?sortBy=Name", ""},
		{"GET", recent + "?sortBy=-Name", ""},
		{"POST", "Account/__Recent", `{"sortBy":["Name"]}`},
	} {
		code, body := uiList(f, c.method, c.path, c.body)
		wantUIBody(t, c.method+" "+c.path, code, body, 400, illegal.([]any))
	}
	// D100-18: one field of the list's own object, through REST's override.
	for _, q := range []string{"sortBy=Owner.Name", "sortBy=Account.Owner.Name", "sortBy=NoSuch__c", "sortBy=Contact.Name"} {
		code, body := uiList(f, "GET", view+"?"+q, "")
		wantUIBody(t, q, code, body, 400, uiFieldRefused)
	}
	// A readable field that cannot be sorted: REST's own refusal.
	for _, c := range []struct{ method, path, body string }{
		{"GET", view + "?sortBy=BillingAddress", ""},
		{"POST", "Account/SavedEveryone", `{"sortBy":["-BillingAddress"]}`},
	} {
		code, body := uiList(f, c.method, c.path, c.body)
		wantFailure(t, c.method+" "+c.path, code, body, 400, "FIELD_INTEGRITY_EXCEPTION")
	}
}

func TestUIListUse(t *testing.T) {
	f := newReadFixture(t)
	first := lvNamed(t, f, "UseFirst", "Everyone")
	second := lvNamed(t, f, "UseSecond", "Everyone")
	refused := lvNamed(t, f, "UseRefused", "Everyone")
	if _, e := f.s.pool.Exec(context.Background(), "DELETE FROM sc_ui.recent_list_views WHERE tenant_id=$1", f.tenant); e != nil {
		t.Fatal(e)
	}
	forgetViews(t, f)
	code, body := uiList(f, "GET", first, "")
	uiListBody(t, "first", code, body)
	code, body = uiList(f, "POST", "Account/UseSecond", "{}")
	uiListBody(t, "second", code, body)
	// A refused request records nothing: one refused before the read, and one
	// refused after the view was found and its use written in the same
	// transaction (an unknown field, sortBy on the Recent list), which rolls
	// the use back.
	for _, path := range []string{refused + "?pageSize=0", "Account/UseRefused?where=x", refused + "?fields=Account.NoSuch__c", "Account/__Recent?sortBy=Name"} {
		if code, body := uiList(f, "GET", path, ""); code != 400 {
			t.Fatal(path, code, body)
		}
	}
	// D100-10: each read is a use of its view, as REST results records it
	// (D58-06), newest first.
	out := lvRequest(t, f, "GET", "sobjects/Account/listviews/recent", nil, 200).(map[string]any)
	used := []string{}
	for _, raw := range out["listviews"].([]any) {
		used = append(used, raw.(map[string]any)["id"].(string))
	}
	if !reflect.DeepEqual(used, []string{second, first}) {
		t.Fatal(used, first, second)
	}
	// No record is viewed.
	if ids := recentIDs(t, f, ""); len(ids) != 0 {
		t.Fatal("records viewed", ids)
	}
}
