package metadeploy

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

func TestProcessLaunchUsesFinalReplacement(t *testing.T) {
	f := launchFixture(t)
	flow.RegisterType("Flow", "")
	t.Cleanup(func() { flow.UnregisterType("Flow", "") })
	f.flowFiles(map[string]string{"flows/X-1.flow": flowFile("one", "Draft"), "flows/X-2.flow": flowFile("two", "Active")})
	r := f.flowFiles(map[string]string{"flows/C.flow": launchingFile("X"), "flows/X-1.flow": flowFile("one", "Active"), "flows/X-2.flow": strings.Replace(flowFile("screen", "Active"), "AutoLaunchedFlow", "Flow", 1)})
	w := problems(messages(r, "Flow", "C"), "Warning")
	if f.activeVersion("C") != 0 || f.activeVersion("X") != 2 || len(w) != 1 || !strings.Contains(w[0], "X can't be launched") {
		t.Fatal(r.Details, w)
	}
}
func TestDeployInvocableFormulaMatchesCheckOnly(t *testing.T) {
	f := launchFixture(t)
	for _, k := range []string{"variables", "formulas", "decisions"} {
		flow.Register(k)
		t.Cleanup(func() { flow.Unregister(k) })
	}
	file := "<Flow><status>Active</status><processType>InvocableProcess</processType><startElementReference>Check</startElementReference><decisions><name>Check</name></decisions><variables><name>SObject</name><dataType>SObject</dataType><objectType>Account</objectType><isInput>true</isInput></variables><formulas><name>F</name><dataType>String</dataType><expression>{!sobject.Parent.Name}</expression></formulas></Flow>"
	for _, check := range []bool{true, false} {
		r := f.flows(map[string]string{"flows/C.flow": file}, mdapi.DeployOptions{CheckOnly: check, RollbackOnError: true})
		if !r.Success || len(problems(messages(r, "Flow", "C"), "Warning")) != 0 {
			t.Fatalf("checkOnly=%v: %+v", check, r)
		}
	}
}
func TestProcessLaunchChecksNestedSubflows(t *testing.T) {
	f := launchFixture(t)
	linked := func(name string) string {
		return strings.Replace(parentFile(name), "<start/>", "<start><connector><targetReference>Call</targetReference></connector></start>", 1)
	}
	f.flowFiles(map[string]string{"flows/Leaf.flow": flowFile("leaf", "Active"), "flows/Grand.flow": linked("Leaf"), "flows/Middle.flow": linked("Grand")})
	f.flowFiles(map[string]string{"flowDefinitions/Leaf.flowDefinition": definitionFile(0)})
	if !f.destroyFlows(map[string]string{}, "Flow", "Leaf").Success {
		t.Fatal("delete")
	}
	r := f.flowFiles(map[string]string{"flows/Caller.flow": launchingFile("Middle")})
	w := problems(messages(r, "Flow", "Caller"), "Warning")
	if f.activeVersion("Caller") != 0 || len(w) != 1 || !strings.Contains(w[0], "Leaf") {
		t.Fatal(r.Details, w)
	}
	if a := f.runFlowJob("Middle", 1); a.Outcome != FlowActivated {
		t.Fatal(a)
	}
}
func TestSubflowInvocableRefusalNamesLaunchAction(t *testing.T) {
	f := launchFixture(t)
	r := f.flowFiles(map[string]string{"flows/A.flow": parentFile("Z"), "flows/Z.flow": launchingFile("X"), "flows/X.flow": flowFile("child", "Active")})
	w := problems(messages(r, "Flow", "A"), "Warning")
	if len(w) != 1 || !strings.Contains(w[0], "Z") || !strings.Contains(w[0], "process launch") {
		t.Fatal(w)
	}
}

func TestImportResolvesOnlyReferencedFlows(t *testing.T) {
	f := launchFixture(t)
	f.flowFiles(map[string]string{"flows/Unused.flow": flowFile("unused", "Active"), "flows/Used.flow": flowFile("used", "Active")})
	for _, tc := range []struct {
		files map[string]string
		calls int
	}{
		{map[string]string{"package.xml": manifestOf("CustomLabels"), "labels/CustomLabels.labels": "<CustomLabels><labels><fullName>Greeting</fullName><value>Hello</value></labels></CustomLabels>"}, 0},
		{map[string]string{"package.xml": manifestOf("Flow"), "flows/Caller.flow": launchingFile("Used")}, 1},
	} {
		r := f.check(archive(t, tc.files))
		if len(r.Components) == 0 || r.StoredFlows != nil {
			t.Fatal(r)
		}
		calls := 0
		for _, c := range r.Components {
			calls += len(c.FlowTargets)
			if c.Component.FullName == "Caller" && !c.FlowTargets["used"].Active {
				t.Fatal(c)
			}
		}
		if calls != tc.calls {
			t.Fatalf("%d flows resolved, want %d", calls, tc.calls)
		}
	}
}

