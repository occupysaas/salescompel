package platform

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/uiapi"
)

// TestUILookupHiddenLooksMissing (Security 6, D100-03, D100-38): a hidden
// object, a hidden field, a non-reference field and an unknown one answer
// byte for byte alike; a hidden targetApiName answers as an unknown one.
func TestUILookupHiddenLooksMissing(t *testing.T) {
	f := newWriteFixture(t)
	other := f.newUser("ui-lookup-hidden", "Standard User")
	unknown := uiLookupSend(other, "POST", "Contact/NoSuch", "{}")
	var unknownBody any
	if e := json.Unmarshal(unknown.Body.Bytes(), &unknownBody); e != nil {
		t.Fatal(e)
	}
	wantUIBody(t, "unknown field", unknown.Code, unknownBody, 404, uiNotFound)
	same := func(t *testing.T, path string) {
		t.Helper()
		w := uiLookupSend(other, "POST", path, "{}")
		if w.Code != 404 || w.Body.String() != unknown.Body.String() {
			t.Fatalf("%s: %d %s, want %s", path, w.Code, w.Body.String(), unknown.Body.String())
		}
	}
	for _, path := range []string{"Contact/AccountId", "Opportunity/AccountId", "Contact/AccountId?targetApiName=Account"} {
		if w := uiLookupSend(other, "POST", path, "{}"); w.Code != 200 {
			t.Fatal("before anything is hidden", path, w.Code, w.Body.String())
		}
	}
	t.Run("not a visible reference", func(t *testing.T) {
		for _, path := range []string{"Contact/LastName", "Contact/Id", "Contact/NoSuch__c", "Contact/Account", "Contact/Account.Name", "NoSuch__c/AccountId", "NoSuch__c/AccountId?searchType=TypeAhead&q=Acm"} {
			same(t, path)
		}
	})
	t.Run("hidden field", func(t *testing.T) {
		uiHideField(t, f.readFixture, "Opportunity.AccountId")
		same(t, "Opportunity/AccountId")
		same(t, "Opportunity/AccountId?searchType=Search&q=Ac")
	})
	t.Run("hidden target", func(t *testing.T) {
		f.revoke("Standard User", "Account")
		hidden := uiLookupSend(other, "POST", "Contact/AccountId?targetApiName=Account", "{}")
		missing := uiLookupSend(other, "POST", "Contact/AccountId?targetApiName=NoSuch__c", "{}")
		if hidden.Code != 400 || hidden.Body.String() != missing.Body.String() {
			t.Fatal(hidden.Code, hidden.Body.String(), missing.Body.String())
		}
		// Without targetApiName the field has no visible target left.
		m := uiLookup(t, other, "Contact/AccountId")
		info := m["metadata"].(map[string]any)["AccountId"].(map[string]any)["targetInfo"].(map[string]any)
		if results := m["lookupResults"].(map[string]any); len(results) != 0 || len(info) != 0 {
			t.Fatal(m)
		}
	})
	t.Run("hidden object", func(t *testing.T) {
		f.revoke("Standard User", "Contact")
		same(t, "Contact/AccountId")
	})
}

