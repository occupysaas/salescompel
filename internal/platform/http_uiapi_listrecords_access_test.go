package platform

import (
	"context"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/uiapi"
)

// lvDefine creates an Account list view as f from a definition, with the
// defaults of lvCreate for every member it leaves out.
func lvDefine(t *testing.T, f readFixture, name string, def map[string]any) string {
	t.Helper()
	body := map[string]any{"developerName": name, "label": name, "columns": []string{"Name"}, "sortField": "Name", "sortDirection": "ASC", "visibility": "Everyone", "filterScope": "Everything"}
	for k, v := range def {
		body[k] = v
	}
	return lvRequest(t, f, "POST", "candidate/sobjects/Account/listviews", body, 201).(map[string]any)["id"].(string)
}

// TestUIListSameAsREST: list-records gives the caller exactly the ids, and
// the refusals, of REST listviews/{id}/results (D100-08, D100-09).
func TestUIListSameAsREST(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Account", "None")
	user := f.newUser("ui-list-rest", "Standard User")
	one := mustCreate(t, f, user.user, "Account", map[string]any{"Name": "Mine one"})
	two := mustCreate(t, f, user.user, "Account", map[string]any{"Name": "Mine two"})
	hidden := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Hidden by sharing"})
	wide := lvDefine(t, f.readFixture, "UiWide", map[string]any{"columns": []string{"Name", "Compat_Text__c"}})
	hiddenSort := lvDefine(t, f.readFixture, "UiHiddenSort", map[string]any{"columns": []string{"Compat_Text__c", "Name"}, "sortField": "Compat_Text__c", "sortDirection": "DESC"})
	filtered := lvDefine(t, f.readFixture, "UiFiltered", map[string]any{"filters": []map[string]any{{"field": "Compat_Text__c", "operation": "equals", "value": "secret"}}})
	mine := lvViewID(t, f.readFixture, "Account", "MyAccounts")
	recent := lvViewID(t, f.readFixture, "Account", "RecentlyViewedAccounts")
	forgetViews(t, f.readFixture)
	for _, id := range []string{one, two} {
		if code, body := uiRecord(user, id, "fields=Account.Name&updateMru=true"); code != 200 {
			t.Fatal(code, body)
		}
	}
	t.Run("rows", func(t *testing.T) {
		for _, c := range []struct {
			what string
			as   readFixture
			id   string
			want []string
		}{
			{"sharing and a hidden column", user, wide, []string{one, two}},
			{"Mine", user, mine, []string{one, two}},
			{"Mine as the owner of the others", f.readFixture, mine, nil},
			{"Recent", user, recent, []string{two, one}},
			{"filter on a field the admin reads", f.readFixture, filtered, []string{f.account}},
		} {
			rest := restListIDs(t, c.as, "Account", c.id, "limit=2000")
			code, body := uiList(c.as, "GET", c.id, "")
			m := uiListBody(t, c.what, code, body)
			ids := uiListIDs(t, m)
			if !reflect.DeepEqual(ids, rest) || c.want != nil && !reflect.DeepEqual(ids, c.want) {
				t.Fatalf("%s: %v, REST %v, want %v", c.what, ids, rest, c.want)
			}
			if c.want == nil && (len(ids) != 2 || !slices.Contains(ids, hidden) || !slices.Contains(ids, f.account)) {
				t.Fatalf("%s: %v", c.what, ids)
			}
			// Page by page too, against REST's limit and offset: a record
			// sharing hides takes no slot.
			for offset := range 2 {
				at := strconv.Itoa(offset)
				rest := restListIDs(t, c.as, "Account", c.id, "limit=1&offset="+at)
				code, body := uiList(c.as, "GET", c.id+"?pageSize=1&pageToken="+at, "")
				page := uiListIDs(t, uiListBody(t, c.what, code, body))
				if !reflect.DeepEqual(page, rest) || !reflect.DeepEqual(page, ids[min(offset, len(ids)):min(offset+1, len(ids))]) {
					t.Fatalf("%s at %d: %v, REST %v", c.what, offset, page, rest)
				}
			}
		}
	})
	t.Run("hidden column", func(t *testing.T) {
		code, body := uiList(user, "GET", "Account/UiWide", "")
		m := uiListBody(t, "wide", code, body)
		if text := stringJSON(m); strings.Contains(text, "Compat_Text__c") || len(uiListIDs(t, m)) != 2 {
			t.Fatal(text)
		}
		// D100-14: a stored sort field the caller can't read falls back to
		// the first sortable column it reads, ascending, as REST sorts; the
		// echo is that sort and names no hidden field. The hidden field is
		// null on all three records, so a sort on it would give Id order.
		// Ids are random, so the test reads the Id order and then names the
		// three records so that Name order is a rotation of it: never Id
		// order, and, of the two rotations, the one that is not creation
		// order either. Every run renames all three the same way.
		first := mustCreate(t, f, user.user, "Account", map[string]any{"Name": "Mine 0"})
		created := []string{one, two, first}
		code, res := f.query("SELECT Id FROM Account WHERE Id IN ('" + first + "','" + one + "','" + two + "') ORDER BY Id")
		if code != 200 {
			t.Fatal(code, res)
		}
		byID := []string{}
		for _, raw := range res.(map[string]any)["records"].([]any) {
			byID = append(byID, raw.(map[string]any)["Id"].(string))
		}
		if sorted := slices.Sorted(slices.Values(byID)); !reflect.DeepEqual(sorted, slices.Sorted(slices.Values(created))) {
			t.Fatal("not the three ids", byID, created)
		}
		want := []string{byID[1], byID[2], byID[0]}
		if reflect.DeepEqual(want, created) {
			want = []string{byID[2], byID[0], byID[1]}
		}
		for i, id := range want {
			if err := as(t, f, user.user, func(s *Store, p Principal) error {
				return s.recordTx(p).Update(context.Background(), "Account", id, map[string]any{"Name": "Sorted " + strconv.Itoa(i)})
			}); err != nil {
				t.Fatal(err)
			}
		}
		code, body = uiList(user, "GET", "Account/UiHiddenSort", "")
		m = uiListBody(t, "hidden sort", code, body)
		if ids := uiListIDs(t, m); m["sortBy"] != "Account.Name" || reflect.DeepEqual(ids, byID) || reflect.DeepEqual(ids, created) || !reflect.DeepEqual(ids, want) || !reflect.DeepEqual(ids, restListIDs(t, user, "Account", hiddenSort, "limit=2000")) {
			t.Fatal(m["sortBy"], ids)
		}
	})
	t.Run("recent", func(t *testing.T) {
		// D100-19: the Recent list has no sortBy, and its page URLs carry
		// none, by id and by name.
		for _, path := range []string{recent + "?pageSize=1", "Account/__Recent?pageSize=1"} {
			code, body := uiList(user, "GET", path, "")
			m := uiListBody(t, path, code, body)
			next, _ := m["nextPageUrl"].(string)
			current, _ := m["currentPageUrl"].(string)
			if m["sortBy"] != nil || next == "" || current == "" || strings.Contains(next+current, "sortBy") || !strings.Contains(next, "/Account/__Recent?") || !strings.Contains(current, "/Account/__Recent?") {
				t.Fatal(path, m)
			}
		}
	})
	t.Run("filter on a hidden field", func(t *testing.T) {
		restCode, restBody := user.do("GET", "sobjects/Account/listviews/"+filtered+"/results", "", false)
		wantUIBody(t, "REST", restCode, restBody, 400, uiFieldRefused)
		for _, c := range []struct{ method, path, body string }{
			{"GET", filtered, ""},
			{"GET", "Account/UiFiltered?fields=Name", ""},
			{"POST", filtered, "{}"},
		} {
			code, body := uiList(user, c.method, c.path, c.body)
			wantUIBody(t, c.method+" "+c.path, code, body, restCode, restBody.([]any))
		}
	})
}

