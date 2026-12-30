package metadeploy

import (
	"fmt"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
)

func screenFile(label string) string {
	return strings.Replace(flowFile(label, "Draft"), "AutoLaunchedFlow", "Flow", 1)
}

// runs saves a screen flow run of version n of flow X for each status.
func (f fixture) runs(n int, statuses ...string) {
	f.t.Helper()
	for i, status := range statuses {
		tag, err := f.Pool.Exec(f.ctx, `INSERT INTO sc_flow.interviews(tenant_id,id,definition_id,version_id,user_id,status,request_id,created_at,updated_at)
 SELECT v.tenant_id,$3::text,v.definition_id,v.id,'005000000000001AAA',$4,$3::text,now(),now()
 FROM sc_catalog.flow_versions v JOIN sc_catalog.flow_definitions d ON (d.tenant_id,d.id)=(v.tenant_id,v.definition_id)
 WHERE v.tenant_id=$1 AND d.api_name='X' AND v.version_number=$2`, f.tenant, n, fmt.Sprintf("run%d-%d", n, i), status)
		if err != nil || tag.RowsAffected() != 1 {
			f.t.Fatal(tag, err)
		}
	}
}

func (f fixture) endRuns() {
	f.t.Helper()
	if _, err := f.Pool.Exec(f.ctx, "DELETE FROM sc_flow.interviews WHERE tenant_id=$1", f.tenant); err != nil {
		f.t.Fatal(err)
	}
}

// Plan 66, G12: neither a delete nor a replace may strand a saved run.
func TestDeployKeepsVersionsWithSavedRuns(t *testing.T) {
	f := setup(t)
	f.flowFiles(map[string]string{"flows/X-1.flow": screenFile("1"), "flows/X-2.flow": screenFile("2")})
	f.runs(1, "finished", "failed", "paused")
	f.runs(2, "running", "paused")
	one := "Version 1 of flow X has 1 screen flow run that hasn't finished and can't be "
	f.refusedFlow(destroys(member("Flow", "X-1")), map[string]string{"X-1": one + "deleted."})
	f.refusedFlow(destroys(member("Flow", "X-2")), map[string]string{"X-2": "Version 2 of flow X has 2 screen flow runs that haven't finished and can't be deleted."})
	f.refusedFlow(destroys(member("Flow", "X")), map[string]string{"X": "Flow X has 3 screen flow runs that haven't finished and can't be deleted."})
	replace := map[string]string{"package.xml": manifestOf("Flow"), "flows/X-1.flow": screenFile("new")}
	f.refusedFlow(replace, map[string]string{"X-1": one + "replaced."})
	// The same bytes and a new version leave the runs' versions alone.
	f.flowFiles(map[string]string{"flows/X-1.flow": screenFile("1"), "flows/X-3.flow": screenFile("3")})
	if got := f.versions("X"); got != "1:1 2:2 3:3" {
		t.Fatal(got)
	}
	f.endRuns()
	f.flowFiles(map[string]string{"flows/X-1.flow": screenFile("new")})
	if r := f.destroyFlows(map[string]string{}, "Flow", "X"); !r.Success || f.versions("X") != "" {
		t.Fatalf("X: %+v", r.Details)
	}
}

// A run starts after the deploy was validated: the apply step refuses too.
func TestDeploySavedRunsAfterValidation(t *testing.T) {
	f := setup(t)
	f.flowFiles(map[string]string{"flows/X-1.flow": screenFile("1"), "flows/X-2.flow": screenFile("2")})
	for verb, files := range map[string]map[string]string{
		"deleted":  destroys(member("Flow", "X-2")),
		"replaced": {"package.xml": manifestOf("Flow"), "flows/X-2.flow": screenFile("new")},
	} {
		a, err := mdapi.ReadZip(archive(t, files), mdapi.DefaultLimits)
		if err != nil {
			t.Fatal(err)
		}
		cs, _, _ := Components(a)
		r := mdapi.DeployResult{Details: details(), NumberComponentErrors: new(int)}
		j := job{tenant: f.tenant, user: "fixture"}
		ops, err := f.Engine.validate(f.ctx, j, a, cs, r.Details)
		if err != nil || len(ops) != 1 || len(r.Details.ComponentFailures) != 0 {
			t.Fatal(ops, r.Details, err)
		}
		f.runs(2, "paused")
		want := "Version 2 of flow X has 1 screen flow run that hasn't finished and can't be " + verb + "."
		if err := f.Engine.apply(f.ctx, j, ops, &r); err == nil || err.Error() != want {
			t.Fatal(verb, err)
		}
		if f.versions("X") != "1:1 2:2" {
			t.Fatal(f.versions("X"))
		}
		f.endRuns()
	}
}
