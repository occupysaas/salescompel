package platform

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	"salescompel/internal/contract"
	"salescompel/internal/listviews"
	"salescompel/internal/recentviews"
)

// lvNamed creates an Account list view with the given developer name as the
// fixture's user.
func lvNamed(t *testing.T, f readFixture, name, visibility string) string {
	t.Helper()
	body := map[string]any{"developerName": name, "label": name, "columns": []string{"Name"}, "sortField": "Name", "sortDirection": "ASC", "visibility": visibility, "filterScope": "Everything"}
	return lvRequest(t, f, "POST", "candidate/sobjects/Account/listviews", body, 201).(map[string]any)["id"].(string)
}

// byName runs listviews.GetByName on Account as user.
func byName(t *testing.T, f writeFixture, user, name string) (listviews.View, error) {
	t.Helper()
	var v listviews.View
	var got error
	e := as(t, f, user, func(s *Store, p Principal) error {
		v, got = listviews.GetByName(context.Background(), s.tx, p, "Account", name)
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	return v, got
}

// accountObjectID is the id of Account in the fixture's tenant.
func accountObjectID(t *testing.T, f writeFixture) string {
	t.Helper()
	var id string
	if e := f.s.pool.QueryRow(context.Background(), `SELECT id FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Account'`, f.tenant).Scan(&id); e != nil {
		t.Fatal(e)
	}
	return id
}

// storeRecentIDs runs recentviews.IDs inside the transaction of user as_ of
// f's tenant, for the given tenant, user and object.
func storeRecentIDs(t *testing.T, f writeFixture, as_, tenant, user, objectID string, limit int) []string {
	t.Helper()
	var ids []string
	e := as(t, f, as_, func(s *Store, p Principal) error {
		var e error
		ids, e = recentviews.IDs(context.Background(), s.tx, tenant, user, objectID, limit)
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	return ids
}

func isMissing(e error) bool {
	var api *contract.APIError
	return errors.As(e, &api) && api.Status == 404 && api.Code == "NOT_FOUND" && api.Message == "List view not found"
}

func TestListViewByName(t *testing.T) {
	f := newWriteFixture(t)
	other := f.newUser("byname-other", "Standard User")
	public := lvNamed(t, f.readFixture, "TeamAccounts", "Everyone")
	private := lvNamed(t, f.readFixture, "MyOwnAccounts", "Private")
	lvNamed(t, other, "TheirAccounts", "Private")

	t.Run("found", func(t *testing.T) {
		for name, id := range map[string]string{"TeamAccounts": public, "MyOwnAccounts": private} {
			v, e := byName(t, f, f.user, name)
			if e != nil || v.ID != id || v.DeveloperName != name {
				t.Fatalf("%s: %+v %v", name, v, e)
			}
		}
	})
	t.Run("missing", func(t *testing.T) {
		for _, name := range []string{"TheirAccounts", "teamaccounts", "TEAMACCOUNTS", "NoSuchView", "", "__recent", "Recent"} {
			if _, e := byName(t, f, f.user, name); !isMissing(e) {
				t.Fatalf("%q: %v", name, e)
			}
		}
		// The owner finds its own private view by the same name.
		if v, e := byName(t, f, other.user, "TheirAccounts"); e != nil || v.DeveloperName != "TheirAccounts" {
			t.Fatal(v, e)
		}
	})

	a := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Viewed first"})
	b := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Viewed second"})
	c := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Viewed third"})
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Other object"})
	forgetViews(t, f.readFixture)
	for _, id := range []string{a, b, c} {
		if code, body := uiRecord(f.readFixture, id, "fields=Account.Name&updateMru=true"); code != 200 {
			t.Fatal(id, code, body)
		}
	}
	if code, body := uiRecord(f.readFixture, contact, "fields=Contact.LastName&updateMru=true"); code != 200 {
		t.Fatal(code, body)
	}
	// Another user's view of a record is that user's alone.
	if code, body := uiRecord(other, f.account, "fields=Account.Name&updateMru=true"); code != 200 {
		t.Fatal(code, body)
	}

	t.Run("recent", func(t *testing.T) {
		v, e := byName(t, f, f.user, listviews.RecentName)
		if e != nil || v.Builtin != "Recent" || !reflect.DeepEqual(v.RecentIDs, []string{c, b, a}) {
			t.Fatalf("%+v %v", v, e)
		}
		// By name and by id give the same view.
		var byID listviews.View
		e = as(t, f, f.user, func(s *Store, p Principal) error {
			byID, e = listviews.Get(context.Background(), s.tx, p, "Account", v.ID)
			return e
		})
		if e != nil || !reflect.DeepEqual(byID, v) {
			t.Fatal(byID, v, e)
		}
		ov, e := byName(t, f, other.user, listviews.RecentName)
		if e != nil || !reflect.DeepEqual(ov.RecentIDs, []string{f.account}) {
			t.Fatal(ov, e)
		}
	})
	account := accountObjectID(t, f)
	t.Run("ids", func(t *testing.T) {
		if got := storeRecentIDs(t, f, f.user, f.tenant, f.user, account, 200); !reflect.DeepEqual(got, []string{c, b, a}) {
			t.Fatal(got)
		}
		if got := storeRecentIDs(t, f, f.user, f.tenant, f.user, account, 2); !reflect.DeepEqual(got, []string{c, b}) {
			t.Fatal(got)
		}
		if got := storeRecentIDs(t, f, f.user, f.tenant, other.user, account, 200); !reflect.DeepEqual(got, []string{f.account}) {
			t.Fatal(got)
		}
	})
	t.Run("tenant isolation", func(t *testing.T) {
		g := newWriteFixture(t)
		if code, body := uiRecord(g.readFixture, g.account, "fields=Account.Name&updateMru=true"); code != 200 {
			t.Fatal(code, body)
		}
		// The fixtures' store connects as a superuser, which row-level
		// security doesn't bind, so the check runs on the records role. The
		// same arguments give g's row in g's transaction and nothing in f's:
		// only the tenant's row-level security tells them apart.
		rt, e := OpenRuntime(context.Background(), StoreConfig{RecordsURL: os.Getenv("TEST_RECORDS_URL"), IdentityURL: os.Getenv("TEST_IDENTITY_URL")})
		if e != nil {
			t.Fatal(e)
		}
		defer rt.Close()
		gAccount := accountObjectID(t, g)
		for _, c := range []struct {
			p    Principal
			want []string
		}{{Principal{Tenant: g.tenant, User: g.user}, []string{g.account}}, {Principal{Tenant: f.tenant, User: f.user}, []string{}}} {
			var got []string
			e := rt.within(context.Background(), c.p, func(s *Store, _ Principal) error {
				var e error
				got, e = recentviews.IDs(context.Background(), s.tx, g.tenant, g.user, gAccount, 200)
				return e
			})
			if e != nil || !reflect.DeepEqual(got, c.want) {
				t.Fatalf("as tenant %s: %v %v", c.p.Tenant, got, e)
			}
		}
		lvNamed(t, g.readFixture, "TeamAccounts", "Everyone")
		v, e := byName(t, f, f.user, "TeamAccounts")
		if e != nil || v.ID != public {
			t.Fatal(v, e)
		}
	})
}
