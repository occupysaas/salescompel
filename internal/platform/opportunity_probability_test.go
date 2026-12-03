package platform

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestOpportunityProbabilityRangeWrites(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	for _, value := range []string{"-1", "101", "-5", "150", "999", "1000", "-1000"} {
		for _, method := range []string{"POST", "PATCH"} {
			data := map[string]any{"Probability": json.Number(value)}
			path := "sobjects/Opportunity/" + id
			if method == "POST" {
				path = "sobjects/Opportunity"
				for k, v := range opportunityData() {
					data[k] = v
				}
			}
			code, out := f.do(method, path, opportunityJSON(t, data), false)
			wantFailure(t, value, code, out, 400, "FIELD_INTEGRITY_EXCEPTION")
			wantFields(t, value, out, "Probability")
		}
	}
	if r := opportunityRow(t, f, id); fmt.Sprint(r["Probability"]) != "10" {
		t.Fatal(r)
	}
	for _, value := range []string{"0", "100"} {
		data := opportunityData()
		data["Probability"] = json.Number(value)
		created := mustCreate(t, f, f.user, "Opportunity", data)
		if r := opportunityRow(t, f, created); fmt.Sprint(r["Probability"]) != value {
			t.Fatal(r)
		}
		opportunityUpdate(t, f, id, map[string]any{"Probability": json.Number(value)})
		if r := opportunityRow(t, f, id); fmt.Sprint(r["Probability"]) != value {
			t.Fatal(r)
		}
	}
}

func TestOpportunityInactiveStageNulls(t *testing.T) {
	f := newWriteFixture(t)
	rows := queryAs(t, f, f.user, "SELECT ApiName,SortOrder,DefaultProbability,IsActive FROM OpportunityStage ORDER BY SortOrder").Records
	if len(rows) != 14 {
		t.Fatal(rows)
	}
	inactive := 0
	for _, row := range rows {
		if row["IsActive"] == false {
			inactive++
			if row["SortOrder"] != nil || row["DefaultProbability"] != nil {
				t.Fatal(row)
			}
		}
	}
	if inactive != 8 {
		t.Fatal(inactive)
	}
}
