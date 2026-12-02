package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

func opportunityData() map[string]any {
	return map[string]any{"Name": "Deal", "StageName": "Prospecting", "CloseDate": "2030-12-31"}
}
func opportunityRow(t *testing.T, f writeFixture, id string) map[string]any {
	t.Helper()
	return queryAs(t, f, f.user, "SELECT StageName,Probability,IsClosed,IsWon,ForecastCategoryName,CloseDate FROM Opportunity WHERE Id = '"+id+"'").Records[0]
}
func opportunityUpdate(t *testing.T, f writeFixture, id string, data map[string]any) {
	t.Helper()
	if e := updateAs(t, f, f.user, "Opportunity", id, data); e != nil {
		t.Fatal(e)
	}
}
func TestOpportunityStageDefaults(t *testing.T) {
	f := newWriteFixture(t)
	std := sharingUser(t, f, "opp-default", "Standard User")
	id := mustCreate(t, f, std, "Opportunity", opportunityData())
	r := opportunityRow(t, f, id)
	if fmt.Sprint(r["Probability"]) != "10" || r["IsClosed"] != false || r["IsWon"] != false || r["ForecastCategoryName"] != "Pipeline" {
		t.Fatal(r)
	}
	opportunityUpdate(t, f, id, map[string]any{"StageName": "Closed Won"})
	r = opportunityRow(t, f, id)
	if fmt.Sprint(r["Probability"]) != "100" || r["IsClosed"] != true || r["IsWon"] != true || r["ForecastCategoryName"] != "Closed" || r["CloseDate"] != "2030-12-31" {
		t.Fatal(r)
	}
}
func TestOpportunityProbabilityKept(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	for _, data := range []map[string]any{
		{"StageName": "Needs Analysis", "Probability": json.Number("35")}, {"Amount": json.Number("25")}, {"StageName": "Needs Analysis"},
	} {
		opportunityUpdate(t, f, id, data)
		if r := opportunityRow(t, f, id); fmt.Sprint(r["Probability"]) != "35" {
			t.Fatal(r)
		}
	}
}
func TestOpportunityDerivedFieldsReadOnly(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	for _, field := range []string{"IsClosed", "IsWon", "ForecastCategoryName"} {
		for _, method := range []string{"POST", "PATCH"} {
			data := map[string]any{field: true}
			path := "sobjects/Opportunity/" + id
			if field == "ForecastCategoryName" {
				data[field] = "Closed"
			}
			if method == "POST" {
				path = "sobjects/Opportunity"
				for k, v := range opportunityData() {
					data[k] = v
				}
			}
			body := opportunityJSON(t, data)
			code, out := f.do(method, path, body, false)
			wantFailure(t, field, code, out, 400, "INVALID_FIELD_FOR_INSERT_UPDATE")
			wantFields(t, field, out, field)
		}
	}
}
func TestOpportunityUnknownStage(t *testing.T) {
	f := newWriteFixture(t)
	for _, stage := range []string{"Nope", "Qualification"} {
		if stage == "Qualification" {
			if _, e := f.s.pool.Exec(context.Background(), "UPDATE sc_setup.opportunity_stages SET is_active=false WHERE tenant_id=$1 AND api_name=$2", f.tenant, stage); e != nil {
				t.Fatal(e)
			}
		}
		data := opportunityData()
		data["StageName"] = stage
		code, out := f.do("POST", "sobjects/Opportunity", opportunityJSON(t, data), false)
		wantFailure(t, stage, code, out, 400, "INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST")
		wantFields(t, stage, out, "StageName")
		if got := out.([]any)[0].(map[string]any)["message"]; got != "Invalid or inactive stage: "+stage {
			t.Fatal(got)
		}
	}
	if n := f.setupCount("SELECT count(*) FROM public.opportunities WHERE tenant_id=$1"); n != 0 {
		t.Fatal(n)
	}
}
func TestOpportunityAccountRestrictDelete(t *testing.T) {
	f := newWriteFixture(t)
	data := opportunityData()
	data["AccountId"] = f.account
	id := mustCreate(t, f, f.user, "Opportunity", data)
	code, out := f.do("DELETE", "sobjects/Account/"+f.account, "", false)
	wantFailure(t, "account restrict", code, out, 400, "DELETE_FAILED")
	if got := out.([]any)[0].(map[string]any)["message"]; got != "Record is referenced by another record" {
		t.Fatal(got)
	}
	if e := deleteAs(t, f, f.user, "Opportunity", id); e != nil {
		t.Fatal(e)
	}
	if e := deleteAs(t, f, f.user, "Account", f.account); e != nil {
		t.Fatal(e)
	}
}
func TestOpportunityContactRolePrimary(t *testing.T) {
	f := newWriteFixture(t)
	a := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	b := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	c := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Person"})
	role := func(opp string, primary bool) string {
		return mustCreate(t, f, f.user, "OpportunityContactRole", map[string]any{"OpportunityId": opp, "ContactId": c, "IsPrimary": primary})
	}
	r1, r2, r3 := role(a, true), role(a, false), role(b, true)
	if e := updateAs(t, f, f.user, "OpportunityContactRole", r2, map[string]any{"IsPrimary": true}); e != nil {
		t.Fatal(e)
	}
	for id, want := range map[string]bool{r1: false, r2: true, r3: true} {
		r := queryAs(t, f, f.user, "SELECT IsPrimary FROM OpportunityContactRole WHERE Id = '"+id+"'").Records[0]
		if r["IsPrimary"] != want {
			t.Fatal(id, r)
		}
	}
	// A newly created primary also demotes the current primary.
	role(a, true)
	if n := f.setupCount("SELECT count(*) FROM public.opportunity_contact_roles WHERE tenant_id=$1 AND opportunity_id=$2 AND is_primary", a); n != 1 {
		t.Fatal(n)
	}
	if e := deleteAs(t, f, f.user, "Contact", c); e != nil {
		t.Fatal(e)
	}
	if n := f.setupCount("SELECT count(*) FROM public.opportunity_contact_roles WHERE tenant_id=$1"); n != 0 {
		t.Fatal(n)
	}
}

func opportunityJSON(t *testing.T, value any) string {
	t.Helper()
	b, e := json.Marshal(value)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
