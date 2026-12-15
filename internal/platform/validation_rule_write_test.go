package platform

import (
	"context"
	"testing"
	"time"

	"salescompel/internal/metadeploy"
)

// startRuleWorker runs the tenant's metadata jobs until the test ends, the way
// the metadata worker does under serve. It never claims another tenant's job.
func startRuleWorker(t *testing.T, s *Store, tenant string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	e := &metadeploy.Engine{Pool: s.pool}
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			ran, err := e.RunOnceTenant(ctx, tenant)
			if err != nil && ctx.Err() == nil {
				t.Error(err)
				return
			}
			if !ran {
				select {
				case <-ctx.Done():
				case <-time.After(20 * time.Millisecond):
				}
			}
		}
	}()
	t.Cleanup(func() { cancel(); <-done })
}

// The Setup page's writes work on the runtime login, which can't take the
// owner role (#136).
func TestRulesAPIRuntimeWrites(t *testing.T) {
	f := newReadFixture(t)
	urls := limitedURLs(t)
	runtime, e := OpenRuntime(context.Background(), StoreConfig{urls[0], urls[1]})
	if e != nil {
		t.Fatal(e)
	}
	defer runtime.Close()
	f.h = NewHandler(runtime, "")
	startRuleWorker(t, f.s, f.tenant)
	created := ruleRequest(t, f, "POST", "", ruleBody, 201).(map[string]any)
	if created["fullName"] != "Account.Verify" || created["modifiedBy"] != f.user {
		t.Fatal(created)
	}
	ruleRequest(t, f, "PATCH", "/Account.Verify", `{"name":"Renamed","active":true}`, 200)
	ruleRequest(t, f, "GET", "/Account.Verify", "", 404)
	if out := ruleRequest(t, f, "GET", "/Account.Renamed", "", 200).(map[string]any); out["active"] != true || out["errorMessage"] != "raw <message>" {
		t.Fatal(out)
	}
	ruleRequest(t, f, "DELETE", "/Account.Renamed", "", 204)
	ruleRequest(t, f, "GET", "/Account.Renamed", "", 404)
}

// Without a metadata worker the write gives up with a 503 and says why.
func TestRulesAPIWriteWithoutWorker(t *testing.T) {
	f := newReadFixture(t)
	ruleDeployWait = 300 * time.Millisecond
	t.Cleanup(func() { ruleDeployWait = 30 * time.Second })
	code, out := f.do("POST", rulesPath, ruleBody, false)
	wantFailure(t, "POST", code, out, 503, "SERVER_UNAVAILABLE")
}
