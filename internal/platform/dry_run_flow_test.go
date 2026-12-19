package platform

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/dryrun"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
)

// dryRunFlowFiles dry-runs a metadata ZIP of flows and flow definitions.
func dryRunFlowFiles(t *testing.T, s *Store, p Principal, files map[string]string) dryrun.Report {
	t.Helper()
	dir := t.TempDir()
	meta := filepath.Join(dir, "metadata")
	put := func(rel, data string) {
		path := filepath.Join(meta, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("package.xml", `<Package xmlns="http://soap.sforce.com/2006/04/metadata"><types><members>*</members><name>Flow</name></types>`+
		`<types><members>*</members><name>FlowDefinition</name></types><version>65.0</version></Package>`)
	for rel, data := range files {
		put(rel, data)
	}
	zip := filepath.Join(dir, "metadata.zip")
	zipFolder(t, meta, zip)
	input := filepath.Join(dir, "input")
	if err := os.Mkdir(input, 0700); err != nil {
		t.Fatal(err)
	}
	rep, err := s.DryRun(context.Background(), DryRunOptions{Tenant: p.Tenant, Inputs: []string{input}, Metadata: zip})
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

// TestDryRunFlows runs the real deploy check on a declared-active flow and a
// definition naming an active version: both stay stored, both are
// flow-inactive Blockers, and the flow's item names what can't run.
func TestDryRunFlows(t *testing.T) {
	s := testStore(t)
	p := dryTenant(t, s)
	rep := dryRunFlowFiles(t, s, p, map[string]string{
		"flows/Intake.flow": `<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><label>Intake</label><status>Active</status>` +
			`<processType>AutoLaunchedFlow</processType><recordUpdates><name>U</name></recordUpdates></Flow>`,
		"flowDefinitions/Intake.flowDefinition": `<FlowDefinition xmlns="http://soap.sforce.com/2006/04/metadata"><activeVersionNumber>1</activeVersionNumber></FlowDefinition>`,
	})
	want := map[string]string{
		"Flow":           dryrun.Codes["flow-inactive"] + " It can't run: start, recordUpdates U.",
		"FlowDefinition": dryrun.Codes["flow-inactive"],
	}
	for _, it := range rep.Items {
		msg, ok := want[it.Type]
		if !ok {
			continue
		}
		if it.Name != "Intake" || it.Code != "flow-inactive" || it.Severity != dryrun.Blocker || it.Classification != dryrun.StoredNotEnforced || it.Message != msg {
			t.Fatalf("%s item: %+v\nwant message %q", it.Type, it, msg)
		}
		delete(want, it.Type)
	}
	if len(want) > 0 {
		t.Fatalf("no item for %v in %+v", want, rep.Items)
	}
}

// TestDryRunSubflowTargets checks the flows that subflows call, in the
// import and in the tenant, as activation after the load would.
func TestDryRunSubflowTargets(t *testing.T) {
	s := testStore(t)
	p := dryTenant(t, s)
	file := func(status, process, start, rest string) string {
		return `<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><label>F</label><status>` + status + `</status><processType>` + process + `</processType><start>` + start + `</start>` + rest + `</Flow>`
	}
	calls := func(status, target string) string {
		return file(status, "AutoLaunchedFlow", `<connector><targetReference>Call</targetReference></connector>`, `<subflows><name>Call</name><flowName>`+target+`</flowName></subflows>`)
	}
	plain := file("Active", "AutoLaunchedFlow", "", "")
	triggered := file("Active", "AutoLaunchedFlow", `<object>Account</object><recordTriggerType>Create</recordTriggerType><triggerType>RecordAfterSave</triggerType>`, "")
	err := metadata.OwnerTx(t.Context(), s.pool, p.Tenant, func(tx pgx.Tx) error {
		for name, content := range map[string]string{"Stored": plain, "StoredTriggered": triggered, "Replaced": triggered} {
			if _, _, err := flow.AddVersion(t.Context(), tx, name, []byte(content), p.User); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rep := dryRunFlowFiles(t, s, p, map[string]string{
		"flows/Plain.flow": plain, "flows/Triggered.flow": triggered, "flows/Screen.flow": file("Active", "Flow", "", ""), "flows/Replaced.flow": plain,
		"flows/CallsPlain.flow": calls("Active", "PLAIN"), "flows/CallsStored.flow": calls("Active", "Stored"), "flows/CallsReplaced.flow": calls("Active", "Replaced"),
		"flows/CallsMissing.flow": calls("Active", "Nowhere"), "flows/CallsItself.flow": calls("Active", "callsitself"),
		"flows/CallsTriggered.flow": calls("Active", "Triggered"), "flows/CallsScreen.flow": calls("Active", "Screen"), "flows/CallsStoredTriggered.flow": calls("Active", "StoredTriggered"),
		"flows/Draft.flow":                       calls("Draft", "Nowhere"),
		"flows/Defined.flow":                     calls("Draft", "Nowhere"),
		"flowDefinitions/Defined.flowDefinition": `<FlowDefinition xmlns="http://soap.sforce.com/2006/04/metadata"><activeVersionNumber>1</activeVersionNumber></FlowDefinition>`,
	})
	missing := "Call (Subflow) - The flow Nowhere doesn't exist."
	cantCall := func(target string) string {
		return "A Subflow element can’t reference a schedule-triggered flow or a record-triggered flow that runs before the record is saved. Remove the “" + target + "” Subflow element or change its referenced flow."
	}
	want := map[string]string{ // the checker's message; "" is a flow that runs
		"Flow CallsPlain": "", "Flow CallsStored": "", "Flow CallsReplaced": "",
		"Flow CallsMissing": missing, "FlowDefinition Defined": missing,
		"Flow CallsItself":    "The flow has a subflow which refers to a parent flow. Cycles of subflows are not allowed.",
		"Flow CallsTriggered": cantCall("Triggered"), "Flow CallsScreen": cantCall("Screen"), "Flow CallsStoredTriggered": cantCall("StoredTriggered"),
	}
	for _, it := range rep.Items {
		key := it.Type + " " + it.Name
		if key == "Flow Draft" && it.Code != "flow-stored" {
			t.Errorf("draft: %+v", it)
		}
		msg, ok := want[key]
		if !ok {
			continue
		}
		delete(want, key)
		if msg == "" {
			if it.Classification != dryrun.Supported || it.Code != "" {
				t.Errorf("%s: %+v, want supported", key, it)
			}
			continue
		}
		if it.Code != "flow-inactive" || it.Severity != dryrun.Blocker || it.Classification != dryrun.StoredNotEnforced || it.Message != dryrun.Codes["flow-inactive"]+" "+msg {
			t.Errorf("%s: %+v\nwant message %q", key, it, msg)
		}
	}
	if len(want) > 0 {
		t.Fatalf("no item for %v in %+v", want, rep.Items)
	}
}
