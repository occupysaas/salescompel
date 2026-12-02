package platform

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestOpportunityProbabilityRangeWrites(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	for _, value := range []string{"-1", "101", "-5", "150", "999"} {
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
			wantFailure(t, value, code, out, 400, "NUMBER_OUTSIDE_VALID_RANGE")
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
