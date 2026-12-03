package platform

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func convertPath(id string) string { return "candidate/leads/" + id + "/convert" }

func TestHTTPConvertLead(t *testing.T) {
	f := newWriteFixture(t)
	owner := sharingUser(t, f, "new-owner", "Standard User")
	lead := mustCreate(t, f, f.user, "Lead", fullLead())
	code, body := f.do("POST", convertPath(lead[:15]), `{"convertedStatus":"Qualified","opportunityName":"Big deal","ownerId":"`+owner+`"}`, false)
	out, _ := body.(map[string]any)
	if code != 200 || out["leadId"] != lead || out["success"] != true || len(out) != 6 {
		t.Fatal(code, body)
	}
	if list, ok := out["errors"].([]any); !ok || len(list) != 0 {
		t.Fatal(out["errors"])
	}
	account, _ := out["accountId"].(string)
	contact, _ := out["contactId"].(string)
	opportunity, _ := out["opportunityId"].(string)
	wantStored(t, "lead", storedJSON(t, f, "leads", lead), map[string]any{"is_converted": true, "converted_account_id": account, "converted_contact_id": contact, "converted_opportunity_id": opportunity})
	wantStored(t, "opportunity", storedJSON(t, f, "opportunities", opportunity), map[string]any{"name": "Big deal", "owner_id": owner})

	// Every other argument, with null meaning absent.
	lead = mustCreate(t, f, f.user, "Lead", fullLead())
	code, body = f.do("POST", convertPath(lead), `{"convertedStatus":"Qualified","accountId":"`+account+`","contactId":"`+contact+`","doNotCreateOpportunity":true,"overwriteLeadSource":true,"opportunityId":null,"opportunityName":null,"ownerId":null}`, false)
	out, _ = body.(map[string]any)
	if v, present := out["opportunityId"]; code != 200 || out["accountId"] != account || out["contactId"] != contact || v != nil || !present {
		t.Fatal(code, body)
	}
	lead = mustCreate(t, f, f.user, "Lead", fullLead())
	code, body = f.do("POST", convertPath(lead), `{"convertedStatus":"Qualified","accountId":"`+account+`","opportunityId":"`+opportunity+`"}`, false)
	if out, _ = body.(map[string]any); code != 200 || out["opportunityId"] != opportunity {
		t.Fatal(code, body)
	}
	code, body = f.do("POST", convertPath(lead), `{"convertedStatus":"Qualified"}`, false)
	wantFailure(t, "already converted", code, body, 400, "CANNOT_UPDATE_CONVERTED_LEAD")
}

