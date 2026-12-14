package metadeploy

import (
	"context"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
)

func panicking(context.Context, *Snapshot, mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	panic("hostile input")
}

func TestPanickingValidatorFailsOnlyItsJob(t *testing.T) {
	f := setup(t)
	restore := SwapApplier("CustomObject", validator(panicking))
	defer restore()
	id, e := StartDeploy(f.ctx, f.Pool, f.tenant, "fixture", objectZip(t), mdapi.DeployOptions{})
	if e != nil {
		t.Fatal(e)
	}
	ran, e := f.RunOnceDeploy(f.ctx)
	if !ran || e != nil {
		t.Fatal("a panic must not stop the worker", ran, e)
	}
	r, e := DeployStatus(f.ctx, f.Pool, f.tenant, id, true)
	if e != nil || r.Status != "Failed" || !r.Done || !strings.Contains(r.ErrorMessage, "internal error") {
		t.Fatal(r.Status, r.ErrorMessage, e)
	}
	restore()
	if r := f.deploy(objectZip(t), mdapi.DeployOptions{}); !r.Success {
		t.Fatal("the next job must run", r.ErrorMessage, r.Details)
	}
}
