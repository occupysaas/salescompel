package run

// Tests of the callout errors that stop more than one interview: a changed
// catalog stops every interview of the runner, and an error that is not the
// flow's fault ends the run (Plan 105, Task 24). Database and a TLS listener
// on 127.0.0.1 (extsvc_fixture_test.go).

import (
	"errors"
	"testing"

	"salescompel/internal/callout"
	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/records"
)

// TestCatalogChangedStopsTheRun: the catalog changes during the first of two
// interviews' callouts. Both fail without their fault connector, and the
// second never calls out.
func TestCatalogChangedStopsTheRun(t *testing.T) {
	f := newCalloutFixture(t)
	f.setChanged(true)
	rs, err := f.runAll(f.ctx, f.compile(t, faultFlow("Pets.getPet", "ok", "Caught")), []input{{}, {}}, nil)
	check(t, err)
	for j, r := range rs {
		if !hasCode(r, "CALLOUT_CATALOG_CHANGED") || r.Errors[0].Message != records.ErrCatalogChanged.Error() {
			t.Errorf("interview %d: %+v", j, r)
		}
	}
	if n := len(f.requests()); n != 1 {
		t.Errorf("the listener saw %d requests, want 1", n)
	}
}

// TestCalloutRunErrorsEndTheRun: an error of the driver, not of the callout,
// ends the run: no fault code, no fault connector.
func TestCalloutRunErrorsEndTheRun(t *testing.T) {
	f := newCalloutFixture(t)
	g := f.compile(t, faultFlow("Pets.getPet", "ok", "Caught"))

	t.Run("reload error", func(t *testing.T) {
		bad := errors.New("reload failed")
		f.setReloadErr(bad)
		defer f.setReloadErr(nil)
		rs, err := f.runAll(f.ctx, g, []input{{}}, nil)
		if !errors.Is(err, bad) {
			t.Fatalf("run error %v, want the reload's", err)
		}
		if rs[0].OK || len(rs[0].Errors) != 0 {
			t.Fatalf("the interview ended as %+v", rs[0])
		}
		if !f.slotFree(t) {
			t.Error("the in-flight slot was not released")
		}
	})
}

// TestJoinedCalloutErrorEndsTheRun: a callout error joined with a failure to
// begin the next segment ends the run; only a bare *callout.Error is a fault
// a fault connector can catch.
func TestJoinedCalloutErrorEndsTheRun(t *testing.T) {
	t.Parallel()
	n := &flow.Node{Name: "Call", Fault: "Caught"}
	failed := &callout.Error{Credential: "Svc", Method: "GET", Kind: callout.KindTransport}

	lost := errors.New("segment lost")
	i := &interview{values: map[string]value.Value{}}
	r := &runner{ctx: t.Context(), g: &flow.Graph{}}
	if r.calloutFault(group{n, []*interview{i}}, i, errors.Join(failed, lost)) || !errors.Is(r.err, lost) || i.done() || i.next != "" {
		t.Fatalf("joined: err %v, interview %+v, next %q", r.err, i.result, i.next)
	}

	i = &interview{values: map[string]value.Value{}}
	r = &runner{ctx: t.Context(), g: &flow.Graph{}}
	if !r.calloutFault(group{n, []*interview{i}}, i, failed) || r.err != nil || i.next != "Caught" {
		t.Fatalf("bare: err %v, interview %+v, next %q", r.err, i.result, i.next)
	}
}
