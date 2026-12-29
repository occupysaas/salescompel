package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/uiapi"
)

// uiRelEntries is the raw JSON of each entry of a related-list-records
// batch, sent as method to path with body as f.
func uiRelEntries(t *testing.T, f readFixture, method, path, body string) []json.RawMessage {
	t.Helper()
	w := uiRelRecordsSend(f, method, path, body)
	var m struct {
		Results []json.RawMessage `json:"results"`
	}
	if e := json.Unmarshal(w.Body.Bytes(), &m); w.Code != 200 || e != nil {
		t.Fatalf("%s %s: %d %s %v", method, path, w.Code, w.Body.String(), e)
	}
	return m.Results
}

// TestUIRelatedSharing: a related list's rows are exactly the ids the app's
// related-list query (web/src/records/related-state.ts) gives the caller
// through REST: a Contact sharing hides is absent (D100-32).
func TestUIRelatedSharing(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Account", "Read")
	setOWD(t, f, "Contact", "None")
	user := f.newUser("ui-related-sharing", "Standard User")
	// The user may add Contacts to an Account it reads through the Read
	// default; the admin's Contact stays hidden from it.
	mine := uiRelContacts(t, f, user.user, f.account, "Mine A", "Mine B")
	hidden := mustCreate(t, f, f.user, "Contact", map[string]any{"AccountId": f.account, "LastName": "Hidden by sharing"})
	// The app's query for the layout's Contacts list (relatedQuery in
	// web/src/records/layout.ts), its columns cut to Id and Name.
	soql := "SELECT Id, Name FROM Contact WHERE AccountId = '" + f.account + "' ORDER BY Name NULLS LAST, Id"
	for _, c := range []struct {
		what string
		as   readFixture
		want []string
	}{
		{"user", user, mine},
		{"admin", f.readFixture, []string{hidden, mine[0], mine[1]}},
	} {
		code, res := c.as.query(soql)
		if code != 200 {
			t.Fatal(c.what, code, res)
		}
		rest := []string{}
		for _, raw := range res.(map[string]any)["records"].([]any) {
			rest = append(rest, raw.(map[string]any)["Id"].(string))
		}
		code, body := uiRelRecords(c.as, "GET", f.account+"/Contacts", "")
		ids := uiListIDs(t, uiListBody(t, c.what, code, body))
		if !reflect.DeepEqual(ids, rest) || !reflect.DeepEqual(ids, c.want) {
			t.Fatalf("%s: %v, REST %v, want %v", c.what, ids, rest, c.want)
		}
		// Page by page too: a hidden row takes no place.
		code, body = uiRelRecords(c.as, "GET", f.account+"/Contacts?pageSize=1&pageToken=1", "")
		if page := uiListIDs(t, uiListBody(t, c.what+" page", code, body)); !reflect.DeepEqual(page, c.want[1:2]) {
			t.Fatalf("%s page 2: %v, want %v", c.what, page, c.want[1:2])
		}
	}
}

