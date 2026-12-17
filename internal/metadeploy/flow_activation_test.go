package metadeploy

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/mdapi"
)

// No test here runs in parallel: the flow support registry is global.

// runFlowJob submits a flow activation job, runs the worker once and returns
// the finished job.
func (f fixture) runFlowJob(name string, version int) FlowActivation {
	f.t.Helper()
	id, err := SubmitFlowActivation(f.ctx, f.Pool, f.tenant, "fixture", name, version)
	if err != nil {
		f.t.Fatal(err)
	}
	if r, err := FlowActivationResult(f.ctx, f.Pool, f.tenant, id); err != nil || r.Done {
		f.t.Fatal(r, err)
	}
	if ran, err := f.RunOnceTenant(f.ctx, f.tenant); !ran || err != nil {
		f.t.Fatal(ran, err)
	}
	r, err := FlowActivationResult(f.ctx, f.Pool, f.tenant, id)
	if err != nil || !r.Done {
		f.t.Fatal(r, err)
	}
	return r
}

func (f fixture) revision() int {
	f.t.Helper()
	return f.count("select revision from sc_catalog.revisions where tenant_id=$1")
}

func (f fixture) twoFlowVersions() {
	f.t.Helper()
	f.flowFiles(map[string]string{"flows/X.flow": flowFile("one", "")})
	f.flowFiles(map[string]string{"flows/X.flow": flowFile("two", "")})
}

func TestFlowActivationJobRefused(t *testing.T) {
	f := setup(t)
	f.twoFlowVersions()
	before := f.revision()
	r := f.runFlowJob("X", 1)
	if r.Outcome != FlowRefused || r.Report.Supported || len(r.Report.Reasons) != 3 {
		t.Fatal(r)
	}
	if f.activeVersion("X") != 0 || f.revision() != before {
		t.Fatal("a refused activation changed the flow or the revision")
	}
}

func TestFlowActivationJobActivates(t *testing.T) {
	f := setup(t)
	f.twoFlowVersions()
	registerFlowUpdate(t)
	before := f.revision()
	r := f.runFlowJob("x", 2)
	if r.Outcome != FlowActivated || !r.Report.Supported || r.Report.Reasons == nil || len(r.Report.Reasons) != 0 {
		t.Fatal(r)
	}
	if f.activeVersion("X") != 2 || f.revision() != before+1 {
		t.Fatal(f.activeVersion("X"), f.revision(), before)
	}
}

func TestFlowActivationJobDeactivates(t *testing.T) {
	f := setup(t)
	f.twoFlowVersions()
	if _, err := f.Pool.Exec(f.ctx, "update sc_catalog.flow_definitions set active_version=1 where tenant_id=$1 and api_name='X'", f.tenant); err != nil {
		t.Fatal(err)
	}
	before := f.revision()
	if r := f.runFlowJob("X", 0); r.Outcome != FlowDeactivated {
		t.Fatal(r)
	}
	if f.activeVersion("X") != 0 || f.revision() != before+1 {
		t.Fatal(f.activeVersion("X"), f.revision(), before)
	}
}

func TestFlowActivationJobNotFound(t *testing.T) {
	f := setup(t)
	f.twoFlowVersions()
	before := f.revision()
	if r := f.runFlowJob("Nope", 0); r.Outcome != FlowNotFound {
		t.Fatal(r)
	}
	if r := f.runFlowJob("Nope", 1); r.Outcome != FlowNotFound {
		t.Fatal(r)
	}
	if r := f.runFlowJob("X", 9); r.Outcome != FlowVersionNotFound {
		t.Fatal(r)
	}
	if f.activeVersion("X") != 0 || f.revision() != before {
		t.Fatal("a missing flow or version changed something")
	}
}

