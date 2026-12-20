package metadeploy

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

func processFile(label string) string {
	return strings.Replace(flowFile(label, "Draft"), "AutoLaunchedFlow", "Workflow", 1)
}

const queueWaiting = `INSERT INTO sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,state,pending_slot)
 SELECT v.tenant_id,$3::text,'process',v.definition_id,v.id,'Later.One','a00000000000001AAA','005000000000001AAA',$4,$3::text
 FROM sc_catalog.flow_versions v JOIN sc_catalog.flow_definitions d ON (d.tenant_id,d.id)=(v.tenant_id,v.definition_id)
 WHERE v.tenant_id=$1 AND d.api_name='X' AND v.version_number=$2`

// waits queues an item of version n of flow X for each state.
func (f fixture) waits(n int, states ...string) {
	f.t.Helper()
	for i, state := range states {
		tag, err := f.Pool.Exec(f.ctx, queueWaiting, f.tenant, n, fmt.Sprintf("0SI%d-%d", n, i), state)
		if err != nil || tag.RowsAffected() != 1 {
			f.t.Fatal(tag, err)
		}
	}
}

// refusedFlow deploys files twice, check only and for real, and expects the
// same failures each time and nothing changed.
func (f fixture) refusedFlow(files map[string]string, want map[string]string) {
	f.t.Helper()
	before := f.versions("X")
	for _, check := range []bool{true, false} {
		r := f.deploy(archive(f.t, files), mdapi.DeployOptions{RollbackOnError: true, CheckOnly: check})
		got := map[string]string{}
		for _, m := range r.Details.ComponentFailures {
			got[m.FullName] = m.Problem
		}
		if r.Success || fmt.Sprint(got) != fmt.Sprint(want) {
			f.t.Fatalf("check only %v: success %v, %s %v, want %v", check, r.Success, r.ErrorMessage, got, want)
		}
	}
	if got := f.versions("X"); got != before {
		f.t.Fatalf("versions %q, want %q", got, before)
	}
}

func destroys(types ...mdapi.PackageType) map[string]string {
	p := mdapi.Package{Types: types}
	return map[string]string{"package.xml": manifestOf("Flow"), "destructiveChanges.xml": string(p.Marshal())}
}

func (f fixture) twoProcessVersions() {
	f.t.Helper()
	f.flowFiles(map[string]string{"flows/X-1.flow": processFile("1"), "flows/X-2.flow": processFile("2")})
}

// S10: a process with waiting actions can't be deleted; once they are gone, it can.
func TestDeleteVersionWithWaitingItems(t *testing.T) {
	f := setup(t)
	f.twoProcessVersions()
	f.waits(1, "failed")
	f.waits(2, "pending", "running", "pending", "failed")
	version := "Version 2 of flow X has 3 scheduled actions that haven't run and can't be deleted."
	process := "Flow X has 3 scheduled actions that haven't run and can't be deleted."
	f.refusedFlow(destroys(member("Flow", "X-2")), map[string]string{"X-2": version})
	f.refusedFlow(destroys(member("Flow", "x")), map[string]string{"x": strings.Replace(process, "X", "x", 1)})
	f.refusedFlow(destroys(mdapi.PackageType{Name: "Flow", Members: []string{"X-1", "X"}}), map[string]string{"X": process})
	// Before the deploy's own files too, which would otherwise take the number again.
	pre := destroys(member("Flow", "X-2"))
	pre["destructiveChangesPre.xml"] = pre["destructiveChanges.xml"]
	delete(pre, "destructiveChanges.xml")
	f.refusedFlow(pre, map[string]string{"X-2": version})

	if _, err := f.Pool.Exec(f.ctx, "DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND id IN ('0SI2-1','0SI2-2')", f.tenant); err != nil {
		t.Fatal(err)
	}
	one := "Version 2 of flow X has 1 scheduled action that hasn't run and can't be deleted."
	f.refusedFlow(destroys(member("Flow", "X-2")), map[string]string{"X-2": one})
	// Version 1 has only a failed one.
	if r := f.destroyFlows(map[string]string{}, "Flow", "X-1"); !r.Success || f.versions("X") != "2:2" {
		t.Fatalf("X-1: %+v", r.Details)
	}
	if _, err := f.Pool.Exec(f.ctx, "DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND state='pending'", f.tenant); err != nil {
		t.Fatal(err)
	}
	if r := f.destroyFlows(map[string]string{}, "Flow", "X"); !r.Success || f.versions("X") != "" {
		t.Fatalf("X: %+v", r.Details)
	}
	if n := f.count("SELECT count(*) FROM sc_flow.scheduled_items WHERE tenant_id=$1"); n != 0 {
		t.Fatalf("%d items left", n)
	}
}

// The object's records own the items. Deleting it in the same deploy doesn't
// count as the actions being gone, in either order.
func TestDeleteWaitingProcessWithObject(t *testing.T) {
	f := setup(t)
	object := "<CustomObject><label>Probe</label><pluralLabel>Probes</pluralLabel><nameField><label>Name</label><type>Text</type></nameField><deploymentStatus>Deployed</deploymentStatus><sharingModel>ReadWrite</sharingModel></CustomObject>"
	if r := f.deploy(archive(t, map[string]string{"package.xml": manifestOf("CustomObject"), "objects/Probe__c.object": object}), mdapi.DeployOptions{RollbackOnError: true}); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details.ComponentFailures)
	}
	f.twoProcessVersions()
	f.waits(2, "pending", "pending")
	types := []mdapi.PackageType{member("CustomObject", "Probe__c"), member("Flow", "X")}
	for range 2 {
		f.refusedFlow(destroys(types...), map[string]string{"X": "Flow X has 2 scheduled actions that haven't run and can't be deleted."})
		types[0], types[1] = types[1], types[0]
	}
	if n := f.count("SELECT count(*) FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Probe__c'"); n != 1 {
		t.Fatal("the object is gone")
	}
}