// TestUIRelatedRecordsHiddenLooksMissing: a parent record, parent object,
// related list, child object or reference field the caller can't see answers
// byte for byte as an unknown one, also in batch entries (D100-03, D100-27).
func TestUIRelatedRecordsHiddenLooksMissing(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Account", "None")
	other := f.newUser("ui-relrec-hidden", "Standard User")
	own := mustCreate(t, f, other.user, "Account", map[string]any{"Name": "Read by the other user"})
	uiRelContacts(t, f, other.user, own, "Theirs")
	unknown := uiRelUnknown(own)
	entry := `{"relatedListParameters":[{"relatedListId":"Contacts"}]}`
	forms := func(parent, list string) [][3]string {
		return [][3]string{{"GET", parent + "/" + list, ""}, {"POST", parent + "/" + list, "{}"}, {"GET", "batch/" + parent + "/" + list, ""}, {"POST", "batch/" + parent, entry}}
	}
	// same fails unless each form of hidden answers 404 with the body the
	// same form of unknown answers.
	same := func(t *testing.T, hidden, unknown [][3]string) {
		t.Helper()
		for i := range hidden {
			h := uiRelRecordsSend(other, hidden[i][0], hidden[i][1], hidden[i][2])
			u := uiRelRecordsSend(other, unknown[i][0], unknown[i][1], unknown[i][2])
			if h.Code != 404 || u.Code != 404 || h.Body.String() != u.Body.String() {
				t.Fatalf("%v: %d %s; %v: %d %s", hidden[i], h.Code, h.Body.String(), unknown[i], u.Code, u.Body.String())
			}
		}
	}
	// batchOf is the statuses of a GET and a POST batch of own; every 404 entry must be,
	// byte for byte, the entry an unknown list gets.
	// The POST batch is checked the same way, entry by entry, and must give
	// the GET batch's statuses.
	postOf := func(names ...string) string {
		entries := make([]string, len(names))
		for i, n := range names {
			entries[i] = `{"relatedListId":"` + n + `"}`
		}
		return `{"relatedListParameters":[` + strings.Join(entries, ",") + `]}`
	}
	batchOf := func(t *testing.T, names string) []int {
		t.Helper()
		var statuses []int
		for _, form := range []struct{ method, path, body, unknown string }{
			{"GET", "batch/" + own + "/" + names, "", "batch/" + own + "/NoSuch"},
			{"POST", "batch/" + own, postOf(strings.Split(names, ",")...), postOf("NoSuch")},
		} {
			var unknownEntry json.RawMessage
			if form.method == "GET" {
				unknownEntry = uiRelEntries(t, other, "GET", form.unknown, "")[0]
			} else {
				unknownEntry = uiRelEntries(t, other, "POST", "batch/"+own, form.unknown)[0]
			}
			var got []int
			for _, e := range uiRelEntries(t, other, form.method, form.path, form.body) {
				var head struct {
					StatusCode int `json:"statusCode"`
				}
				if err := json.Unmarshal(e, &head); err != nil {
					t.Fatal(err)
				}
				if head.StatusCode == 404 && !bytes.Equal(e, unknownEntry) {
					t.Fatalf("%s %s: entry %s, want %s", form.method, names, e, unknownEntry)
				}
				got = append(got, head.StatusCode)
			}
			if statuses != nil && !slices.Equal(got, statuses) {
				t.Fatalf("%s %s: statuses %v, GET gave %v", form.method, names, got, statuses)
			}
			statuses = got
		}
		return statuses
	}
	if code, body := uiRelRecords(other, "GET", own+"/Contacts", ""); code != 200 || len(uiListIDs(t, uiListBody(t, "baseline", code, body))) != 1 {
		t.Fatal("baseline", code, body)
	}
	t.Run("parent hidden by sharing", func(t *testing.T) {
		same(t, forms(f.account, "Contacts"), forms(unknown, "Contacts"))
	})
	t.Run("unknown list", func(t *testing.T) {
		same(t, [][3]string{{"GET", own + "/NoSuch", ""}, {"POST", own + "/NoSuch", "{}"}}, forms(unknown, "Contacts")[:2])
	})
	t.Run("hidden reference field", func(t *testing.T) {
		if code, body := uiRelRecords(other, "GET", own+"/Opportunities", ""); code != 200 {
			t.Fatal("Opportunities before AccountId is hidden", code, body)
		}
		if got := batchOf(t, "Opportunities,NoSuch,Contacts"); !slices.Equal(got, []int{200, 404, 200}) {
			t.Fatal("batch before AccountId is hidden", got)
		}
		// Shown again at the end, so the last subtest reads Opportunities.
		defer uiHideFieldUndo(t, f.readFixture, "Opportunity.AccountId")()
		same(t, forms(own, "Opportunities")[:2], forms(own, "NoSuch")[:2])
		if got := batchOf(t, "Opportunities,NoSuch,Contacts"); !slices.Equal(got, []int{404, 404, 200}) {
			t.Fatal("batch", got)
		}
	})
	t.Run("placed list the layout leaves out", func(t *testing.T) {
		// As in TestUIRelatedHiddenLooksMissing: Contacts with Email as its only
		// column, then Email hidden, is not served as a child relationship
		// either (D100-27). The default layout comes back at the end.
		setAccountLayout := func(body layout.Body) {
			t.Helper()
			raw, e := json.Marshal(body)
			if e != nil {
				t.Fatal(e)
			}
			if _, e := f.s.SetLayout(context.Background(), f.tenant, "Account", "Account Layout", raw); e != nil {
				t.Fatal(e)
			}
		}
		body := layout.DefaultBody("Account")
		for i := range body.Related {
			if body.Related[i].Relationship == "Contacts" {
				body.Related[i].Columns, body.Related[i].Sort = []string{"Email"}, "Email"
			}
		}
		setAccountLayout(body)
		defer setAccountLayout(layout.DefaultBody("Account"))
		uiHideField(t, f.readFixture, "Contact.Email")
		same(t, forms(own, "Contacts")[:2], forms(own, "NoSuch")[:2])
		if got := batchOf(t, "Contacts,NoSuch"); !slices.Equal(got, []int{404, 404}) {
			t.Fatal("batch", got)
		}
	})
	t.Run("hidden child object", func(t *testing.T) {
		if code, body := uiRelRecords(other, "GET", own+"/Contacts", ""); code != 200 {
			t.Fatal("Contacts with the default layout", code, body)
		}
		f.revoke("Standard User", "Contact")
		same(t, forms(own, "Contacts")[:2], forms(own, "NoSuch")[:2])
		if got := batchOf(t, "Contacts,NoSuch"); !slices.Equal(got, []int{404, 404}) {
			t.Fatal("batch", got)
		}
	})
	t.Run("parent object not readable", func(t *testing.T) {
		// Opportunities answers 200 until the parent object is revoked, so the
		// 404s below come from the parent.
		if code, body := uiRelRecords(other, "GET", own+"/Opportunities", ""); code != 200 {
			t.Fatal("Opportunities before Account is revoked", code, body)
		}
		f.revoke("Standard User", "Account")
		same(t, forms(own, "Opportunities"), forms(unknown, "Opportunities"))
	})
}

