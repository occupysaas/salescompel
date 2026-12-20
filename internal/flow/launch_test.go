package flow

import (
	"strings"
	"testing"
)

const launchElement = "<actionCalls><name>First</name><actionType>flow</actionType><actionName>Child</actionName><inputParameters><name>SObject</name><value><elementReference>row</elementReference></value></inputParameters></actionCalls>"

func TestLaunchCompiles(t *testing.T) {
	snap := processCatalog(t)
	for _, tc := range []struct{ file, ref string }{
		{pbFile("onAllChanges", "row", "prior", pbStart, launchElement, false), "$Record"},
		{"<Flow><processType>InvocableProcess</processType>" + pbStart + pbVar("row", "SObject", pbRecord) + launchElement + "</Flow>", "row"},
	} {
		g, r := Compile(snap, []byte(tc.file))
		if !r.Supported {
			t.Fatal(r)
		}
		op := g.Nodes["First"].Subflow
		if op == nil || op.Flow != "Child" || len(op.Inputs) != 1 || op.Inputs[0].Name != "SObject" || op.Inputs[0].Value.Ref != tc.ref {
			t.Fatal(op)
		}
	}
}

func TestLaunchOnlyInProcesses(t *testing.T) {
	snap := processCatalog(t)
	_, r := Compile(snap, []byte("<Flow><processType>AutoLaunchedFlow</processType><start/>"+pbVar("row", "SObject", pbRecord)+launchElement+"</Flow>"))
	wantRecordReason(t, r, CodeUnsupportedOption, "flow")
	tx := ownerTx(t)
	_, _, err := AddVersion(t.Context(), tx, "Child", []byte("<Flow><processType>InvocableProcess</processType>"+pbStart+pbFirst+"</Flow>"), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	g := &Graph{Nodes: map[string]*Node{"Call": {Kind: "subflows", Subflow: &SubflowOp{Flow: "Child"}}}}
	reasons, err := CheckTargets(t.Context(), tx, g, "Parent", nil)
	if err != nil || len(reasons) != 1 || reasons[0].Code != CodeUnsupportedOption {
		t.Fatal(reasons, err)
	}
}

func TestLaunchTargets(t *testing.T) {
	snap := processCatalog(t)
	tx := ownerTx(t)
	for _, tc := range []struct {
		name, kind, body, want string
		active                 bool
	}{
		{"Absent", "", "", "doesn't exist", false},
		{"Draft", "AutoLaunchedFlow", "<start/>", "isn't active", false},
		{"Triggered", "AutoLaunchedFlow", "<start><triggerType>RecordAfterSave</triggerType></start>", "can't be launched by a process", true},
		{"Screen", "Flow", "<start/>", "can't be launched by a process", true},
		{"Broken", "AutoLaunchedFlow", "<start/><unknown><name>Bad</name></unknown>", "can't run:", true},
		{"Parent", "", "", "cycle", false},
		{"Invocable", "InvocableProcess", pbStart + pbFirst, "", true},
		{"Valid", "AutoLaunchedFlow", "<start/>", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.kind != "" {
				_, _, err := AddVersion(t.Context(), tx, tc.name, []byte("<Flow><processType>"+tc.kind+"</processType>"+tc.body+"</Flow>"), "fixture")
				if err != nil {
					t.Fatal(err)
				}
				if tc.active {
					_, err = tx.Exec(t.Context(), "UPDATE sc_catalog.flow_definitions SET active_version=1 WHERE api_name=$1", tc.name)
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			g, r := Compile(snap, []byte(pbFile("onAllChanges", "row", "prior", pbStart, strings.Replace(launchElement, "Child", tc.name, 1), false)))
			if !r.Supported {
				t.Fatal(r)
			}
			reasons, err := CheckTargets(t.Context(), tx, g, "Parent", nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(reasons) != 0 {
					t.Fatal(reasons)
				}
				return
			}
			if len(reasons) != 1 || !strings.Contains(strings.ToLower(reasons[0].Message), tc.want) || !strings.Contains(reasons[0].Message, tc.name) || !strings.Contains(reasons[0].Message, "First") {
				t.Fatal(reasons)
			}
		})
	}
}