// TestUIListHiddenLooksMissing: a list the caller can't see answers byte for
// byte as one that doesn't exist (D100-03 to D100-06, D100-12).
func TestUIListHiddenLooksMissing(t *testing.T) {
	f := newWriteFixture(t)
	other := f.newUser("ui-list-hidden", "Standard User")
	other.created("Account", `{"Name":"Read by the other user"}`)
	theirs := lvNamed(t, other, "TheirPrivate", "Private")
	contacts := lvViewID(t, f.readFixture, "Contact", "AllContacts")
	const unknownBase = "00B000000000001"
	unknown := unknownBase + idChecksum(unknownBase)
	t.Run("views", func(t *testing.T) {
		for _, path := range []string{theirs, theirs[:15], "Account/TheirPrivate", "Account/theirprivate", unknown, "Account/NoSuchView", "Account/__SearchResult", "Account/__recent", "NoSuch__c/AllAccounts", "NoSuch__c/__Recent"} {
			for _, c := range []struct{ method, body string }{{"GET", ""}, {"POST", "{}"}} {
				code, body := uiList(f.readFixture, c.method, path, c.body)
				wantUIBody(t, c.method+" "+path, code, body, 404, uiNotFound)
			}
			// list-ui of the view answers the same (Task 7).
			code, body := uiListUI(f.readFixture, path)
			wantUIBody(t, "list-ui "+path, code, body, 404, uiNotFound)
		}
		// The owner reads its own private view, by id and by name.
		for _, path := range []string{theirs, "Account/TheirPrivate"} {
			code, body := uiList(other, "GET", path, "")
			uiListBody(t, path, code, body)
		}
	})
	t.Run("malformed id", func(t *testing.T) {
		// D100-05: checked before the store, which would answer 404.
		bad := unknownBase + "AAA"
		if idChecksum(unknownBase) == "AAA" {
			bad = unknownBase + "BBB"
		}
		for _, raw := range []string{"00Bxyz", "00B0000000000011", bad, f.account, f.account[:15]} {
			code, body := uiList(f.readFixture, "GET", raw, "")
			wantFailure(t, raw, code, body, 400, "ILLEGAL_QUERY_PARAMETER_VALUE")
			if strings.Contains(stringJSON(body), raw) {
				t.Fatal("id echoed", body)
			}
		}
	})
	t.Run("fields", func(t *testing.T) {
		// Compat_Text__c is hidden from the Standard User: in fields and in
		// sortBy it answers as an unknown field; in optionalFields it is left
		// out (D100-12, D100-18).
		for _, q := range []string{"fields=Compat_Text__c", "fields=NoSuch__c", "sortBy=Compat_Text__c", "sortBy=-NoSuch__c"} {
			code, body := uiList(other, "GET", "Account/AllAccounts?"+q, "")
			wantUIBody(t, q, code, body, 400, uiFieldRefused)
		}
		code, body := uiList(other, "GET", "Account/AllAccounts?optionalFields=Name,Compat_Text__c,NoSuch__c", "")
		m := uiListBody(t, "optional", code, body)
		if text := stringJSON(m["records"]); strings.Contains(text, "Compat_Text__c") || strings.Contains(text, "secret") || len(uiListIDs(t, m)) == 0 {
			t.Fatal(text)
		}
		// A bare name equal to its object is a field of that object
		// (Contact.Contact), not the object itself (D100-11).
		for _, q := range []string{"fields=Contact", "fields=Contact.Contact", "sortBy=Contact"} {
			code, body := uiList(f.readFixture, "GET", "Contact/AllContacts?"+q, "")
			wantUIBody(t, q, code, body, 400, uiFieldRefused)
		}
		code, body = uiList(f.readFixture, "GET", "Contact/AllContacts?fields=Contact.LastName,LastName", "")
		if m := uiListBody(t, "LastName", code, body); !reflect.DeepEqual(m["fields"], []any{"Contact.LastName", "Contact.LastName"}) {
			t.Fatal(m["fields"])
		}
	})
	t.Run("hidden object", func(t *testing.T) {
		code, unknownObject := uiList(other, "GET", "NoSuch__c/AllContacts", "")
		wantUIBody(t, "unknown object", code, unknownObject, 404, uiNotFound)
		f.revoke("Standard User", "Contact")
		for _, path := range []string{contacts, "Contact/AllContacts", "Contact/__Recent"} {
			code, body := uiList(other, "GET", path, "")
			wantUIBody(t, path, code, body, 404, uiNotFound)
		}
	})
}

