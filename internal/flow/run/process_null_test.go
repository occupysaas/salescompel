package run

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/soql"
)

func TestProcessNullChoice(t *testing.T) {
	if !flow.SupportsType("InvocableProcess", "") {
		flow.RegisterType("InvocableProcess", "")
		t.Cleanup(func() { flow.UnregisterType("InvocableProcess", "") })
	}
	f := recordProbe(t)
	for i, tc := range []struct {
		name, field string
		input       any
		blank       bool
	}{
		{"blank number", "NumberOfEmployees", nil, true},
		{"zero", "NumberOfEmployees", json.Number("0"), false},
		{"blank text", "Description", nil, true},
		{"text", "Description", "some text", false},
		{"blank lookup", "ParentId", nil, true},
	} {
		for j, operator := range []string{"EqualTo", "NotEqualTo"} {
			t.Run(tc.name+"/"+operator, func(t *testing.T) {
				file := `<Flow><processType>InvocableProcess</processType><startElementReference>Check</startElementReference>
<variables><name>row</name><dataType>SObject</dataType><objectType>Account</objectType><isInput>true</isInput></variables>
<decisions><name>Check</name><rules><name>Match</name><conditions><leftValueReference>row.` + tc.field + `</leftValueReference><operator>` + operator + `</operator></conditions>
<connector><targetReference>Clear</targetReference></connector></rules></decisions>
<recordUpdates><name>Clear</name><object>Account</object><filters><field>Id</field><operator>EqualTo</operator><value><elementReference>row.Id</elementReference></value></filters>
<inputAssignments><field>Phone</field></inputAssignments></recordUpdates></Flow>`
				g, report := flow.Compile(&f.catalog, []byte(file))
				if !report.Supported {
					t.Fatal(report)
				}
				// Distinct area codes keep the standard Account duplicate rule from matching cases.
				initialPhone := fmt.Sprintf("%d-555-0100", 200+2*i+j)
				row := map[string]any{"Name": tc.name, "Phone": initialPhone, tc.field: tc.input}
				id, err := f.tx.Create(t.Context(), "Account", row)
				check(t, err)
				row["Id"] = id
				raw, err := json.Marshal(row)
				check(t, err)
				results, err := Run(t.Context(), f.tx, g, Origin{}, []input{{"row": raw}}, time.Time{})
				check(t, err)
				if !results[0].OK {
					t.Fatal(results[0])
				}
				res, err := f.tx.Query(t.Context(), "SELECT Phone FROM Account WHERE Id = '"+id+"'", soql.Options{})
				check(t, err)
				if len(res.Records) != 1 {
					t.Fatal(res.Records)
				}
				var want any = initialPhone
				if tc.blank == (operator == "EqualTo") {
					want = nil
				}
				if phone, ok := res.Records[0]["Phone"]; !ok || phone != want {
					t.Errorf("stored Phone = %v, want %v", res.Records[0], want)
				}
			})
		}
	}
}