// uiHideFieldUndo hides field for the tenant as uiHideField does and returns
// a func that gives every permission row of it back its stored read and edit
// flags.
func uiHideFieldUndo(t *testing.T, f readFixture, field string) func() {
	t.Helper()
	ctx := context.Background()
	type flags struct {
		id         string
		read, edit bool
	}
	rows, e := f.s.pool.Query(ctx, `SELECT id, permissions_read, permissions_edit FROM sc_setup.field_permissions WHERE tenant_id=$1 AND field=$2`, f.tenant, field)
	if e != nil {
		t.Fatal(e)
	}
	var stored []flags
	for rows.Next() {
		var row flags
		if e := rows.Scan(&row.id, &row.read, &row.edit); e != nil {
			t.Fatal(e)
		}
		stored = append(stored, row)
	}
	if rows.Close(); rows.Err() != nil {
		t.Fatal(rows.Err())
	}
	uiHideField(t, f, field)
	return func() {
		t.Helper()
		for _, row := range stored {
			if _, e := f.s.pool.Exec(ctx, `UPDATE sc_setup.field_permissions SET permissions_read=$3, permissions_edit=$4 WHERE tenant_id=$1 AND id=$2`, f.tenant, row.id, row.read, row.edit); e != nil {
				t.Fatal(e)
			}
		}
		if _, e := f.s.pool.Exec(ctx, `UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1`, f.tenant); e != nil {
			t.Fatal(e)
		}
	}
}

