package platform

import (
	"reflect"
	"testing"
)

func TestCandidateListViewDefinitions(t *testing.T) {
	f := newWriteFixture(t)
	user := f.newUser("definition-owner", "Standard User")
	other := f.newUser("definition-other", "Standard User")
	private := lvCreate(t, user, "Account", "Private")
	shared := lvCreate(t, f.readFixture, "Account", "Everyone")
	base := "candidate/sobjects/Account/listviews"
	defs := lvRequest(t, user, "GET", base, nil, 200).(map[string]any)["listviews"].([]any)
	public := lvRequest(t, user, "GET", "sobjects/Account/listviews", nil, 200).(map[string]any)["listviews"].([]any)
	if len(defs) != 5 || len(defs) != len(public) {
		t.Fatal(defs, public)
	}
	for i, raw := range defs {
		v := raw.(map[string]any)
		if v["id"] != public[i].(map[string]any)["id"] {
			t.Fatal("ordering", defs, public)
		}
		if _, ok := v["ownerID"]; ok {
			t.Fatal("owner leaked", v)
		}
		if i < 3 && (v["builtin"] == nil || v["ownedByMe"] != false || v["visibility"] != "Everyone") {
			t.Fatal(v)
		}
	}
	for _, tc := range []struct {
		id, visibility string
		owned          bool
	}{{private, "Private", true}, {shared, "Everyone", false}} {
		path := base + "/" + tc.id
		v := lvRequest(t, user, "GET", path, nil, 200).(map[string]any)
		if v["visibility"] != tc.visibility || v["ownedByMe"] != tc.owned || v["builtin"] != nil {
			t.Fatal(v)
		}
		if v["filters"] == nil || v["columns"] == nil || v["sortField"] != "Name" || v["filterScope"] != "Everything" {
			t.Fatal(v)
		}
		actor := user
		if !tc.owned {
			actor = f.readFixture
		}
		payload := map[string]any{}
		for _, key := range []string{"developerName", "label", "visibility", "filterScope", "filters", "columns", "sortField", "sortDirection"} {
			payload[key] = v[key]
		}
		lvRequest(t, actor, "PATCH", path, payload, 204)
		after := lvRequest(t, user, "GET", path, nil, 200)
		if !reflect.DeepEqual(v, after) {
			t.Fatal(v, after)
		}
	}
	hidden := lvRequest(t, other, "GET", base+"/"+private, nil, 404)
	missing := lvRequest(t, other, "GET", base+"/00B000000000000EAA", nil, 404)
	if !reflect.DeepEqual(hidden, missing) {
		t.Fatal(hidden, missing)
	}
	theirs := lvRequest(t, other, "GET", base, nil, 200).(map[string]any)["listviews"].([]any)
	if len(theirs) != 4 {
		t.Fatal(theirs)
	}
	tenant := newWriteFixture(t)
	lvRequest(t, tenant.readFixture, "GET", base+"/"+shared, nil, 404)
	isolated := lvRequest(t, tenant.readFixture, "GET", base, nil, 200).(map[string]any)["listviews"].([]any)
	if len(isolated) != 3 {
		t.Fatal(isolated)
	}
}
