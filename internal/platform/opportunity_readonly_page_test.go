package platform

import (
	"context"
	"encoding/json"
	"net/url"
	"testing"
)

// Exercise the same CreateUserWithProfile entry point as the operator CLI,
// rather than creating a Standard User and moving their profile afterwards.
func TestOpportunityReadOnlyRecordPageRequests(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	username := "opportunity-readonly." + f.tenant + "@example.com"
	id, err := f.s.CreateUserWithProfile(ctx, f.tenant, username, "long-password", "Read Only")
	if err != nil {
		t.Fatal(err)
	}
	user, err := f.s.VerifyLogin(ctx, username, "long-password", f.now)
	if err != nil {
		t.Fatal(err)
	}
	urls := limitedURLs(t)
	runtime, err := OpenRuntime(ctx, StoreConfig{urls[0], urls[1]})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	// A provisioned harness principal has no setup User row. This is the
	// former browser fixture failure: history's actor FK rejects its write.
	const staticToken = "opportunity-browser-static-admin"
	if err = f.s.Provision(ctx, staticToken, Principal{Tenant: f.tenant, User: "005000000000001AAA", Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	staticAdmin := f.readFixture
	staticAdmin.token = staticToken
	staticAdmin.h = NewHandler(runtime, "")
	code, body := staticAdmin.do("POST", "sobjects/Opportunity", opportunityJSON(t, opportunityData()), false)
	wantFailure(t, "synthetic principal has no history actor", code, body, 400, "INVALID_CROSS_REFERENCE_KEY")
	// The fixed spec uses the real admin OAuth session to create the fixture.
	admin := f.readFixture
	admin.h = NewHandler(runtime, "")
	opportunity := admin.created("Opportunity", opportunityJSON(t, opportunityData()))
	// Exercise the browser's actual cookie/refresh path for the new Read Only user.
	cookie, _ := sessionLogin(t, f.s, user, f.now, "#/r/Opportunity/"+opportunity)
	session := sessionRequest(sessionHandler(runtime, f.now), "POST", "/candidate/session/token", cookie)
	if session.Code != 200 {
		t.Fatalf("Read Only session bootstrap: %d %s", session.Code, session.Body.String())
	}
	var sessionBody struct {
		AccessToken string `json:"accessToken"`
	}
	if err = json.Unmarshal(session.Body.Bytes(), &sessionBody); err != nil {
		t.Fatal(err)
	}
	ro := f.readFixture
	ro.user, ro.token = id, sessionBody.AccessToken
	ro.h = NewHandler(runtime, "")
	query := func(q string) string { return "query?q=" + url.QueryEscape(q) }
	paths := []string{
		"sobjects/Opportunity/describe", "sobjects/Opportunity/describe/layouts", "sobjects/Opportunity/" + opportunity,
		query("SELECT ApiName, MasterLabel, SortOrder, IsClosed, IsWon FROM OpportunityStage WHERE IsActive = true ORDER BY SortOrder"),
		"sobjects", "sobjects/OpportunityHistory/describe", "sobjects/OpportunityContactRole/describe",
		query("SELECT Id,Account.Name,Owner.Name FROM Opportunity WHERE Id = '" + opportunity + "'"),
		query("SELECT Id,StageName,Amount,Probability,CloseDate,CreatedDate FROM OpportunityHistory WHERE OpportunityId = '" + opportunity + "' ORDER BY CreatedDate DESC NULLS LAST, Id LIMIT 5"),
		query("SELECT Id,ContactId,Role,IsPrimary,Contact.Name FROM OpportunityContactRole WHERE OpportunityId = '" + opportunity + "' ORDER BY ContactId NULLS LAST, Id LIMIT 5"),
		"candidate/sobjects/Opportunity/storedFields", query("SELECT DefaultCurrencyIsoCode FROM Organization"),
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			code, body := ro.do("GET", path, "", true)
			if code != 200 {
				t.Fatalf("Read Only page GET: %d %v", code, body)
			}
			if path == "sobjects" {
				found := false
				for _, entry := range body.(map[string]any)["sobjects"].([]any) {
					object := entry.(map[string]any)
					if object["name"] == "Opportunity" {
						found = true
						if object["queryable"] != true {
							t.Fatal("route guard requires queryable Opportunity", object)
						}
					}
				}
				if !found {
					t.Fatal("route guard cannot find Opportunity")
				}
			}
			if path == "sobjects/Opportunity/"+opportunity {
				if body.(map[string]any)["StageName"] != "Prospecting" || body.(map[string]any)["Name"] != "Deal" {
					t.Fatal("record title and current stage", body)
				}
			}
			if path == paths[3] {
				rows := body.(map[string]any)["records"].([]any)
				if len(rows) != 10 {
					t.Fatal("stage count", len(rows))
				}
				open := 0
				for _, row := range rows {
					if row.(map[string]any)["IsClosed"] == false {
						open++
					}
				}
				if open != 8 {
					t.Fatal("open stage count", open)
				}
				if rows[0].(map[string]any)["ApiName"] != "Prospecting" || rows[0].(map[string]any)["MasterLabel"] != "Prospecting" {
					t.Fatal(rows[0])
				}
			}
			if path == "sobjects/Opportunity/describe" {
				description := body.(map[string]any)
				if description["queryable"] != true || description["createable"] != false || description["updateable"] != false {
					t.Fatal("Read Only object write flags", description)
				}
				fields := map[string]map[string]any{}
				for _, entry := range description["fields"].([]any) {
					field := entry.(map[string]any)
					fields[field["name"].(string)] = field
				}
				for _, name := range []string{"Name", "StageName", "CloseDate"} {
					if fields[name] == nil || fields[name]["updateable"] != false {
						t.Fatal("required field must be readable but not editable", name, fields[name])
					}
				}
			}
		})
	}
}