// TestUIListTenantIsolation: another tenant's list view, by id or by name,
// is the one 404, also on the records role, where row-level security binds.
func TestUIListTenantIsolation(t *testing.T) {
	f, g := newReadFixture(t), newReadFixture(t)
	if f.tenant == g.tenant {
		t.Fatal("one tenant", f.tenant)
	}
	gView := lvCreate(t, g, "Account", "Everyone")
	fView := lvCreate(t, f, "Account", "Everyone")
	for _, id := range []string{gView, lvViewID(t, g, "Account", "AllAccounts")} {
		for _, c := range []struct{ method, body string }{{"GET", ""}, {"POST", "{}"}} {
			code, body := uiList(f, c.method, id, c.body)
			wantUIBody(t, c.method+" another tenant's view", code, body, 404, uiNotFound)
		}
	}
	// A name only g's tenant has answers f as an unknown one.
	gOnly := lvNamed(t, g, "OnlyOtherTenant", "Everyone")
	for _, c := range []struct{ method, body string }{{"GET", ""}, {"POST", "{}"}} {
		code, body := uiList(f, c.method, "Account/OnlyOtherTenant", c.body)
		wantUIBody(t, c.method+" another tenant's name", code, body, 404, uiNotFound)
	}
	// The same name in f's tenant is f's own view, with f's records only.
	code, body := uiList(f, "GET", "Account/SavedEveryone", "")
	m := uiListBody(t, "own view", code, body)
	if ref, _ := m["listReference"].(map[string]any); ref["id"] != fView || slices.Contains(uiListIDs(t, m), g.account) {
		t.Fatal(m)
	}
	rt, e := OpenRuntime(context.Background(), StoreConfig{RecordsURL: os.Getenv("TEST_RECORDS_URL"), IdentityURL: os.Getenv("TEST_IDENTITY_URL")})
	if e != nil {
		t.Fatal(e)
	}
	defer rt.Close()
	lp := uiapi.ListParams{Page: uiapi.Page{Size: 2}}
	for _, c := range []struct {
		p    Principal
		seen bool
	}{{Principal{Tenant: g.tenant, User: g.user}, true}, {Principal{Tenant: f.tenant, User: f.user}, false}} {
		// By id and, with byName, by the name only g's tenant has.
		for _, form := range []struct {
			object, idOrName, want string
			byName                 bool
		}{{"", gView, gView, false}, {"Account", "OnlyOtherTenant", gOnly, true}} {
			var coll map[string]any
			var got error
			e := rt.within(context.Background(), c.p, func(s *Store, p Principal) error {
				_, coll, got = s.uiListTx(context.Background(), p, form.object, form.idOrName, form.byName, lp, uiapi.ListPaging)
				return nil
			})
			switch {
			case e != nil:
				t.Fatal(e)
			case c.seen && (got != nil || jsonMap(t, coll)["listReference"].(map[string]any)["id"] != form.want):
				t.Fatalf("as tenant %s, byName %v: %v %v", c.p.Tenant, form.byName, coll, got)
			case !c.seen && (coll != nil || !reflect.DeepEqual(uiErrorEntry(got), uiErrorEntry(uiapi.NotFound()))):
				t.Fatalf("as tenant %s, byName %v: %v %v", c.p.Tenant, form.byName, coll, got)
			}
		}
	}
}

