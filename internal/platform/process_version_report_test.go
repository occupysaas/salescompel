package platform

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/dryrun"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
)

func TestDryRunNamesMissingProcessVersion(t *testing.T) {
	s := testStore(t)
	p := dryTenant(t, s)
	rep := dryRunFlowFiles(t, s, p, map[string]string{"flows/P.flow": "<Flow><status>Draft</status><processType>InvocableProcess</processType><startElementReference>Step</startElementReference><decisions><name>Step</name></decisions></Flow>", "flowDefinitions/P.flowDefinition": "<FlowDefinition><activeVersionNumber>9</activeVersionNumber></FlowDefinition>"})
	for _, it := range rep.Items {
		if it.Type == "FlowDefinition" {
			if it.Code != "flow-inactive" || it.Severity != dryrun.Blocker || !strings.Contains(it.Message, "version 9") {
				t.Fatal(it)
			}
			return
		}
	}
	t.Fatal("no definition")
}

func TestSetupProcessVersionReportsMissingLaunch(t *testing.T) {
	f := newWriteFixture(t)
	launching := func(target, field string) string {
		return "<Flow><processType>InvocableProcess</processType><startElementReference>Launch</startElementReference><actionCalls><name>Launch</name><actionType>flow</actionType><actionName>" + target + "</actionName></actionCalls>" +
			"<recordUpdates><name>Write</name><object>Account</object><inputAssignments><field>" + field + "</field><value><stringValue>x</stringValue></value></inputAssignments></recordUpdates></Flow>"
	}
	child := "<Flow><processType>AutoLaunchedFlow</processType><start/></Flow>"
	// One entry for each version.
	want := []string{"MissingChild", "Nope__c", "cycle", ""}
	err := metadata.OwnerTx(t.Context(), f.s.pool, f.tenant, func(tx pgx.Tx) error {
		if _, _, err := flow.AddVersion(t.Context(), tx, "Child", []byte(child), f.user); err != nil {
			return err
		}
		if report, err := flow.Activate(t.Context(), tx, "Child", 1); err != nil || !report.Supported {
			t.Fatal(report, err)
		}
		for _, xml := range []string{launching("MissingChild", "Description"), launching("Child", "Nope__c"), launching("Caller", "Description"), launching("Child", "Description")} {
			if _, _, err := flow.AddVersion(t.Context(), tx, "Caller", []byte(xml), f.user); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, v := range flowDetailOf(t, f.readFixture, "Caller")["versions"].([]any) {
		version := v.(map[string]any)
		reason := want[int(version["number"].(float64))-1]
		report := version["report"].(map[string]any)
		if report["supported"] != (reason == "") || !strings.Contains(strings.ToLower(fmt.Sprint(report["reasons"])), strings.ToLower(reason)) {
			t.Errorf("version %v: %v", version["number"], report)
		}
		seen++
	}
	if seen != len(want) {
		t.Fatal(seen, "versions")
	}
}