// TestUIRelatedDescriber: the related-list-records reads take their
// describe from uiRelatedDescriber, and a tree the binder refuses answers
// the fixed body. Its two subtests share one tenant.
func TestUIRelatedDescriber(t *testing.T) {
	f := newWriteFixture(t)
	uiRelContacts(t, f, f.user, f.account, "Alpha")
	// A related list whose child object REST's retrieve check refuses is not
	// found (D100-27). No seeded child object is refused, so the caller's
	// catalog is copied with Contact marked so.
	t.Run("retrieve check", func(t *testing.T) {
		e := as(t, f, f.user, func(s *Store, p Principal) error {
			ctx := context.Background()
			read := func(p Principal) (map[string]any, error) {
				d := uiRelatedDescriber(p)
				parent, e := s.uiRelatedParentTx(ctx, p, d, f.account)
				if e != nil {
					return nil, e
				}
				return s.uiRelatedPage(ctx, p, d, parent, "Contacts", uiapi.ListParams{Page: uiapi.Page{Size: 2}}, uiapi.RelatedPaging)
			}
			if coll, e := read(p); e != nil || coll == nil {
				t.Fatal("control read", e)
			}
			no, marked := false, *p.Catalog
			marked.Objects = slices.Clone(marked.Objects)
			for i := range marked.Objects {
				if marked.Objects[i].Name == "Contact" {
					marked.Objects[i].Retrieveable = &no
				}
			}
			p.Catalog = &marked
			if coll, e := read(p); coll != nil || !uiIsNotFound(e) {
				t.Fatal("child not retrievable", coll, e)
			}
			return nil
		})
		if e != nil {
			t.Fatal(e)
		}
	})
	// A tree the binder refuses answers the fixed INVALID_FIELD body, never
	// the engine's text. A describe that names a field the catalog lacks
	// lets the path pass the checks, so the binder refuses the tree
	// uiRelatedPage built.
	t.Run("engine errors mapped", func(t *testing.T) {
		params := func(fields ...string) uiapi.ListParams {
			return uiapi.ListParams{Fields: fields, Page: uiapi.Page{Size: 2}}
		}
		e := as(t, f, f.user, func(s *Store, p Principal) error {
			ctx := context.Background()
			real := uiRelatedDescriber(p)
			parent, e := s.uiRelatedParentTx(ctx, p, real, f.account)
			if e != nil {
				return e
			}
			if coll, e := s.uiRelatedPage(ctx, p, real, parent, "Contacts", params("Contact.LastName"), uiapi.RelatedPaging); e != nil || coll == nil {
				t.Fatal("control read", e)
			}
			forged := func(object string) (records.Object, bool) {
				d, ok := real(object)
				if ok && object == "Contact" {
					d.Fields = append(slices.Clone(d.Fields), metadata.Field{Name: "NoSuch__c", Type: "string"})
				}
				return d, ok
			}
			coll, e := s.uiRelatedPage(ctx, p, forged, parent, "Contacts", params("Contact.NoSuch__c"), uiapi.RelatedPaging)
			entry := uiErrorEntry(e)
			if text := stringJSON(entry.Result); coll != nil || entry.StatusCode != 400 || text != `[{"errorCode":"INVALID_FIELD","message":"Field is unavailable"}]` {
				t.Fatal("forged read", coll, e)
			}
			return nil
		})
		if e != nil {
			t.Fatal(e)
		}
	})
}

