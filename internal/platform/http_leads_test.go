package platform

import (
	"encoding/json"
	"testing"
)

func TestHTTPLeadConvert(t *testing.T) {
	f := newWriteFixture(t)
	user, peer := tokenFor(t, f, "convert-route")
	id := conversionLead(t, f, f.user)
	path := func(id string) string { return apiBase + "candidate/leads/" + id + "/convert" }
	const valid = `{"convertedStatus":"Qualified"}`
	failure := func(method, id, raw, token string, status int, code string) string {
		t.Helper()
		w := bodyValidationRequest(t, f.h, method, path(id), raw, token)
		if w.Code != status {
			t.Fatalf("got %d %s, want %d", w.Code, w.Body.String(), status)
		}
		var items []map[string]any
		if json.Unmarshal(w.Body.Bytes(), &items) != nil || len(items) != 1 || items[0]["errorCode"] != code {
			t.Fatalf("unexpected envelope %s", w.Body.String())
		}
		msg, ok := items[0]["message"].(string)
		if !ok || msg == "" {
			t.Fatal(items)
		}
		return msg
	}
	failure("GET", id, "", f.token, 405, "METHOD_NOT_ALLOWED")
	failure("POST", id, valid, "", 401, "INVALID_SESSION_ID")
	failure("POST", "bad-id", "{}", f.token, 404, "NOT_FOUND")
	readOnly := f.newUser("convert-denied", "Read Only")
	failure("POST", "bad-id", "null", readOnly.token, 403, "INSUFFICIENT_ACCESS")
	for _, raw := range []string{`{"ConvertedStatus":"Qualified"}`, `{"extra":true}`, `null`, `{"ownerId":null}`, `{"doNotCreateOpportunity":"true"}`} {
		failure("POST", id, raw, f.token, 400, "JSON_PARSER_ERROR")
	}
	if got := failure("POST", id, "{}", f.token, 400, "REQUIRED_FIELD_MISSING"); got != "convertedStatus is required." {
		t.Fatal(got)
	}
	setOWD(t, f, "Lead", "None")
	failure("POST", id, valid, peer.token, 404, "NOT_FOUND")
	own := conversionLead(t, f, user)
	setProfileObject(t, f, "Contact", "permissions_create=false")
	const accounts = "SELECT count(*) FROM public.accounts WHERE tenant_id=$1"
	before := f.setupCount(accounts)
	failure("POST", own, valid, peer.token, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	if got := f.setupCount(accounts); got != before {
		t.Fatalf("accounts after Contact denial = %d, want %d", got, before)
	}
	w := bodyValidationRequest(t, f.h, "POST", path(id), `{"convertedStatus":"Qualified","doNotCreateOpportunity":true}`, f.token)
	var result map[string]any
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	row := conversionRow(t, f, "Lead", id)
	want := map[string]any{"leadId": id, "accountId": row["ConvertedAccountId"], "contactId": row["ConvertedContactId"], "opportunityId": nil}
	for key, value := range want {
		if got, ok := result[key]; !ok || got != value {
			t.Errorf("%s = %v, want %v", key, got, value)
		}
	}
	failure("POST", id, valid, f.token, 400, "CANNOT_UPDATE_CONVERTED_LEAD")
}

func TestHTTPLeadPermissions(t *testing.T) {
	f := newWriteFixture(t)
	for _, profile := range []string{"System Administrator", "Standard User", "Read Only", "Minimum Access"} {
		t.Run(profile, func(t *testing.T) {
			actor := f.readFixture
			if profile != "System Administrator" {
				actor = f.newUser("lead-perms-"+profile, profile)
			}
			if profile == "Minimum Access" {
				set := f.created("PermissionSet", `{"Name":"LeadAPIOnly","Label":"Lead API only","PermissionsApiEnabled":true}`)
				f.created("PermissionSetAssignment", `{"AssigneeId":"`+actor.user+`","PermissionSetId":"`+set+`"}`)
			}
			got := lvRequest(t, actor, "GET", "candidate/leads/permissions", nil, 200).(map[string]any)
			if len(got) != 1 || got["convertLeads"] != (profile == "System Administrator" || profile == "Standard User") {
				t.Fatal(got)
			}
			lvRequest(t, actor, "POST", "candidate/leads/permissions", nil, 405)
		})
	}
}
