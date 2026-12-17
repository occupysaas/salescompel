package metadeploy

import (
	"fmt"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
)

func flowFile(label, status string) string {
	s := ""
	if status != "" {
		s = "<status>" + status + "</status>"
	}
	return `<?xml version="1.0" encoding="UTF-8"?><Flow xmlns="http://soap.sforce.com/2006/04/metadata"><label>` + label +
		`</label><processType>AutoLaunchedFlow</processType><start/><recordUpdates><name>Mark</name><object>Account</object><inputAssignments><field>Description</field><value><stringValue>updated</stringValue></value></inputAssignments></recordUpdates>` + s + `</Flow>`
}

func definitionFile(active int) string {
	return fmt.Sprintf(`<FlowDefinition xmlns="http://soap.sforce.com/2006/04/metadata"><activeVersionNumber>%d</activeVersionNumber><masterLabel>Def</masterLabel></FlowDefinition>`, active)
}

func (f fixture) flows(files map[string]string, opts mdapi.DeployOptions) mdapi.DeployResult {
	f.t.Helper()
	files["package.xml"] = manifestOf("Flow", "FlowDefinition")
	return f.deploy(archive(f.t, files), opts)
}

func (f fixture) flowFiles(files map[string]string) mdapi.DeployResult {
	f.t.Helper()
	r := f.flows(files, mdapi.DeployOptions{RollbackOnError: true})
	if !r.Success {
		f.t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	return r
}

// versions lists the stored versions of a flow as "n:label", by number.
func (f fixture) versions(name string) string {
	f.t.Helper()
	var out string
	err := f.Pool.QueryRow(f.ctx, `select coalesce(string_agg(v.version_number||':'||coalesce(v.label,''),' ' order by v.version_number),'')
 from sc_catalog.flow_definitions d join sc_catalog.flow_versions v on (v.tenant_id,v.definition_id)=(d.tenant_id,d.id)
 where d.tenant_id=$1 and lower(d.api_name)=lower($2)`, f.tenant, name).Scan(&out)
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

func (f fixture) activeVersion(name string) int {
	f.t.Helper()
	return f.count("select coalesce(max(active_version),0) from sc_catalog.flow_definitions where tenant_id=$1 and lower(api_name)=lower($2)", name)
}

func messages(r mdapi.DeployResult, kind, name string) []mdapi.DeployMessage {
	var out []mdapi.DeployMessage
	for _, m := range append(r.Details.ComponentSuccesses, r.Details.ComponentFailures...) {
		if m.ComponentType == kind && m.FullName == name {
			out = append(out, m)
		}
	}
	return out
}

func problems(ms []mdapi.DeployMessage, problemType string) []string {
	var out []string
	for _, m := range ms {
		if m.ProblemType == problemType {
			out = append(out, m.Problem)
		}
	}
	return out
}

func TestDeployFlowVersions(t *testing.T) {
	f := setup(t)
	f.flowFiles(map[string]string{"flows/X.flow": flowFile("a", "")})
	f.flowFiles(map[string]string{"flows/X.flow": flowFile("b", "")})
	if got := f.versions("X"); got != "1:a 2:b" {
		t.Fatalf("after two deploys: %q", got)
	}
	r := f.flowFiles(map[string]string{"flows/X.flow": flowFile("b", "")})
	if ms := messages(r, "Flow", "X"); len(ms) != 1 || ms[0].Changed || ms[0].Created || f.versions("X") != "1:a 2:b" {
		t.Fatalf("unchanged deploy: %+v, %q", ms, f.versions("X"))
	}
	f.flowFiles(map[string]string{"flows/X-1.flow": flowFile("a2", "")})
	f.flowFiles(map[string]string{"flows/X-3.flow": flowFile("c", "")})
	if got := f.versions("X"); got != "1:a2 2:b 3:c" {
		t.Fatalf("after X-1 and X-3: %q", got)
	}
	r = f.flows(map[string]string{"flows/X-5.flow": flowFile("e", "")}, mdapi.DeployOptions{RollbackOnError: true})
	if fs := r.Details.ComponentFailures; r.Success || len(fs) != 1 || fs[0].FullName != "X-5" || !strings.Contains(fs[0].Problem, "Version 5 of flow X") {
		t.Fatalf("X-5: %+v", r.Details.ComponentFailures)
	}
	if got := f.versions("X"); got != "1:a2 2:b 3:c" {
		t.Fatalf("after the refused X-5: %q", got)
	}
	if n := f.count("select count(*) from sc_setup.metadata_components where tenant_id=$1 and type in ('Flow','FlowDefinition')"); n != 0 {
		t.Fatalf("%d flow rows in metadata_components", n)
	}
}

func TestDeployFlowOrder(t *testing.T) {
	f := setup(t)
	files := map[string]string{"flows/X.flow": flowFile("bare", "")}
	for n := 10; n >= 1; n-- {
		files[fmt.Sprintf("flows/X-%d.flow", n)] = flowFile(fmt.Sprint(n), "")
	}
	f.flowFiles(files)
	if got := f.versions("X"); got != "1:1 2:2 3:3 4:4 5:5 6:6 7:7 8:8 9:9 10:10 11:bare" {
		t.Fatalf("versions %q", got)
	}
	// As in migration 0033, a number with a leading zero, or 0, is part of the name.
	f.flowFiles(map[string]string{"flows/Y-01.flow": flowFile("y01", ""), "flows/Y-0.flow": flowFile("y0", "")})
	if f.versions("Y-01") != "1:y01" || f.versions("Y-0") != "1:y0" || f.versions("Y") != "" {
		t.Fatalf("Y-01 %q, Y-0 %q, Y %q", f.versions("Y-01"), f.versions("Y-0"), f.versions("Y"))
	}
}

func TestDeployActiveFlowStaysInactive(t *testing.T) {
	f := setup(t)
	files := func() map[string]string { return map[string]string{"flows/X.flow": flowFile("a", "Active")} }
	for _, opts := range []mdapi.DeployOptions{{CheckOnly: true, RollbackOnError: true}, {RollbackOnError: true}} {
		r := f.flows(files(), opts)
		ms := messages(r, "Flow", "X")
		w := problems(ms, "Warning")
		if !r.Success || len(ms) != 2 || ms[0].ProblemType != "Info" || len(w) != 1 ||
			w[0] != "Version 1 of flow X stays inactive. Flows don't run in SalesCompel yet: processType AutoLaunchedFlow, start, recordUpdates Mark." {
			t.Fatalf("check only %v: success %v, %+v", opts.CheckOnly, r.Success, ms)
		}
	}
	if f.versions("X") != "1:a" || f.activeVersion("X") != 0 {
		t.Fatalf("stored %q, active %d", f.versions("X"), f.activeVersion("X"))
	}
	var declared string
	if err := f.Pool.QueryRow(f.ctx, "select declared_status from sc_catalog.flow_versions where tenant_id=$1", f.tenant).Scan(&declared); err != nil || declared != "Active" {
		t.Fatalf("declared status %q, %v", declared, err)
	}
}

func TestDeployFlowDefinitionWins(t *testing.T) {
	f := setup(t)
	r := f.flowFiles(map[string]string{"flows/X.flow": flowFile("a", "Draft"), "flowDefinitions/X.flowDefinition": definitionFile(1)})
	if w := problems(messages(r, "FlowDefinition", "X"), "Warning"); len(w) != 1 || !strings.HasPrefix(w[0], "Version 1 of flow X stays inactive.") {
		t.Fatalf("definition warning %v", w)
	}
	// The definition wins over the flow's own status: one Warning, not two.
	r = f.flowFiles(map[string]string{"flows/X.flow": flowFile("b", "Active"), "flowDefinitions/X.flowDefinition": definitionFile(1)})
	if w := problems(messages(r, "Flow", "X"), "Warning"); len(w) != 0 {
		t.Fatalf("flow warning beside its definition: %v", w)
	}
	// activeVersionNumber 0 deactivates a running version.
	if _, err := f.Pool.Exec(f.ctx, "update sc_catalog.flow_definitions set active_version=2 where tenant_id=$1", f.tenant); err != nil {
		t.Fatal(err)
	}
	r = f.flowFiles(map[string]string{"flowDefinitions/X.flowDefinition": definitionFile(0)})
	if ms := messages(r, "FlowDefinition", "X"); f.activeVersion("X") != 0 || len(ms) != 1 || !ms[0].Changed {
		t.Fatalf("after activeVersionNumber 0: active %d, %+v", f.activeVersion("X"), ms)
	}
	var file string
	if err := f.Pool.QueryRow(f.ctx, "select convert_from(definition_file,'UTF8') from sc_catalog.flow_definitions where tenant_id=$1", f.tenant).Scan(&file); err != nil || file != definitionFile(0) {
		t.Fatalf("stored file %q, %v", file, err)
	}
}

func TestDeployDefinitionWithoutFlow(t *testing.T) {
	f := setup(t)
	r := f.flowFiles(map[string]string{"flowDefinitions/Z.flowDefinition": definitionFile(1)})
	if w := problems(messages(r, "FlowDefinition", "Z"), "Warning"); len(w) != 1 || !strings.Contains(w[0], "no such version 1") {
		t.Fatalf("warning %v", w)
	}
	if n := f.count("select count(*) from sc_catalog.flow_definitions where tenant_id=$1 and api_name='Z' and definition_file is not null"); n != 1 || f.versions("Z") != "" {
		t.Fatalf("definition stored %d, versions %q", n, f.versions("Z"))
	}
}

func TestDeployReplaceActiveVersionFails(t *testing.T) {
	f := setup(t)
	f.flowFiles(map[string]string{"flows/X.flow": flowFile("a", "")})
	// Only flow.Activate sets the active version; no runtime can run a flow
	// yet, so the test sets it directly.
	if _, err := f.Pool.Exec(f.ctx, "update sc_catalog.flow_definitions set active_version=1 where tenant_id=$1", f.tenant); err != nil {
		t.Fatal(err)
	}
	r := f.flows(map[string]string{"flows/X-1.flow": flowFile("changed", "")}, mdapi.DeployOptions{RollbackOnError: true})
	if fs := r.Details.ComponentFailures; r.Success || len(fs) != 1 || fs[0].Problem != "Version 1 of flow X is active and can't be replaced." {
		t.Fatalf("%+v", r.Details.ComponentFailures)
	}
	// The active version's own bytes replace nothing, so they deploy.
	f.flowFiles(map[string]string{"flows/X-1.flow": flowFile("a", "")})
	if f.versions("X") != "1:a" || f.activeVersion("X") != 1 {
		t.Fatalf("same bytes: versions %q, active %d", f.versions("X"), f.activeVersion("X"))
	}
	// A bare deploy of new bytes adds an inactive version beside it.
	f.flowFiles(map[string]string{"flows/X.flow": flowFile("b", "")})
	if f.versions("X") != "1:a 2:b" || f.activeVersion("X") != 1 {
		t.Fatalf("versions %q, active %d", f.versions("X"), f.activeVersion("X"))
	}
}

func (f fixture) destroyFlows(files map[string]string, kind string, names ...string) mdapi.DeployResult {
	p := mdapi.Package{Types: []mdapi.PackageType{{Name: kind, Members: names}}}
	files["destructiveChanges.xml"] = string(p.Marshal())
	return f.flows(files, mdapi.DeployOptions{RollbackOnError: true})
}

func TestDestructiveFlow(t *testing.T) {
	f := setup(t)
	f.flowFiles(map[string]string{"flows/X-1.flow": flowFile("1", ""), "flows/X-2.flow": flowFile("2", ""), "flows/X-3.flow": flowFile("3", ""),
		"flowDefinitions/X.flowDefinition": definitionFile(0)})
	if r := f.destroyFlows(map[string]string{}, "Flow", "X-1"); !r.Success || f.versions("X") != "2:2 3:3" {
		t.Fatalf("X-1: %+v, %q", r.Details, f.versions("X"))
	}
	if _, err := f.Pool.Exec(f.ctx, "update sc_catalog.flow_definitions set active_version=3 where tenant_id=$1", f.tenant); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"X-3": "Version 3 of flow X is active and can't be deleted.", "X": "Flow X has an active version (3) and can't be deleted."} {
		r := f.destroyFlows(map[string]string{}, "Flow", name)
		if fs := r.Details.ComponentFailures; r.Success || len(fs) != 1 || fs[0].Problem != want {
			t.Fatalf("%s: %+v", name, fs)
		}
	}
	if r := f.destroyFlows(map[string]string{}, "Flow", "X-9"); !r.Success || len(problems(messages(r, "Flow", "X-9"), "Warning")) != 1 {
		t.Fatalf("X-9: %+v", r.Details)
	}
	// A FlowDefinition delete removes only the file.
	if r := f.destroyFlows(map[string]string{}, "FlowDefinition", "X"); !r.Success || f.versions("X") != "2:2 3:3" || f.activeVersion("X") != 3 ||
		f.count("select count(*) from sc_catalog.flow_definitions where tenant_id=$1 and definition_file is not null") != 0 {
		t.Fatalf("FlowDefinition delete: %+v", r.Details)
	}
	if _, err := f.Pool.Exec(f.ctx, "update sc_catalog.flow_definitions set active_version=null where tenant_id=$1", f.tenant); err != nil {
		t.Fatal(err)
	}
	if r := f.destroyFlows(map[string]string{}, "Flow", "X"); !r.Success || f.count("select count(*) from sc_catalog.flow_definitions where tenant_id=$1") != 0 {
		t.Fatalf("bare X: %+v", r.Details)
	}
}

func TestFlowNotInRemainders(t *testing.T) {
	f := setup(t)
	f.flowFiles(map[string]string{"flows/X.flow": flowFile("a", ""), "flowDefinitions/X.flowDefinition": definitionFile(0)})
	if n := f.count("select count(*) from sc_setup.metadata_remainders where tenant_id=$1 and type in ('Flow','FlowDefinition')"); n != 0 {
		t.Fatalf("%d remainders", n)
	}
}