// TestUILookupSharing (Security 6, D100-42, D100-43): lookup results hold
// only records the caller can read, also one made recent before sharing hid
// it; a target without a readable name field answers an empty collection; a
// sourceRecord id is never looked up; a target REST's retrieve check refuses
// is no target. Its subtests share one tenant.
func TestUILookupSharing(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Account", "Read")
	user := f.newUser("ui-lookup-sharing", "Standard User")
	own := user.created("Account", `{"Name":"Quill own"}`)
	hidden := f.readFixture.created("Account", `{"Name":"Quill hidden"}`)
	forgetViews(t, f.readFixture)
	for _, id := range []string{own, hidden} {
		if code, body := uiRecord(user, id, "fields=Account.Name&updateMru=true"); code != 200 {
			t.Fatal(code, body)
		}
	}
	if got := uiLookupIDs(t, user, "Contact/AccountId", "Account"); !reflect.DeepEqual(got, []string{hidden, own}) {
		t.Fatal("before sharing hides it", got)
	}
	setOWD(t, f, "Account", "None")
	t.Run("hidden by sharing", func(t *testing.T) {
		// The admin's read below shows that the search index sees records
		// created through REST within the test. With pageSize=1 a hidden row
		// takes no page slot in any search type: TypeAhead orders "Quill
		// hidden" before "Quill own".
		for _, q := range []string{"", "?pageSize=1", "?searchType=TypeAhead&q=Quill", "?searchType=TypeAhead&q=Quill&pageSize=1", "?searchType=Search&q=Quill", "?searchType=Search&q=Quill&pageSize=1"} {
			coll := uiLookupResults(t, uiLookup(t, user, "Contact/AccountId"+q), "Account")
			if got := uiListIDs(t, coll); !reflect.DeepEqual(got, []string{own}) || coll["nextPageToken"] != nil {
				t.Fatal(q, got, coll)
			}
		}
		for _, q := range []string{"?searchType=TypeAhead&q=Quill", "?searchType=Search&q=Quill"} {
			if got := uiLookupIDs(t, f.readFixture, "Contact/AccountId"+q, "Account"); !slices.Contains(got, hidden) || !slices.Contains(got, own) {
				t.Fatal("admin", q, got)
			}
		}
	})
	t.Run("source record", func(t *testing.T) {
		null := uiLookupSend(user, "POST", "Contact/AccountId", `{"sourceRecord":{"fields":{"Id":null}}}`)
		if null.Code != 200 {
			t.Fatal(null.Code, null.Body.String())
		}
		for _, id := range []string{hidden, hidden[:15], uiRelUnknown(hidden), own} {
			w := uiLookupSend(user, "POST", "Contact/AccountId", `{"sourceRecord":{"fields":{"Id":"`+id+`"}}}`)
			if w.Code != 200 || w.Body.String() != null.Body.String() {
				t.Fatalf("%s: %d %s, want %s", id, w.Code, w.Body.String(), null.Body.String())
			}
		}
	})
	t.Run("hidden name field", func(t *testing.T) {
		// No profile can hide a name field (metadata.Permissionable), so a
		// describe without Account's name fields stands in for one.
		e := as(t, f, user.user, func(s *Store, p Principal) error {
			ctx := context.Background()
			real := uiRelatedDescriber(p)
			forged := func(object string) (records.Object, bool) {
				d, ok := real(object)
				if ok && object == "Account" {
					d.Fields = slices.DeleteFunc(slices.Clone(d.Fields), func(fd metadata.Field) bool { return fd.NameField })
				}
				return d, ok
			}
			for _, raw := range []string{"searchType=Recent", "searchType=TypeAhead&q=Quill", "searchType=Search&q=Quill"} {
				req := uiLookupRequest(t, raw)
				if coll, e := s.uiLookupPage(ctx, p, real, "Account", req); e != nil || coll["count"] != 1 {
					t.Fatal("control read", raw, coll, e)
				}
				coll, e := s.uiLookupPage(ctx, p, forged, "Account", req)
				if e != nil || coll["count"] != 0 || len(coll["records"].([]uiapi.Record)) != 0 {
					t.Fatal("no name field", raw, coll, e)
				}
			}
			return nil
		})
		if e != nil {
			t.Fatal(e)
		}
	})
	t.Run("retrieve check", func(t *testing.T) {
		// D100-38: no seeded target is refused, so the caller's catalog is
		// copied with Account marked so.
		e := as(t, f, f.user, func(s *Store, p Principal) error {
			ctx := context.Background()
			req := uiLookupRequest(t, "searchType=TypeAhead&q=Quill")
			read := func(p Principal) map[string]map[string]any {
				body, e := s.uiLookupTx(ctx, p, uiRelatedDescriber(p), "Contact", "AccountId", req)
				if e != nil {
					t.Fatal(e)
				}
				return body["lookupResults"].(map[string]map[string]any)
			}
			if results := read(p); results["Account"] == nil {
				t.Fatal("control read", results)
			}
			no, marked := false, *p.Catalog
			marked.Objects = slices.Clone(marked.Objects)
			for i := range marked.Objects {
				if marked.Objects[i].Name == "Account" {
					marked.Objects[i].Retrieveable = &no
				}
			}
			p.Catalog = &marked
			if results := read(p); len(results) != 0 {
				t.Fatal("target not retrievable", results)
			}
			req.Target = "Account"
			_, e := s.uiLookupTx(ctx, p, uiRelatedDescriber(p), "Contact", "AccountId", req)
			if entry := uiErrorEntry(e); entry.StatusCode != 400 || stringJSON(entry.Result) != `[{"errorCode":"ILLEGAL_QUERY_PARAMETER_VALUE","message":"Invalid query parameter value"}]` {
				t.Fatal("targetApiName not retrievable", e)
			}
			return nil
		})
		if e != nil {
			t.Fatal(e)
		}
	})
}

