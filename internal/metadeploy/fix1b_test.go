package metadeploy

import (
	"context"
	"errors"
	"os"
	"salescompel/internal/mdapi"
	"strings"
	"testing"
	"time"
)

func TestDeployStageNameStoredNotApplied(t *testing.T) {
	f := setup(t)
	before := f.catalog()
	o, _ := before.Object("Opportunity")
	stage, err := before.Field("Opportunity", "StageName")
	if err != nil {
		t.Fatal(err)
	}
	xml := "<CustomObject><fields><fullName>StageName</fullName><type>Picklist</type><valueSet><valueSetDefinition><value><fullName>Zebra Stage</fullName><default>false</default></value></valueSetDefinition></valueSet></fields></CustomObject>"
	r := f.files(map[string]string{"objects/Opportunity.object": xml})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	after, _ := f.catalog().Field("Opportunity", "StageName")
	if len(after.PicklistValues) != len(stage.PicklistValues) {
		t.Fatal("StageName value applied", o.Name)
	}
	if x, ok := f.remainder("CustomObject", "Opportunity"); !ok || !strings.Contains(x, "Zebra Stage") {
		t.Fatal(x, ok)
	}
}

func TestDeployDeleteObjectRemovesRemainders(t *testing.T) {
	f := setup(t)
	const obj = "Gone__c"
	z := "<CustomObject><label>Gone</label><pluralLabel>Gones</pluralLabel><sharingModel>ReadWrite</sharingModel>" + fieldXML("Kept__c", "Text", "<length>80</length>") + "<recordTypes><fullName>R</fullName><label>R</label></recordTypes></CustomObject>"
	if r := f.files(map[string]string{"objects/" + obj + ".object": z}); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	count := func() (n int) {
		if err := f.Pool.QueryRow(f.ctx, "select count(*) from sc_setup.metadata_remainders where tenant_id=$1 and type<>'Layout' and (full_name=$2 or starts_with(full_name,$2||'.'))", f.tenant, obj).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	if count() < 2 {
		t.Fatal("expected object and child remainders", count())
	}
	types := func() (n int) {
		if err := f.Pool.QueryRow(f.ctx, "select count(*) from sc_setup.record_types where tenant_id=$1 and sobject_type=$2", f.tenant, obj).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	if types() != 1 {
		t.Fatal("expected the object's record type", types())
	}
	// Only field and record type text goes with the object.
	if _, err := f.Pool.Exec(f.ctx, "insert into sc_setup.metadata_remainders values($1,'Layout',$2,'<Layout/>')", f.tenant, obj+".Unrelated"); err != nil {
		t.Fatal(err)
	}
	if r := f.files(map[string]string{"destructiveChangesPost.xml": manifest("CustomObject", obj)}); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	if n := count(); n != 0 {
		t.Fatal("remainders left", n)
	}
	if n := types(); n != 0 {
		t.Fatal("record types left", n)
	}
	var kept int
	if err := f.Pool.QueryRow(f.ctx, "select count(*) from sc_setup.metadata_remainders where tenant_id=$1 and type='Layout' and full_name=$2", f.tenant, obj+".Unrelated").Scan(&kept); err != nil || kept != 1 {
		t.Fatal("another type's remainder was deleted", kept, err)
	}
}

func TestRunPicksUpPendingJob(t *testing.T) {
	for _, notify := range []bool{true, false} {
		f := setup(t)
		ctx, cancel := context.WithCancel(f.ctx)
		done := make(chan error, 1)
		go func() { done <- f.Run(ctx) }()
		time.Sleep(400 * time.Millisecond) // listening, and between two polls
		var id string
		if notify {
			var err error
			if id, err = StartDeploy(f.ctx, f.Pool, f.tenant, "fixture", archive(t, map[string]string{}), mdapi.DeployOptions{}); err != nil {
				t.Fatal(err)
			}
		} else {
			id = "0Af000000000000AAA"
			if _, err := f.Pool.Exec(f.ctx, "insert into sc_setup.metadata_jobs(id,tenant_id,kind,created_by,status,options,zip) values($1,$2,'deploy','fixture','Pending','{}',$3)", id, f.tenant, archive(t, map[string]string{})); err != nil {
				t.Fatal(err)
			}
		}
		start := time.Now()
		// The tight limits prove the notify path beats the 1 s poll, but they
		// measure wall-clock time, so they are opt-in (TIMING_TESTS=1). By
		// default the loop only waits for the deploy to finish.
		limit := 30 * time.Second
		if os.Getenv("TIMING_TESTS") == "1" {
			limit = 2 * time.Second
			if notify {
				limit = 700 * time.Millisecond // well under the 1 s poll
			}
		}
		for {
			r, err := DeployStatus(f.ctx, f.Pool, f.tenant, id, false)
			if err != nil {
				t.Fatal(err)
			}
			if r.Status == "Succeeded" {
				break
			}
			if time.Since(start) > limit {
				t.Fatal("notify", notify, "still", r.Status, time.Since(start))
			}
			time.Sleep(20 * time.Millisecond)
		}
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
}

func TestRunOnceRotatesTenants(t *testing.T) {
	a := setup(t)
	b := setup(t)
	if a.tenant >= b.tenant {
		t.Fatal("order", a.tenant, b.tenant)
	}
	b.Engine = a.Engine
	var ids [3]string
	for i, f := range []fixture{a, a, b} {
		id, err := StartDeploy(f.ctx, f.Pool, f.tenant, "fixture", archive(t, map[string]string{}), mdapi.DeployOptions{})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = id
	}
	for i := 0; i < 2; i++ {
		if ran, err := a.RunOnceDeploy(a.ctx); !ran || err != nil {
			t.Fatal(ran, err)
		}
	}
	r, err := DeployStatus(b.ctx, b.Pool, b.tenant, ids[2], false)
	if err != nil || r.Status != "Succeeded" {
		t.Fatal("tenant B starved by A", r.Status, err)
	}
	if ran, err := a.RunOnceDeploy(a.ctx); !ran || err != nil {
		t.Fatal(ran, err)
	}
}