func TestConvertArgumentLimit(t *testing.T) {
	// All arguments at once pass the decoder, one more does not.
	all := `{"convertedStatus":null,"accountId":null,"contactId":null,"opportunityId":null,"opportunityName":null,"ownerId":null,"doNotCreateOpportunity":null,"overwriteLeadSource":null`
	for body, ok := range map[string]bool{all + "}": true, all + `,"more":null}`: false} {
		data, e := uniqueBody(httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if (e == nil) != ok {
			t.Fatal(body, e)
		}
		if ok {
			if _, e = convertArguments(data); e != nil || len(data) != maxConvertArguments {
				t.Fatal(len(data), e)
			}
		}
	}
	// Of several faults, equal requests always report the same one.
	for range 50 {
		_, e := convertArguments(map[string]any{"unknown": true, "accountId": "", "convertedStatus": true})
		wantCode(t, "several faults", e, "MALFORMED_ID")
	}
}

func TestHTTPConvertLeadRefusals(t *testing.T) {
	f := newWriteFixture(t)
	lead := mustCreate(t, f, f.user, "Lead", leadData())
	before := convertState(t, f)
	for name, c := range map[string]struct {
		method, path, body string
		status             int
		code               string
	}{
		"GET":               {"GET", convertPath(lead), "", 405, "METHOD_NOT_ALLOWED"},
		"PATCH":             {"PATCH", convertPath(lead), "{}", 405, "METHOD_NOT_ALLOWED"},
		"no body":           {"POST", convertPath(lead), "", 400, "JSON_PARSER_ERROR"},
		"array body":        {"POST", convertPath(lead), "[]", 400, "JSON_PARSER_ERROR"},
		"no status":         {"POST", convertPath(lead), "{}", 400, "REQUIRED_FIELD_MISSING"},
		"null status":       {"POST", convertPath(lead), `{"convertedStatus":null}`, 400, "REQUIRED_FIELD_MISSING"},
		"open status":       {"POST", convertPath(lead), `{"convertedStatus":"Open"}`, 400, "FIELD_INTEGRITY_EXCEPTION"},
		"unknown argument":  {"POST", convertPath(lead), `{"convertedStatus":"Qualified","leadId":"` + lead + `"}`, 400, "JSON_PARSER_ERROR"},
		"internal argument": {"POST", convertPath(lead), `{"convertedStatus":"Qualified","bypassAccountDedupeCheck":true}`, 400, "JSON_PARSER_ERROR"},
		"wrong case":        {"POST", convertPath(lead), `{"ConvertedStatus":"Qualified"}`, 400, "JSON_PARSER_ERROR"},
		"number for text":   {"POST", convertPath(lead), `{"convertedStatus":1}`, 400, "JSON_PARSER_ERROR"},
		"text for boolean":  {"POST", convertPath(lead), `{"convertedStatus":"Qualified","doNotCreateOpportunity":"true"}`, 400, "JSON_PARSER_ERROR"},
		"duplicate":         {"POST", convertPath(lead), `{"convertedStatus":"Open","convertedStatus":"Qualified"}`, 400, "JSON_PARSER_ERROR"},
		"duplicate, case":   {"POST", convertPath(lead), `{"ConvertedStatus":1,"convertedStatus":"Qualified"}`, 400, "JSON_PARSER_ERROR"},
		"duplicate null":    {"POST", convertPath(lead), `{"convertedStatus":"Qualified","accountId":null,"accountId":"` + f.account + `"}`, 400, "JSON_PARSER_ERROR"},
		"cut off":           {"POST", convertPath(lead), `{"convertedStatus":"Qualified"`, 400, "JSON_PARSER_ERROR"},
		"empty account":     {"POST", convertPath(lead), `{"convertedStatus":"Qualified","accountId":""}`, 400, "MALFORMED_ID"},
		"empty owner":       {"POST", convertPath(lead), `{"convertedStatus":"Qualified","ownerId":""}`, 400, "MALFORMED_ID"},
		"NUL in status":     {"POST", convertPath(lead), `{"convertedStatus":"Qualified\u0000"}`, 400, "FIELD_INTEGRITY_EXCEPTION"},
		"conflict":          {"POST", convertPath(lead), `{"convertedStatus":"Qualified","opportunityName":"x","doNotCreateOpportunity":true}`, 400, "FIELD_INTEGRITY_EXCEPTION"},
		"contact alone":     {"POST", convertPath(lead), `{"convertedStatus":"Qualified","contactId":"003000000000001AAA"}`, 400, "FIELD_INTEGRITY_EXCEPTION"},
		"long name":         {"POST", convertPath(lead), `{"convertedStatus":"Qualified","opportunityName":"` + strings.Repeat("x", 81) + `"}`, 400, "STRING_TOO_LONG"},
		"trailing data":     {"POST", convertPath(lead), `{"convertedStatus":"Qualified"}{}`, 400, "JSON_PARSER_ERROR"},
		"unknown lead":      {"POST", convertPath("00Q000000000001AAA"), `{"convertedStatus":"Qualified"}`, 404, "NOT_FOUND"},
		"not a lead":        {"POST", convertPath(f.account), `{"convertedStatus":"Qualified"}`, 404, "NOT_FOUND"},
		"bad account":       {"POST", convertPath(lead), `{"convertedStatus":"Qualified","accountId":"nope"}`, 400, "MALFORMED_ID"},
		"unknown account":   {"POST", convertPath(lead), `{"convertedStatus":"Qualified","accountId":"001000000000001AAA"}`, 400, "INVALID_CROSS_REFERENCE_KEY"},
		"other action":      {"POST", "candidate/leads/" + lead + "/merge", "{}", 404, "NOT_FOUND"},
		"no action":         {"POST", "candidate/leads/" + lead, "{}", 404, "NOT_FOUND"},
	} {
		code, body := f.do(c.method, c.path, c.body, false)
		wantFailure(t, name, code, body, c.status, c.code)
	}
	if after := convertState(t, f); after != before {
		t.Fatal("refused requests changed records")
	}
}

// The route stands behind the same gates as every data request, and a hidden
// lead answers exactly like an unknown one.
func TestHTTPConvertLeadAccess(t *testing.T) {
	f := newWriteFixture(t)
	lead := mustCreate(t, f, f.user, "Lead", leadData())
	const status = `{"convertedStatus":"Qualified"}`
	setOWD(t, f, "Lead", "None")
	std := f.newUser("converter", "Standard User")
	hiddenCode, hidden := std.do("POST", convertPath(lead), status, false)
	unknownCode, unknown := std.do("POST", convertPath("00Q000000000001AAA"), status, false)
	a, _ := json.Marshal(hidden)
	b, _ := json.Marshal(unknown)
	if hiddenCode != 404 || unknownCode != 404 || string(a) != string(b) {
		t.Errorf("hidden %d %s, unknown %d %s", hiddenCode, a, unknownCode, b)
	}
	setOWD(t, f, "Lead", "ReadEditTransfer")
	reader := f.newUser("reader", "Read Only")
	code, body := reader.do("POST", convertPath(lead), status, false)
	wantFailure(t, "read only", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	// A user with every object permission but without Convert Leads.
	set := f.created("PermissionSet", `{"Name":"Lead_Work","Label":"Lead work","PermissionsApiEnabled":true}`)
	for _, object := range []string{"Lead", "Account", "Contact", "Opportunity"} {
		f.created("ObjectPermissions", `{"ParentId":"`+set+`","SobjectType":"`+object+`","PermissionsRead":true,"PermissionsCreate":true,"PermissionsEdit":true}`)
	}
	worker := f.newUser("worker", "Minimum Access")
	f.created("PermissionSetAssignment", `{"AssigneeId":"`+worker.user+`","PermissionSetId":"`+set+`"}`)
	if code, body = worker.do("PATCH", "sobjects/Lead/"+lead, `{"Company":"Acme"}`, false); code != 204 {
		t.Fatal(code, body)
	}
	code, body = worker.do("POST", convertPath(lead), status, false)
	wantFailure(t, "without Convert Leads", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	noAPI := f.newUser("no-api", "Minimum Access")
	code, body = noAPI.do("POST", convertPath(lead), status, false)
	wantFailure(t, "API disabled", code, body, 403, "API_CURRENTLY_DISABLED")

	request := func(token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", apiBase+convertPath(lead), strings.NewReader(status))
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		return w
	}
	for _, token := range []string{"", "invalid"} {
		if w := request(token); w.Code != 401 {
			t.Errorf("token %q: %d %s", token, w.Code, w.Body)
		}
	}
	u, e := f.s.VerifyLogin(context.Background(), "converter."+f.tenant+"@example.com", "long-password", f.now)
	if e != nil {
		t.Fatal(e)
	}
	if w := request(issueTest(t, f.s, TokenGrant{ClientID: f.app, User: u, Scope: "id"}, f.now).Access); w.Code != 403 || !strings.Contains(w.Body.String(), "INSUFFICIENT_ACCESS") {
		t.Error("identity scope:", w.Code, w.Body)
	}
	if storedJSON(t, f, "leads", lead)["is_converted"] != false {
		t.Fatal("converted by a refused request")
	}
	if code, body = std.do("POST", convertPath(lead), status, false); code != 200 {
		t.Fatal(code, body)
	}
}
