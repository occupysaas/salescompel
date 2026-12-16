package platform

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"salescompel/internal/dryrun"
)

// TestDryRunFlows runs the real deploy check on a declared-active flow and a
// definition naming an active version: both stay stored, both are
// flow-inactive Blockers, and the flow's item names what can't run.
func TestDryRunFlows(t *testing.T) {
	s := testStore(t)
	p := dryTenant(t, s)
	dir := t.TempDir()
	meta := filepath.Join(dir, "metadata")
	put := func(rel, data string) {
		t.Helper()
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
	put("flows/Intake.flow", `<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><label>Intake</label><status>Active</status>`+
		`<processType>AutoLaunchedFlow</processType><recordUpdates><name>U</name></recordUpdates></Flow>`)
	put("flowDefinitions/Intake.flowDefinition", `<FlowDefinition xmlns="http://soap.sforce.com/2006/04/metadata"><activeVersionNumber>1</activeVersionNumber></FlowDefinition>`)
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
	want := map[string]string{
		"Flow":           dryrun.Codes["flow-inactive"] + " It can't run: processType AutoLaunchedFlow, recordUpdates U.",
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