// Plan 71 lets an ordinary flow activate whose subflow runs only for
// administrators, or is a packaged screen flow. Launching it would fail saves.
func TestProcessLaunchRefusesSubflowThatCannotRun(t *testing.T) {
	f := launchFixture(t)
	flow.RegisterType("Flow", "")
	t.Cleanup(func() { flow.UnregisterType("Flow", "") })
	r := f.flowFiles(map[string]string{
		"flows/Draft.flow": flowFile("draft", "Draft"), "flows/CallsDraft.flow": parentFile("Draft"), "flows/A.flow": launchingFile("CallsDraft"),
		"flows/Screen.flow": strings.Replace(flowFile("screen", "Active"), "AutoLaunchedFlow", "Flow", 1), "flows/CallsScreen.flow": parentFile("Screen"), "flows/B.flow": launchingFile("CallsScreen"),
	})
	if !r.Success || f.activeVersion("CallsDraft") != 1 || f.activeVersion("CallsScreen") != 1 {
		t.Fatalf("%+v", r.Details)
	}
	for name, want := range map[string]string{"A": "Draft isn't active", "B": "Screen"} {
		w := problems(messages(r, "Flow", name), "Warning")
		if f.activeVersion(name) != 0 || len(w) != 1 || !strings.Contains(w[0], "can't run:") || !strings.Contains(w[0], want) {
			t.Errorf("%s: %v", name, w)
		}
		if job := f.runFlowJob(name, 1); job.Outcome != FlowRefused || !strings.Contains(job.Report.Reasons[0].Message, want) {
			t.Errorf("%s: %+v", name, job)
		}
	}
}

// Nothing a process needs has to be written before it: the deploy checks the
// launches after the last write.
func TestProcessLaunchChecksAfterLastWrite(t *testing.T) {
	f := launchFixture(t)
	r := f.flowFiles(map[string]string{"flows/A.flow": launchingFile("Middle"), "flows/Middle.flow": parentFile("Z"), "flows/Z.flow": flowFile("leaf", "Active")})
	if !r.Success || f.activeVersion("A") != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestDeployFailsWhenLaunchTargetChanges(t *testing.T) {
	f := launchFixture(t)
	f.flowFiles(map[string]string{"flows/X.flow": flowFile("target", "Active")})
	files := map[string]string{"package.xml": manifestOf("Flow"), "flows/C.flow": launchingFile("X")}
	a, err := mdapi.ReadZip(archive(t, files), mdapi.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	cs, _, _ := Components(a)
	j := job{tenant: f.tenant, user: "fixture"}
	r := mdapi.DeployResult{Details: details()}
	ops, err := f.Engine.validate(f.ctx, j, a, cs, r.Details)
	if err != nil {
		t.Fatal(err)
	}
	// Another administrator is faster.
	if err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error { return flow.Deactivate(f.ctx, tx, "X") }); err != nil {
		t.Fatal(err)
	}
	err = f.Engine.apply(f.ctx, j, ops, &r)
	if err == nil || !strings.Contains(err.Error(), "the process C can't be activated") || !strings.Contains(err.Error(), "X isn't active") {
		t.Fatal(err)
	}
	if f.versions("C") != "" {
		t.Fatal("the failed deploy stored C")
	}
}

func TestDeleteObjectDropsProcessItems(t *testing.T) {
	f := setup(t)
	object := "<CustomObject><label>Probe</label><pluralLabel>Probes</pluralLabel><nameField><label>Name</label><type>Text</type></nameField><deploymentStatus>Deployed</deploymentStatus><sharingModel>ReadWrite</sharingModel></CustomObject>"
	if r := f.deploy(archive(t, map[string]string{"package.xml": manifestOf("CustomObject"), "objects/Probe__c.object": object}), mdapi.DeployOptions{RollbackOnError: true}); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	f.twoProcessVersions()
	f.waits(1, "pending", "running", "failed")
	f.waits(2, "pending")
	// Version 2's item belongs to an Account, the others to the object.
	if _, err := f.Pool.Exec(f.ctx, `UPDATE sc_flow.scheduled_items SET record_id=CASE WHEN id='0SI2-0' THEN '001' ELSE
 (SELECT prefix FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Probe__c') END||'000000000001AAA' WHERE tenant_id=$1`, f.tenant); err != nil {
		t.Fatal(err)
	}
	if r := f.deploy(archive(t, destroys(member("CustomObject", "Probe__c"))), mdapi.DeployOptions{RollbackOnError: true}); !r.Success {
		t.Fatalf("%+v", r.Details)
	}
	if n := f.count("SELECT count(*) FROM sc_flow.scheduled_items WHERE tenant_id=$1"); n != 1 {
		t.Fatalf("%d items left, want the Account's", n)
	}
	if r := f.destroyFlows(map[string]string{}, "Flow", "X-1"); !r.Success || f.versions("X") != "2:2" {
		t.Fatalf("%+v", r.Details)
	}
}
