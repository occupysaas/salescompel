package metadata_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
	"strings"
	"testing"
)

func deployZip(t *testing.T, files map[string]string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for path, data := range files {
		w, e := z.Create(path)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write([]byte(data)); e != nil {
			t.Fatal(e)
		}
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}

func field(name string) string {
	return "<fields><fullName>" + name + "</fullName><label>" + name + "</label><type>Text</type><length>80</length></fields>"
}

const probeObject = "<CustomObject><label>Probe</label><pluralLabel>Probes</pluralLabel>"

func TestDeployMultiComponentOneOwnerTx(t *testing.T) {
	p := catalogPool(t)
	ctx := context.Background()
	tenant := "multiop"
	seed(t, p, tenant)
	revision := func() (n int) {
		if e := p.QueryRow(ctx, "SELECT revision FROM sc_catalog.revisions WHERE tenant_id=$1", tenant).Scan(&n); e != nil {
			t.Fatal(e)
		}
		return
	}
	before := revision()
	calls := 0
	metadata.SetOwnerHookForTest(func() { calls++ })
	defer metadata.SetOwnerHookForTest(nil)
	z := deployZip(t, map[string]string{
		"package.xml":             "<Package><types><members>Multi__c</members><name>CustomObject</name></types><types><members>Multi__c.A__c</members><members>Multi__c.B__c</members><members>Multi__c.C__c</members><name>CustomField</name></types><types><members>Multi__c.R</members><name>RecordType</name></types></Package>",
		"objects/Multi__c.object": strings.Replace(probeObject, "Probe", "Multi", 2) + field("A__c") + field("B__c") + field("C__c") + "<recordTypes><fullName>R</fullName><label>R</label><active>true</active></recordTypes></CustomObject>",
	})
	id, e := metadeploy.StartDeploy(ctx, p, tenant, "fixture", z, mdapi.DeployOptions{})
	if e != nil {
		t.Fatal(e)
	}
	if ran, e := (&metadeploy.Engine{Pool: p}).RunOnce(ctx); !ran || e != nil {
		t.Fatal(ran, e)
	}
	r, e := metadeploy.DeployStatus(ctx, p, tenant, id, true)
	if e != nil || !r.Success || *r.NumberComponentsDeployed != 5 {
		t.Fatal(r.ErrorMessage, r.Details, e)
	}
	if calls != 1 || revision() != before+1 {
		t.Fatal("owner transactions", calls, "revision", before, "->", revision())
	}
}

func TestDeployLateStepFailureRollsBackEarlierSteps(t *testing.T) {
	p := catalogPool(t)
	ctx := context.Background()
	tenant := "latefail"
	seed(t, p, tenant)
	// Layouts are not applied by the engine; this test applier succeeds in
	// validation and fails at apply time, after the object, fields and record type.
	metadeploy.RegisterApplier("Layout", failingLayout{})
	defer metadeploy.RegisterApplier("Layout", nil)
	state := func() (out [3]int) {
		e := p.QueryRow(ctx, `SELECT revision,(SELECT count(*) FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Late__c'),(SELECT count(*) FROM sc_setup.record_types WHERE tenant_id=$1 AND sobject_type='Late__c') FROM sc_catalog.revisions WHERE tenant_id=$1`, tenant).Scan(&out[0], &out[1], &out[2])
		if e != nil {
			t.Fatal(e)
		}
		return
	}
	before := state()
	z := deployZip(t, map[string]string{
		"package.xml":              "<Package><types><members>*</members><name>CustomObject</name></types><types><members>*</members><name>Layout</name></types></Package>",
		"objects/Late__c.object":   strings.Replace(probeObject, "Probe", "Late", 2) + field("A__c") + "<recordTypes><fullName>R</fullName><label>R</label></recordTypes></CustomObject>",
		"layouts/Late__c-L.layout": "<Layout/>",
	})
	id, e := metadeploy.StartDeploy(ctx, p, tenant, "fixture", z, mdapi.DeployOptions{})
	if e != nil {
		t.Fatal(e)
	}
	if ran, e := (&metadeploy.Engine{Pool: p}).RunOnce(ctx); !ran || e != nil {
		t.Fatal(ran, e)
	}
	r, e := metadeploy.DeployStatus(ctx, p, tenant, id, true)
	if e != nil || r.Status != "Failed" || !strings.Contains(r.ErrorMessage, "injected apply failure") {
		t.Fatal(r.Status, r.ErrorMessage, e)
	}
	if after := state(); after != before {
		t.Fatal("earlier steps survived", before, after)
	}
}

type failingLayout struct{}

func (failingLayout) Validate(context.Context, *metadeploy.Snapshot, mdapi.Component) ([]mdapi.DeployMessage, *metadeploy.Step) {
	return nil, &metadeploy.Step{Apply: func(context.Context, pgx.Tx) (bool, bool, error) {
		return false, false, errors.New("injected apply failure")
	}}
}
