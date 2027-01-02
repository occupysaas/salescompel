package platform

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"

	"salescompel/internal/callout"
	"salescompel/internal/outbound"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// OpenOutboundWorker opens a separate records pool for n workers that send the
// outbound messages (Plan 98). Each worker borrows at most one connection at a
// time, and none while it waits for an endpoint. client is the process's one
// callout client, whose address rule and limits hold for the messages too
// (D98-01).
func OpenOutboundWorker(ctx context.Context, recordsURL string, n int, client *callout.Client) (*Store, error) {
	if recordsURL == "" {
		return nil, errors.New("DATABASE_URL required")
	}
	if n < 1 || n > math.MaxInt32 {
		return nil, fmt.Errorf("invalid outbound worker count: %d", n)
	}
	if client == nil {
		return nil, errors.New("outbound workers need the callout client")
	}
	pool, err := checkedPoolSized(ctx, recordsURL, "salescompel_records", int32(n))
	if err != nil {
		return nil, err
	}
	s := &Store{sidePool: new(sidePool), pool: pool, perms: &policy.Cache{}}
	s.SetCalloutClient(client)
	return s, nil
}

// outboundRecords reads a message's records as its "User to send as", with the
// access that a request of that user has.
type outboundRecords struct{ store *Store }

func (r outboundRecords) Within(ctx context.Context, tenant, user string, fn func(*records.Tx) error) error {
	return r.store.within(ctx, Principal{Tenant: tenant, User: user}, func(s *Store, p Principal) error { return fn(s.recordTx(p)) })
}

// outboundWorker is worker i. publicURL is the server's own, which the messages
// name (D98-16).
func (s *Store) outboundWorker(i int, publicURL string) *outbound.Worker {
	return &outbound.Worker{Pool: s.pool, Records: outboundRecords{s}, Client: s.callouts.Client, OrgID: orgID, PublicURL: publicURL, Name: fmt.Sprintf("outbound-%d", i)}
}

// RunOutboundWorkers runs n workers until ctx ends.
func (s *Store) RunOutboundWorkers(ctx context.Context, n int, publicURL string) error {
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { s.outboundWorker(i, publicURL).Run(ctx) })
	}
	wg.Wait()
	return nil
}
