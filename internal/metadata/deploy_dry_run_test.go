package metadata_test

import (
	"archive/zip"
	"bytes"
	"context"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
	"testing"
)

func TestDeployCheckOnlyOwnerTx(t *testing.T) {
	p := catalogPool(t)
	ctx := context.Background()
	tenant := "dryrun"
	seed(t, p, tenant)
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for path, data := range map[string]string{"package.xml": "<Package><types><members>Probe__c</members><name>CustomObject</name></types></Package>", "objects/Probe__c.object": "<CustomObject><label>Probe</label><pluralLabel>Probes</pluralLabel></CustomObject>"} {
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
	state := func() (out [3]int) {
		e := p.QueryRow(ctx, `SELECT revision,(SELECT count(*) FROM information_schema.tables WHERE table_schema='sc_records'),(SELECT count(*) FROM information_schema.columns WHERE table_schema='sc_records') FROM sc_catalog.revisions WHERE tenant_id=$1`, tenant).Scan(&out[0], &out[1], &out[2])
		if e != nil {
			t.Fatal(e)
		}
		return
	}
	before := state()
	calls := 0
	metadata.SetOwnerHookForTest(func() { calls++ })
	defer metadata.SetOwnerHookForTest(nil)
	for _, dry := range []bool{true, false} {
		id, e := metadeploy.StartDeploy(ctx, p, tenant, "fixture", b.Bytes(), mdapi.DeployOptions{CheckOnly: dry})
		if e != nil {
			t.Fatal(e)
		}
		ran, e := (&metadeploy.Engine{Pool: p}).RunOnce(ctx)
		if !ran || e != nil {
			t.Fatal(ran, e)
		}
		r, e := metadeploy.DeployStatus(ctx, p, tenant, id, true)
		if e != nil || !r.Success {
			t.Fatal(r, e)
		}
		if dry && (calls != 0 || state() != before) {
			t.Fatal(calls, state(), before)
		}
	}
	if calls != 1 || state()[0] != before[0]+1 {
		t.Fatal(calls, state(), before)
	}
}