// TestUIListTenantIsolationLookups (Security 8): another tenant's records
// never appear in a lookup, also through a forged recent id and on the
// records role, where row-level security binds; another tenant's
// sourceRecord id answers as null does (D100-42).
func TestUIListTenantIsolationLookups(t *testing.T) {
	f, g := newReadFixture(t), newReadFixture(t)
	if f.tenant == g.tenant {
		t.Fatal("one tenant", f.tenant)
	}
	forgetViews(t, f)
	forgetViews(t, g)
	for _, c := range []readFixture{g, f} {
		if code, body := uiRecord(c, c.account, "fields=Account.Name&updateMru=true"); code != 200 {
			t.Fatal(code, body)
		}
	}
	// A forged row: f's user, f's Account object, g's record.
	tag, e := f.s.pool.Exec(context.Background(), `INSERT INTO sc_ui.recent_views(tenant_id,user_id,object_id,record_id,viewed_at)
		SELECT $1,$2,id,$3,clock_timestamp() FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Account'`, f.tenant, f.user, g.account)
	if e != nil || tag.RowsAffected() != 1 {
		t.Fatal("forged row", tag.RowsAffected(), e)
	}
	// Both fixtures' Accounts are named "Read fixture"; the search index
	// sees them, as each fixture's own read shows.
	for _, q := range []string{"", "?searchType=TypeAhead&q=Read", "?searchType=Search&q=Read"} {
		for _, c := range []readFixture{f, g} {
			if got := uiLookupIDs(t, c, "Contact/AccountId"+q, "Account"); !reflect.DeepEqual(got, []string{c.account}) {
				t.Fatal(c.tenant, q, got)
			}
		}
	}
	null := uiLookupSend(f, "POST", "Contact/AccountId", `{"sourceRecord":{"fields":{"Id":null}}}`)
	theirs := uiLookupSend(f, "POST", "Contact/AccountId", `{"sourceRecord":{"fields":{"Id":"`+g.account+`"}}}`)
	if null.Code != 200 || theirs.Code != 200 || theirs.Body.String() != null.Body.String() {
		t.Fatal(null.Code, null.Body.String(), theirs.Body.String())
	}
	rt, e := OpenRuntime(context.Background(), StoreConfig{RecordsURL: os.Getenv("TEST_RECORDS_URL"), IdentityURL: os.Getenv("TEST_IDENTITY_URL")})
	if e != nil {
		t.Fatal(e)
	}
	defer rt.Close()
	for _, c := range []struct {
		p    Principal
		want string
	}{{Principal{Tenant: f.tenant, User: f.user}, f.account}, {Principal{Tenant: g.tenant, User: g.user}, g.account}} {
		for _, raw := range []string{"searchType=Recent", "searchType=TypeAhead&q=Read", "searchType=Search&q=Read"} {
			req := uiLookupRequest(t, raw)
			var body map[string]any
			e := rt.within(context.Background(), c.p, func(s *Store, p Principal) error {
				var got error
				body, got = s.uiLookupTx(context.Background(), p, uiRelatedDescriber(p), "Contact", "AccountId", req)
				return got
			})
			if e != nil {
				t.Fatal(c.p.Tenant, raw, e)
			}
			if got := uiListIDs(t, uiLookupResults(t, jsonMap(t, body), "Account")); !reflect.DeepEqual(got, []string{c.want}) {
				t.Fatal(c.p.Tenant, raw, got)
			}
		}
	}
}

