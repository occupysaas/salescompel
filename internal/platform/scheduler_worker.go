package platform

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"

	"salescompel/internal/flow/schedule"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// OpenSchedulerWorker opens a separate records pool and an identity pool,
// whose logins must differ as in OpenRuntime (Plan 105 D105-11). Each worker
// borrows at most one records connection at a time, including its record
// transaction, and loads at most one callout at a time from the identity
// pool. The store opens a credential's secrets only with the keys given by
// SetCredentialKeys; without them no secret is opened, and a callout whose
// credential holds secrets fails with credkeys.ErrNoKey.
func OpenSchedulerWorker(ctx context.Context, recordsURL, identityURL string, n int) (*Store, error) {
	if recordsURL == "" {
		return nil, errors.New("DATABASE_URL required")
	}
	if identityURL == "" {
		return nil, errors.New("AUTH_DATABASE_URL required")
	}
	if n < 1 || n > math.MaxInt32 {
		return nil, fmt.Errorf("invalid scheduler worker count: %d", n)
	}
	pool, err := checkedPoolSized(ctx, recordsURL, "salescompel_records", int32(n))
	if err != nil {
		return nil, err
	}
	auth, err := openIdentity(ctx, pool, identityURL, int32(n))
	if err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{sidePool: new(sidePool), pool: pool, auth: auth, perms: &policy.Cache{}}, nil
}

type schedulerRecords struct{ store *Store }

func (r schedulerRecords) Within(ctx context.Context, tenant, user string, fn func(*records.Tx) error) error {
	return r.store.within(ctx, Principal{Tenant: tenant, User: user}, func(s *Store, p Principal) error { return fn(s.recordTx(p)) })
}

func (s *Store) schedulerWorker(i int) *schedule.Worker {
	return &schedule.Worker{Pool: s.pool, Records: schedulerRecords{s}, Name: fmt.Sprintf("scheduler-%d", i), ErrorMail: s.errorMail()}
}

func (s *Store) RunSchedulerWorkers(ctx context.Context, n int) error {
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { s.schedulerWorker(i).Run(ctx) })
	}
	wg.Wait()
	return nil
}