func TestFlowActivationNotADeploy(t *testing.T) {
	f := setup(t)
	f.twoFlowVersions()
	id, err := SubmitFlowActivation(f.ctx, f.Pool, f.tenant, "fixture", "X", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DeployStatus(f.ctx, f.Pool, f.tenant, id, true); !errors.Is(err, ErrNotFound) {
		t.Fatal("deploy status:", err)
	}
	if _, err = RetrieveStatus(f.ctx, f.Pool, f.tenant, id, false); !errors.Is(err, ErrNotFound) {
		t.Fatal("retrieve status:", err)
	}
	// Leave no pending job behind for another test's worker run.
	if ran, err := f.RunOnceTenant(f.ctx, f.tenant); !ran || err != nil {
		t.Fatal(ran, err)
	}
	if _, err = DeployStatus(f.ctx, f.Pool, f.tenant, id, true); !errors.Is(err, ErrNotFound) {
		t.Fatal("deploy status after the run:", err)
	}
}

// A deploy's or a retrieve's id is no flow activation.
func TestFlowActivationResultKindFilter(t *testing.T) {
	f := setup(t)
	// The jobs are never run; remove them so no other test's worker run finds them.
	t.Cleanup(func() {
		f.Pool.Exec(context.Background(), "delete from sc_setup.metadata_jobs where tenant_id=$1", f.tenant)
	})
	deploy, err := StartDeploy(f.ctx, f.Pool, f.tenant, "fixture", objectZip(t), mdapi.DeployOptions{})
	if err != nil {
		t.Fatal(err)
	}
	retrieve, err := StartRetrieve(f.ctx, f.Pool, f.tenant, "fixture", mdapi.RetrieveRequest{Unpackaged: mdapi.Package{Version: "66.0"}})
	if err != nil {
		t.Fatal(err)
	}
	for kind, id := range map[string]string{"deploy": deploy, "retrieve": retrieve} {
		if _, err = FlowActivationResult(f.ctx, f.Pool, f.tenant, id); !errors.Is(err, ErrNotFound) {
			t.Fatal(kind, err)
		}
	}
}

// One tenant's job is invisible to another tenant and never run for it.
func TestFlowActivationTenantIsolation(t *testing.T) {
	a, b := setup(t), setup(t)
	a.twoFlowVersions()
	id, err := SubmitFlowActivation(a.ctx, a.Pool, a.tenant, "fixture", "X", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = FlowActivationResult(b.ctx, b.Pool, b.tenant, id); !errors.Is(err, ErrNotFound) {
		t.Fatal("other tenant:", err)
	}
	if _, err = a.Pool.Exec(a.ctx, "update sc_catalog.flow_definitions set active_version=1 where tenant_id=$1 and api_name='X'", a.tenant); err != nil {
		t.Fatal(err)
	}
	if ran, err := b.RunOnceTenant(b.ctx, b.tenant); ran || err != nil {
		t.Fatal(ran, err)
	}
	if r, err := FlowActivationResult(a.ctx, a.Pool, a.tenant, id); err != nil || r.Done {
		t.Fatal("after the other tenant's run:", r, err)
	}
	if a.activeVersion("X") != 1 {
		t.Fatal("the other tenant's run changed the flow")
	}
	if ran, err := a.RunOnceTenant(a.ctx, a.tenant); !ran || err != nil {
		t.Fatal(ran, err)
	}
	if r, err := FlowActivationResult(a.ctx, a.Pool, a.tenant, id); err != nil || r.Outcome != FlowDeactivated || a.activeVersion("X") != 0 {
		t.Fatal(r, err, a.activeVersion("X"))
	}
}

// A job left InProgress by a stopped worker fails at the next start.
func TestFlowActivationInterrupted(t *testing.T) {
	f := setup(t)
	f.twoFlowVersions()
	id, err := SubmitFlowActivation(f.ctx, f.Pool, f.tenant, "fixture", "X", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Pool.Exec(f.ctx, "update sc_setup.metadata_jobs set status='InProgress' where tenant_id=$1 and id=$2", f.tenant, id); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(f.ctx, 2*time.Second)
	defer cancel()
	if err := f.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	r, err := FlowActivationResult(f.ctx, f.Pool, f.tenant, id)
	if err != nil || !r.Done || r.Outcome != FlowFailed {
		t.Fatal(r, err)
	}
	if f.activeVersion("X") != 0 {
		t.Fatal("an interrupted activation changed the flow")
	}
}

// TestFlowActivationNegativeVersion: a negative version is no version: it is
// refused before a job is queued, and a stored job with one deactivates
// nothing.
func TestFlowActivationNegativeVersion(t *testing.T) {
	f := setup(t)
	f.twoFlowVersions()
	if _, err := f.Pool.Exec(f.ctx, "update sc_catalog.flow_definitions set active_version=1 where tenant_id=$1 and api_name='X'", f.tenant); err != nil {
		t.Fatal(err)
	}
	jobs := "select count(*) from sc_setup.metadata_jobs where tenant_id=$1 and kind='flow-activation'"
	if _, err := SubmitFlowActivation(f.ctx, f.Pool, f.tenant, "fixture", "X", -1); !errors.Is(err, flow.ErrNoSuchVersion) || f.count(jobs) != 0 {
		t.Fatal(err, f.count(jobs))
	}
	if _, err := f.Pool.Exec(f.ctx, `insert into sc_setup.metadata_jobs(id,tenant_id,kind,created_by,status,options) values('0Afneg',$1,'flow-activation','fixture','Pending','{"apiName":"X","version":-1}')`, f.tenant); err != nil {
		t.Fatal(err)
	}
	if ran, err := f.RunOnceTenant(f.ctx, f.tenant); !ran || err != nil {
		t.Fatal(ran, err)
	}
	if r, err := FlowActivationResult(f.ctx, f.Pool, f.tenant, "0Afneg"); err != nil || r.Outcome != FlowVersionNotFound {
		t.Fatal(r, err)
	}
	if f.activeVersion("X") != 1 {
		t.Fatal("a negative version deactivated the flow")
	}
}

func registerFlowUpdate(t *testing.T) {
	flow.Register("start")
	t.Cleanup(func() { flow.Unregister("start") })
	flow.Register("recordUpdates")
	flow.RegisterType("AutoLaunchedFlow", "")
	t.Cleanup(func() {
		flow.Unregister("recordUpdates")
		flow.UnregisterType("AutoLaunchedFlow", "")
	})
}

func TestDeployActiveFlowMissingField(t *testing.T) {
	registerFlowUpdate(t)
	f := setup(t)
	content := strings.Replace(flowFile("one", "Active"), "Description", "NoSuch__c", 1)
	r := f.flowFiles(map[string]string{"flows/X.flow": content})
	if w := problems(messages(r, "Flow", "X"), "Warning"); len(w) != 1 || !strings.Contains(w[0], "Account.NoSuch__c") {
		t.Fatal(w)
	}
	if f.versions("X") != "1:one" || f.activeVersion("X") != 0 {
		t.Fatal(f.versions("X"), f.activeVersion("X"))
	}
}