// Review Focus 4: the waiting action would otherwise run other steps.
func TestReplaceVersionWithWaitingItems(t *testing.T) {
	f := setup(t)
	f.twoProcessVersions()
	f.waits(1, "pending", "running", "failed")
	f.waits(2, "failed")
	files := map[string]string{"package.xml": manifestOf("Flow"), "flows/X-1.flow": processFile("new")}
	f.refusedFlow(files, map[string]string{"X-1": "Version 1 of flow X has 2 scheduled actions that haven't run and can't be replaced."})
	// The same bytes replace nothing, a bare name adds a version, and a failed item is no obstacle.
	f.flowFiles(map[string]string{"flows/X-1.flow": processFile("1")})
	f.flowFiles(map[string]string{"flows/X-2.flow": processFile("new 2")})
	f.flowFiles(map[string]string{"flows/X.flow": processFile("3")})
	if got := f.versions("X"); got != "1:1 2:new 2 3:3" {
		t.Fatal(got)
	}
	if _, err := f.Pool.Exec(f.ctx, "DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND state<>'failed'", f.tenant); err != nil {
		t.Fatal(err)
	}
	f.flowFiles(map[string]string{"flows/X-1.flow": processFile("new")})
	if got := f.versions("X"); got != "1:new 2:new 2 3:3" {
		t.Fatal(got)
	}
}

// A refused replacement never becomes the version that a launch is checked against.
func TestWaitingVersionNotProjected(t *testing.T) {
	st := flowState{versions: map[int][]byte{1: []byte("old"), 2: []byte("two")}, waiting: map[int]int{1: 1}}
	if _, _, err := st.versionNumber("X", 1, []byte("new")); err == nil || !strings.HasSuffix(err.Error(), "can't be replaced.") {
		t.Fatal(err)
	}
	for n, content := range map[int]string{1: "old", 2: "new", 3: "new", 0: "new"} {
		if _, _, err := st.versionNumber("X", n, []byte(content)); err != nil {
			t.Errorf("version %d: %v", n, err)
		}
	}
}

// A save queues an action after the deploy was validated. The apply step
// checks again and fails the component with the same message.
func TestDeployWaitingItemsAfterValidation(t *testing.T) {
	for verb, files := range map[string]map[string]string{
		"deleted":  destroys(member("Flow", "X-2")),
		"replaced": {"package.xml": manifestOf("Flow"), "flows/X-2.flow": processFile("new")},
	} {
		t.Run(verb, func(t *testing.T) {
			f := setup(t)
			f.twoProcessVersions()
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
			f.waits(2, "pending")
			want := "Version 2 of flow X has 1 scheduled action that hasn't run and can't be " + verb + "."
			if err := f.Engine.apply(f.ctx, j, ops, &r); err == nil || err.Error() != want {
				t.Fatal(err)
			}
			if fs := r.Details.ComponentFailures; len(fs) != 1 || fs[0].Problem != want || fs[0].FullName != "X-2" || *r.NumberComponentErrors != 1 {
				t.Fatalf("%+v", fs)
			}
			if f.versions("X") != "1:1 2:2" {
				t.Fatal(f.versions("X"))
			}
		})
	}
}

// Every record transaction holds the catalog lock shared. The deletion waits
// for a save that has queued an action but not committed, and then sees it.
func TestDeleteWaitsForQueueingSave(t *testing.T) {
	f := setup(t)
	f.twoProcessVersions()
	done := make(chan error, 1)
	err := pgx.BeginFunc(f.ctx, f.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(f.ctx, "SELECT pg_advisory_xact_lock_shared($1)", records.CatalogLock); err != nil {
			return err
		}
		if _, err := tx.Exec(f.ctx, queueWaiting, f.tenant, 2, "0SIlate", "pending"); err != nil {
			return err
		}
		var pid int
		if err := tx.QueryRow(f.ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
			return err
		}
		go func() {
			done <- metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error { return flow.DeleteVersion(f.ctx, tx, "X", 2) })
		}()
		for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
			var blocked bool
			if err := f.Pool.QueryRow(f.ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))", pid).Scan(&blocked); err != nil || blocked {
				return err
			}
			if time.Now().After(deadline) {
				return errors.New("the deletion didn't wait")
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, flow.ErrWaiting) {
		t.Fatal(err)
	}
}

func TestRetrieveProcessBytes(t *testing.T) {
	f := setup(t)
	// Bytes that a parser would not write back the same.
	first := strings.Replace(processFile("1"), "<status>", "\r\n\t<!-- kept --><processMetadataValues><name>ObjectType</name><value><stringValue>Account</stringValue></value></processMetadataValues>\n<status >", 1)
	second := strings.Replace(processFile("2"), ">Workflow<", ">InvocableProcess<", 1)
	f.flowFiles(map[string]string{"flows/X-1.flow": first, "flows/X-2.flow": second})
	a, r := f.retrieve(mdapi.PackageType{Name: "Flow", Members: []string{"X-1", "X"}})
	if len(r.Messages) != 0 || string(a.Files["flows/X-1.flow"]) != first || string(a.Files["flows/X.flow"]) != second {
		t.Fatalf("%v %q", r.Messages, a.Files)
	}
}
