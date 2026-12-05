package platform

import (
	"context"
	"errors"
	"testing"
)

func TestLeadWrites(t *testing.T) {
	f := newWriteFixture(t)
	create := func(data map[string]any) string {
		data["LastName"] = "Turner"
		data["Company"] = "Example"
		return mustCreate(t, f, f.user, "Lead", data)
	}
	check := func(id, name, status string) {
		t.Helper()
		r := queryAs(t, f, f.user, "SELECT Name,Status,IsConverted FROM Lead WHERE Id = '"+id+"'").Records[0]
		if r["Name"] != name || r["Status"] != status || r["IsConverted"] != false {
			t.Fatal(r)
		}
	}
	id := create(map[string]any{})
	check(id, "Turner", "New")
	check(create(map[string]any{"FirstName": "Lee", "Status": "Qualified"}), "Lee Turner", "Qualified")
	check(create(map[string]any{"Status": "Unlisted"}), "Turner", "Unlisted")
	if err := updateAs(t, f, f.user, "Lead", id, map[string]any{"Status": "Qualified"}); err != nil {
		t.Fatal(err)
	}
	check(id, "Turner", "Qualified")
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Turner"})
	opp := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	path := "sobjects/Lead/" + id
	for field, value := range map[string]any{"IsConverted": true, "ConvertedDate": "2030-01-01", "ConvertedAccountId": f.account, "ConvertedContactId": contact, "ConvertedOpportunityId": opp} {
		for _, method := range []string{"POST", "PATCH"} {
			target := path
			data := map[string]any{field: value}
			if method == "POST" {
				target = "sobjects/Lead"
				data["LastName"] = "Turner"
				data["Company"] = "Example"
			}
			code, out := f.do(method, target, opportunityJSON(t, data), false)
			wantFailure(t, field, code, out, 400, "INVALID_FIELD_FOR_INSERT_UPDATE")
			wantFields(t, field, out, field)
		}
	}
	if _, err := f.s.pool.Exec(context.Background(), `UPDATE public.leads SET status='Qualified',is_converted=true,converted_date=(now() AT TIME ZONE 'UTC')::date,converted_account_id=$3,converted_contact_id=$4,converted_opportunity_id=$5 WHERE tenant_id=$1 AND id=$2`, f.tenant, id, f.account, contact, opp); err != nil {
		t.Fatal(err)
	}
	const want = "CANNOT_UPDATE_CONVERTED_LEAD"
	const msg = "cannot reference converted lead"
	t.Run("Tx", func(t *testing.T) {
		err := updateAs(t, f, f.user, "Lead", id, map[string]any{"Company": "Changed"})
		var api *APIError
		if !errors.As(err, &api) || api.Code != want || api.Message != msg {
			t.Fatalf("update returned %v", err)
		}
	})
	t.Run("REST", func(t *testing.T) {
		code, out := f.do("PATCH", path, `{"Company":"Changed"}`, false)
		wantFailure(t, "patch", code, out, 400, want)
		if out.([]any)[0].(map[string]any)["message"] != msg {
			t.Fatal(out)
		}
	})
	t.Run("Composite", func(t *testing.T) {
		code, out := f.do("POST", "composite", `{"compositeRequest":[{"method":"PATCH","url":"/services/data/v65.0/`+path+`","referenceId":"lead","body":{"Company":"Changed"}}]}`, false)
		if code != 200 {
			t.Fatal(code, out)
		}
		sub := out.(map[string]any)["compositeResponse"].([]any)[0].(map[string]any)
		if sub["httpStatusCode"] != float64(400) {
			t.Fatal(sub)
		}
		e := sub["body"].([]any)[0].(map[string]any)
		if e["errorCode"] != want || e["message"] != msg {
			t.Fatal(e)
		}
	})
	t.Run("Collections", func(t *testing.T) {
		code, out := f.do("PATCH", "composite/sobjects", `{"records":[{"attributes":{"type":"Lead"},"Id":"`+id+`","Company":"Changed"}]}`, false)
		if code != 200 {
			t.Fatal(code, out)
		}
		row := out.([]any)[0].(map[string]any)
		if row["success"] != false {
			t.Fatal(row)
		}
		e := row["errors"].([]any)[0].(map[string]any)
		if e["statusCode"] != want || e["message"] != msg {
			t.Fatal(e)
		}
	})
	if code, out := f.do("DELETE", path, "", false); code != 204 {
		t.Fatal(code, out)
	}
}
