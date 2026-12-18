package flow

import (
	"testing"

	"salescompel/internal/formula"
)

func TestPriorFormulasInFlow(t *testing.T) {
	snap := beforeCatalog(t)
	tx := ownerTx(t)
	if _, err := tx.Exec(t.Context(), "SET LOCAL ROLE salescompel_records"); err != nil {
		t.Fatal(err)
	}
	rows := []map[string]any{
		{"$record.name": "new", "$record__prior": nil},
		{"$record.name": "new", "$record__prior": map[string]any{"Name": "old"}, "$record__prior.name": "old"},
		{"$record.name": "new", "$record__prior": map[string]any{}},
	}
	for _, tc := range []struct {
		source, typ string
		want        []any
	}{
		{"ISNEW()", "Boolean", []any{true, false, false}},
		{"ISCHANGED({!$Record.Name})", "Boolean", []any{false, true, true}},
		{"PRIORVALUE({!$Record.Name})", "String", []any{"new", "old", nil}},
	} {
		t.Run(tc.source, func(t *testing.T) {
			g, r := Compile(snap, beforeXML("CreateAndUpdate", "", "<formulas><name>F</name><dataType>"+tc.typ+"</dataType><expression>"+tc.source+"</expression></formulas>"))
			if !r.Supported {
				t.Fatal(r)
			}
			got, err := formula.EvalParams(t.Context(), tx, g.Resources["F"].Formula.Checked, formula.Env{}, rows)
			if err != nil || len(got) != len(rows) {
				t.Fatal(got, err)
			}
			for i, v := range got {
				if v.Err || v.Value != tc.want[i] {
					t.Errorf("row %d: %+v, want %v", i, v, tc.want[i])
				}
			}
		})
	}
}

func TestTriggeredDecisionIsChanged(t *testing.T) {
	snap := beforeCatalog(t)
	_, r := Compile(snap, beforeXML("Update", "", "<decisions><name>D</name><rules><conditions><leftValueReference>$Record.Name</leftValueReference><operator>IsChanged</operator><rightValue><booleanValue>true</booleanValue></rightValue></conditions></rules></decisions>"))
	if !r.Supported {
		t.Fatal(r)
	}
}
