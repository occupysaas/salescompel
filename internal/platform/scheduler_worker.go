package platform

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/flow/schedule"
	"salescompel/internal/metadata"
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

// The worker runs callout graphs only through Segments.
var _ schedule.Segmented = schedulerRecords{}

func (r schedulerRecords) Within(ctx context.Context, tenant, user string, fn func(*records.Tx) error) error {
	return r.store.within(ctx, Principal{Tenant: tenant, User: user}, func(s *Store, p Principal) error { return fn(s.recordTx(p)) })
}

// Segments runs one interview of a callout graph for the schedule worker
// (schedule.Segmented) in the store's segment driver: renew runs before each
// callout, current checks the graph after it.
func (r schedulerRecords) Segments(ctx context.Context, tenant, user string,
	renew func(ctx context.Context, tx pgx.Tx, timeout time.Duration) error,
	current func(ctx context.Context, tx pgx.Tx, catalog *metadata.Snapshot) error,
	work func(ctx context.Context, rtx *records.Tx, tx pgx.Tx) error,
	finish func(ctx context.Context, rtx *records.Tx, tx pgx.Tx, err error) error) error {
	return r.store.calloutDriver(ctx, Principal{Tenant: tenant, User: user}, "scheduled flow", renew, current,
		func(ctx context.Context, _ Principal, rtx *records.Tx, tx pgx.Tx) error { return work(ctx, rtx, tx) }, finish)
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