// TestUIListEngineErrorsMapped: a tree the binder refuses answers REST's
// fixed list view body, never the engine's text. A describe that names a
// field the catalog lacks lets the path pass the checks, so the binder
// refuses the tree uiListPage appended it to.
func TestUIListEngineErrorsMapped(t *testing.T) {
	f := newWriteFixture(t)
	view := lvCreate(t, f.readFixture, "Account", "Everyone")
	params := func(fields ...string) uiapi.ListParams {
		return uiapi.ListParams{Fields: fields, Page: uiapi.Page{Size: 2}}
	}
	e := as(t, f, f.user, func(s *Store, p Principal) error {
		ctx := context.Background()
		o, e := p.Catalog.Object("Account")
		if e != nil {
			return e
		}
		v, e := listviews.Get(ctx, s.tx, p, o.Name, view)
		if e != nil {
			return e
		}
		real := uiDescriber(p)
		if _, coll, e := s.uiListPage(ctx, p, o, v, params("Account.Name"), uiapi.ListPaging, real); e != nil || coll == nil {
			t.Fatal("control read", e)
		}
		forged := func(object string) (records.Object, bool) {
			d, ok := real(object)
			if ok && object == "Account" {
				d.Fields = append(slices.Clone(d.Fields), metadata.Field{Name: "NoSuch__c", Type: "string"})
			}
			return d, ok
		}
		_, coll, e := s.uiListPage(ctx, p, o, v, params("Account.NoSuch__c"), uiapi.ListPaging, forged)
		entry := uiErrorEntry(e)
		if text := stringJSON(entry.Result); coll != nil || entry.StatusCode != 400 || text != `[{"errorCode":"FIELD_INTEGRITY_EXCEPTION","message":"Invalid list view query"}]` {
			t.Fatal("forged read", coll, e)
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
}
