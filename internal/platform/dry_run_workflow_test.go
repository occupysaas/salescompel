package platform

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/dryrun"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

const (
	dryWorkflowTask  = `<tasks><fullName>Call</fullName><assignedToType>owner</assignedToType><subject>Call</subject></tasks>`
	dryWorkflowAlert = `<alerts><fullName>Mail</fullName></alerts>`
)

func dryWorkflowRule(name, kind, action string) string {
	return `<rules><fullName>` + name + `</fullName><active>true</active><formula>TRUE</formula><triggerType>onCreateOnly</triggerType><actions><name>` + action + `</name><type>` + kind + `</type></actions></rules>`
}

// dryRunWorkflows runs the real dry run on a package and returns its Workflow
// items. manifest holds the types of package.xml.
func dryRunWorkflows(t *testing.T, s *Store, tenant, manifest string, files map[string]string) []dryrun.Item {
	t.Helper()
	dir := t.TempDir()
	meta, input, zip := filepath.Join(dir, "md"), filepath.Join(dir, "in"), filepath.Join(dir, "md.zip")
	must(t, os.MkdirAll(input, 0o700))
	write := func(name, data string) {
		must(t, os.MkdirAll(filepath.Dir(filepath.Join(meta, name)), 0o700))
		must(t, os.WriteFile(filepath.Join(meta, name), []byte(data), 0o600))
	}
	write("package.xml", `<Package xmlns="http://soap.sforce.com/2006/04/metadata">`+manifest+`<version>65.0</version></Package>`)
	for name, data := range files {
		write(name, data)
	}
	zipFolder(t, meta, zip)
	report, err := s.DryRun(t.Context(), DryRunOptions{Tenant: tenant, Inputs: []string{input}, Metadata: zip})
	if err != nil {
		t.Fatal(err)
	}
	var got []dryrun.Item
	for _, it := range report.Items {
		if strings.HasPrefix(it.Type, "Workflow") {
			got = append(got, it)
		}
	}
	return got
}

// TestDryRunWorkflowExportedField: a rule that updates a field the same export
// creates can run.
func TestDryRunWorkflowExportedField(t *testing.T) {
	s := testStore(t)
	got := dryRunWorkflows(t, s, dryTenant(t, s).Tenant, `<types><members>*</members><name>CustomObject</name></types><types><members>*</members><name>Workflow</name></types>`, map[string]string{
		"objects/Account.object":     `<CustomObject xmlns="http://soap.sforce.com/2006/04/metadata"><fields><fullName>Founded__c</fullName><label>Founded</label><type>Date</type></fields></CustomObject>`,
		"workflows/Account.workflow": `<Workflow><fieldUpdates><fullName>Clear</fullName><name>Clear</name><field>Founded__c</field><operation>Null</operation></fieldUpdates>` + dryWorkflowRule("Runs", "FieldUpdate", "Clear") + `</Workflow>`,
	})
	if len(got) != 1 || got[0].Name != "Account.Runs" || got[0].Classification != dryrun.Supported || got[0].Code != "" {
		t.Fatalf("items: %+v", got)
	}
}

// TestDryRunWorkflowStoredAction: a package that holds only a rule is judged
// with the action the target already has.
func TestDryRunWorkflowStoredAction(t *testing.T) {
	s := testStore(t)
	p := dryTenant(t, s)
	set, err := workflow.Parse("Account", []byte("<Workflow>"+dryWorkflowTask+dryWorkflowRule("Stored", "Task", "Call")+"</Workflow>"))
	if err != nil {
		t.Fatal(err)
	}
	if err = metadata.OwnerTx(t.Context(), s.pool, p.Tenant, func(tx pgx.Tx) error { return workflow.Merge(t.Context(), tx, set, p.User) }); err != nil {
		t.Fatal(err)
	}
	got := dryRunWorkflows(t, s, p.Tenant, `<types><members>*</members><name>Workflow</name></types>`, map[string]string{
		"workflows/Account.workflow": "<Workflow>" + dryWorkflowRule("Only", "Task", "Call") + "</Workflow>",
	})
	if len(got) != 1 || got[0].Name != "Account.Only" || got[0].Code != "" {
		t.Fatalf("items: %+v", got)
	}
}

// TestDryRunWorkflowOneChild: a manifest that names one rule doesn't hide the
// file's other active rules, although the deploy would leave them out.
func TestDryRunWorkflowOneChild(t *testing.T) {
	s := testStore(t)
	got := dryRunWorkflows(t, s, dryTenant(t, s).Tenant, `<types><members>Account.Named</members><name>WorkflowRule</name></types>`, map[string]string{
		"workflows/Account.workflow": "<Workflow>" + dryWorkflowTask + dryWorkflowAlert + dryWorkflowRule("Named", "Task", "Call") + dryWorkflowRule("Other", "Alert", "Mail") + "</Workflow>",
	})
	codes := map[string]string{}
	for _, it := range got {
		codes[it.Name] = it.Code
	}
	if len(got) != 2 || !maps.Equal(codes, map[string]string{"Account.Named": "", "Account.Other": "automation-inactive"}) {
		t.Fatalf("items: %+v", got)
	}
}