// TestUIListUseLookups (D100-10): a lookup records nothing: no record view
// and no list view use, for every search type and a refused request.
func TestUIListUseLookups(t *testing.T) {
	f := newReadFixture(t)
	ctx := context.Background()
	if _, e := f.s.pool.Exec(ctx, "DELETE FROM sc_ui.recent_list_views WHERE tenant_id=$1", f.tenant); e != nil {
		t.Fatal(e)
	}
	forgetViews(t, f)
	for _, path := range []string{"Contact/AccountId", "Contact/AccountId?searchType=TypeAhead&q=Rea", "Contact/AccountId?searchType=Search&q=Read", "Task/WhoId", "Account/OwnerId?searchType=Search&q=Ad"} {
		uiLookup(t, f, path)
	}
	if w := uiLookupSend(f, "POST", "Contact/AccountId", `{"sourceRecord":{"fields":{"Id":"`+f.account+`"}}}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if code, body := f.do("POST", "ui-api/lookups/Contact/AccountId?orderBy=Name", "{}", false); code != 400 {
		t.Fatal(code, body)
	}
	for _, table := range []string{"sc_ui.recent_list_views", "sc_ui.recent_views"} {
		var n int
		if e := f.s.pool.QueryRow(ctx, "SELECT count(*)::int FROM "+table+" WHERE tenant_id=$1", f.tenant).Scan(&n); e != nil || n != 0 {
			t.Fatal(table, n, e)
		}
	}
	if ids := recentIDs(t, f, ""); len(ids) != 0 {
		t.Fatal("records viewed", ids)
	}
	// A Recent lookup that reads a viewed record leaves its view as it was:
	// neither a new row nor a later viewed_at.
	if code, body := uiRecord(f, f.account, "fields=Account.Name&updateMru=true"); code != 200 {
		t.Fatal(code, body)
	}
	viewed := func() (n int, at string) {
		t.Helper()
		if e := f.s.pool.QueryRow(ctx, "SELECT count(*)::int, coalesce(max(viewed_at)::text,'') FROM sc_ui.recent_views WHERE tenant_id=$1", f.tenant).Scan(&n, &at); e != nil {
			t.Fatal(e)
		}
		return n, at
	}
	n, at := viewed()
	if got := uiLookupIDs(t, f, "Contact/AccountId", "Account"); !reflect.DeepEqual(got, []string{f.account}) {
		t.Fatal("recent", got)
	}
	if n2, at2 := viewed(); n != 1 || n2 != n || at2 != at {
		t.Fatal("view recorded", n, at, n2, at2)
	}
}

// TestUIListEngineErrorsMappedLookups (Security 12, D100-41): a TypeAhead
// tree the binder refuses and a Search tree search.Execute refuses answer
// the fixed body, never the engine's text. A describe whose first name field
// is one the catalog lacks lets the paths pass the checks, so the engine
// refuses the tree uiLookupPage built.
func TestUIListEngineErrorsMappedLookups(t *testing.T) {
	f := newWriteFixture(t)
	e := as(t, f, f.user, func(s *Store, p Principal) error {
		ctx := context.Background()
		real := uiRelatedDescriber(p)
		forged := func(object string) (records.Object, bool) {
			d, ok := real(object)
			if ok && object == "Account" {
				d.Fields = append([]metadata.Field{{Name: "NoSuch__c", Type: "string", NameField: true}}, d.Fields...)
			}
			return d, ok
		}
		for _, raw := range []string{"searchType=TypeAhead&q=Wri", "searchType=Search&q=Wr"} {
			req := uiLookupRequest(t, raw)
			if coll, e := s.uiLookupPage(ctx, p, real, "Account", req); e != nil || coll == nil {
				t.Fatal("control read", raw, e)
			}
			coll, e := s.uiLookupPage(ctx, p, forged, "Account", req)
			entry := uiErrorEntry(e)
			if text := stringJSON(entry.Result); coll != nil || entry.StatusCode != 400 || text != `[{"errorCode":"INVALID_FIELD","message":"Field is unavailable"}]` {
				t.Fatal("forged read", raw, coll, e)
			}
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
}
