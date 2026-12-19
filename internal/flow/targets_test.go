package flow

import (
	"strings"
	"testing"
)

func TestCheckTargets(t *testing.T) {
	tx := ownerTx(t)
	for _, tc := range []struct {
		name, process, trigger string
		deploying              bool
		code                   string
	}{
		{"Missing", "", "", false, CodeInvalidReference},
		{"Packaged", "", "", true, ""},
		{"Inactive", "AutoLaunchedFlow", "", false, ""},
		{"Triggered", "AutoLaunchedFlow", "RecordAfterSave", false, CodeUnsupportedOption},
		{"Screen", "Flow", "", false, CodeUnsupportedOption},
		{"PackagedScreen", "Flow", "", true, ""},
	} {
		if tc.process != "" {
			_, _, err := AddVersion(t.Context(), tx, tc.name, []byte("<Flow><processType>"+tc.process+"</processType><start><triggerType>"+tc.trigger+"</triggerType></start></Flow>"), "fixture")
			if err != nil {
				t.Fatal(err)
			}
		}
		g := &Graph{Nodes: map[string]*Node{"Call": {Kind: "subflows", Name: "Call", Subflow: &SubflowOp{Flow: tc.name}}}}
		reasons, err := CheckTargets(t.Context(), tx, g, "Parent", map[string]bool{strings.ToLower(tc.name): tc.deploying})
		if err != nil || tc.code == "" && len(reasons) != 0 || tc.code != "" && (len(reasons) != 1 || reasons[0].Code != tc.code) {
			t.Fatal(tc, reasons, err)
		}
	}
}