// TestUIListUseRelated: related-list-records records nothing: no list view
// use and no record view (D100-10).
func TestUIListUseRelated(t *testing.T) {
	f := newWriteFixture(t)
	a := f.readFixture
	uiRelContacts(t, f, f.user, f.account, "Alpha")
	ctx := context.Background()
	if _, e := f.s.pool.Exec(ctx, "DELETE FROM sc_ui.recent_list_views WHERE tenant_id=$1", f.tenant); e != nil {
		t.Fatal(e)
	}
	forgetViews(t, a)
	for _, c := range [][3]string{
		{"GET", f.account + "/Contacts", ""},
		{"POST", f.account + "/Contacts", "{}"},
		{"GET", "batch/" + f.account + "/Contacts,Opportunities", ""},
		{"POST", "batch/" + f.account, `{"relatedListParameters":[{"relatedListId":"Contacts"}]}`},
	} {
		if w := uiRelRecordsSend(a, c[0], c[1], c[2]); w.Code != 200 {
			t.Fatal(c, w.Code, w.Body.String())
		}
	}
	for _, table := range []string{"sc_ui.recent_list_views", "sc_ui.recent_views"} {
		var n int
		if e := f.s.pool.QueryRow(ctx, "SELECT count(*)::int FROM "+table+" WHERE tenant_id=$1", f.tenant).Scan(&n); e != nil || n != 0 {
			t.Fatal(table, n, e)
		}
	}
	if ids := recentIDs(t, a, ""); len(ids) != 0 {
		t.Fatal("records viewed", ids)
	}
	for _, object := range []string{"Account", "Contact"} {
		out := lvRequest(t, a, "GET", "sobjects/"+object+"/listviews/recent", nil, 200).(map[string]any)
		if used, _ := out["listviews"].([]any); len(used) != 0 {
			t.Fatal("list views used", object, used)
		}
	}
}

// TestUIListTenantIsolationRelated: another tenant's parent record answers
// as an unknown one, also on the records role, where row-level security
// binds (D100-03, Security 8).
func TestUIListTenantIsolationRelated(t *testing.T) {
	f, g := newReadFixture(t), newReadFixture(t)
	if f.tenant == g.tenant {
		t.Fatal("one tenant", f.tenant)
	}
	if code, body := uiRelRecords(g, "GET", g.account+"/Contacts", ""); code != 200 {
		t.Fatal("own tenant", code, body)
	}
	unknown := uiRelUnknown(g.account)
	for _, c := range [][2]string{
		{g.account + "/Contacts", unknown + "/Contacts"},
		{"batch/" + g.account + "/Contacts", "batch/" + unknown + "/Contacts"},
	} {
		for _, method := range []string{"GET", "POST"} {
			if method == "POST" && strings.HasPrefix(c[0], "batch/") {
				continue
			}
			theirs, missing := uiRelRecordsSend(f, method, c[0], "{}"), uiRelRecordsSend(f, method, c[1], "{}")
			if theirs.Code != 404 || missing.Code != 404 || theirs.Body.String() != missing.Body.String() {
				t.Fatalf("%s %s: %d %s; %d %s", method, c[0], theirs.Code, theirs.Body.String(), missing.Code, missing.Body.String())
			}
		}
	}
	body := `{"relatedListParameters":[{"relatedListId":"Contacts"}]}`
	theirs, missing := uiRelRecordsSend(f, "POST", "batch/"+g.account, body), uiRelRecordsSend(f, "POST", "batch/"+unknown, body)
	if theirs.Code != 404 || theirs.Body.String() != missing.Body.String() {
		t.Fatal(theirs.Code, theirs.Body.String(), missing.Body.String())
	}
	rt, e := OpenRuntime(context.Background(), StoreConfig{RecordsURL: os.Getenv("TEST_RECORDS_URL"), IdentityURL: os.Getenv("TEST_IDENTITY_URL")})
	if e != nil {
		t.Fatal(e)
	}
	defer rt.Close()
	for _, c := range []struct {
		p    Principal
		seen bool
	}{{Principal{Tenant: g.tenant, User: g.user}, true}, {Principal{Tenant: f.tenant, User: f.user}, false}} {
		var got error
		var parent uiRelatedParent
		e := rt.within(context.Background(), c.p, func(s *Store, p Principal) error {
			parent, got = s.uiRelatedParentTx(context.Background(), p, uiRelatedDescriber(p), g.account)
			return nil
		})
		switch {
		case e != nil:
			t.Fatal(e)
		case c.seen && (got != nil || parent.id != g.account):
			t.Fatalf("as tenant %s: %v %v", c.p.Tenant, parent.id, got)
		case !c.seen && (parent.id != "" || !reflect.DeepEqual(uiErrorEntry(got), uiErrorEntry(uiapi.NotFound()))):
			t.Fatalf("as tenant %s: %v %v", c.p.Tenant, parent.id, got)
		}
	}
}
