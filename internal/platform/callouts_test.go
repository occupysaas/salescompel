package platform

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"salescompel/internal/callout"
	"salescompel/internal/credkeys"
)

// TestCalloutsContext: a store without a callout client adds no runtime to
// a request's context; with one, its runtime sends through that client and
// loads credentials through the store (Plan 105 Task 25).
func TestCalloutsContext(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := &Store{}
	if s.callouts != nil || s.withCallouts(ctx) != ctx {
		t.Fatal("a store without a client added a callout runtime")
	}
	c := &callout.Client{}
	s.SetCalloutClient(c)
	if s.callouts == nil || s.callouts.Client != c || s.callouts.Source != callout.Source(calloutSource{s: s}) {
		t.Fatalf("runtime %+v, want the given client and the store's source", s.callouts)
	}
	if s.withCallouts(ctx) == ctx {
		t.Error("a store with a client added no callout runtime")
	}
	s.SetCalloutClient(nil)
	if s.callouts != nil || s.withCallouts(ctx) != ctx {
		t.Error("SetCalloutClient(nil) left a callout runtime")
	}
}

// TestSchedulerWorkerCallouts: a scheduler worker given the keys loads a
// credential's principal and opens its secrets (D105-11).
func TestSchedulerWorkerCallouts(t *testing.T) {
	owner := testStore(t)
	a, _ := principals(t, owner)
	ctx := context.Background()
	urls := limitedURLs(t)
	worker, err := OpenSchedulerWorker(ctx, urls[0], urls[1], 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(worker.Close)
	ring := testCredentialKeys(t)
	worker.SetCredentialKeys(ring)
	marker := "worker-marker-81"
	adminA, _ := seedCallout(t, owner, ring, a.Tenant, marker)
	ld, err := calloutSource{s: worker}.Load(ctx, a.Tenant, adminA, "CallApi")
	if err != nil || ld == nil {
		t.Fatalf("load: %v", err)
	}
	defer ld.Clear()
	if ld.Principal == nil || ld.Principal.ID != callFirstID {
		t.Fatalf("principal %+v, want the first", ld.Principal)
	}
	if len(ld.Secrets) != 2 || !secretHolds(ld, "first-"+marker) || secretHolds(ld, "second-") {
		t.Error("the secrets are not the first principal's")
	}
}

// TestSchedulerWorkerLoginsDiffer: the worker needs an identity login of its
// own, and the identity pool is refused when its login is the records
// login or when the two logins can't be read.
func TestSchedulerWorkerLoginsDiffer(t *testing.T) {
	testStore(t)
	ctx := context.Background()
	urls := limitedURLs(t)
	if s, err := OpenSchedulerWorker(ctx, urls[0], "", 1); s != nil || err == nil || err.Error() != "AUTH_DATABASE_URL required" {
		t.Errorf("empty identity URL: %v %v", s != nil, err)
	}
	if s, err := OpenSchedulerWorker(ctx, urls[0], urls[0], 1); s != nil || err == nil {
		t.Errorf("the records URL as identity URL: %v %v", s != nil, err)
	}
	// The same login on both sides: only the comparison can refuse it, as
	// the pool check refuses a records login for the identity pool.
	same, err := checkedPool(ctx, urls[1], "salescompel_identity")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(same.Close)
	if a, err := openIdentity(ctx, same, urls[1], 1); a != nil || err == nil || err.Error() != "record and identity logins must differ" {
		t.Errorf("same logins: %v %v", a != nil, err)
	}
	// A records login that can't be read is refused, not taken as different.
	closed, err := checkedPool(ctx, urls[0], "salescompel_records")
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	if a, err := openIdentity(ctx, closed, urls[1], 1); a != nil || !errors.Is(err, errLoginsUnread) {
		t.Errorf("unread login: %v %v", a != nil, err)
	}
}

// noLookups counts host lookups and answers none, so no request can leave.
type noLookups struct{ n atomic.Int32 }

func (r *noLookups) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	r.n.Add(1)
	return nil, errors.New("no lookups in this test")
}

// TestSchedulerWorkerWithoutKeys: a worker without keys fails the callout
// before any request, opens no secret, and neither its error nor the log
// holds one (D105-11). It captures the process log, so it doesn't run in
// parallel.
func TestSchedulerWorkerWithoutKeys(t *testing.T) {
	owner := testStore(t)
	a, _ := principals(t, owner)
	ctx := context.Background()
	urls := limitedURLs(t)
	worker, err := OpenSchedulerWorker(ctx, urls[0], urls[1], 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(worker.Close)
	client, err := callout.NewClient(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	lookups := &noLookups{}
	client.Resolver = lookups
	worker.SetCalloutClient(client)
	marker := "keyless-marker-82"
	adminA, _ := seedCallout(t, owner, testCredentialKeys(t), a.Tenant, marker)
	logged := captureLog(t)

	ld, err := worker.callouts.Source.Load(ctx, a.Tenant, adminA, "CallApi")
	if ld != nil || !errors.Is(err, credkeys.ErrNoKey) {
		t.Errorf("load without a key: loaded %v, %v", ld != nil, err)
	}
	if err != nil && strings.Contains(err.Error(), marker) {
		t.Error("a secret is in the load error")
	}
	resp, err := worker.callouts.Do(ctx, callout.Call{Tenant: a.Tenant, User: adminA, Credential: "CallApi", Method: "GET"})
	var ce *callout.Error
	if resp != nil || !errors.As(err, &ce) || ce.Kind != callout.KindConfig {
		t.Errorf("callout without a key: response %v, %v", resp != nil, err)
	}
	resp.Release()
	if err != nil && strings.Contains(err.Error(), marker) {
		t.Error("a secret is in the callout error")
	}
	if n := lookups.n.Load(); n != 0 {
		t.Errorf("%d host lookups, want none", n)
	}
	if strings.Contains(logged.String(), marker) {
		t.Error("a secret is in the log")
	}
}
