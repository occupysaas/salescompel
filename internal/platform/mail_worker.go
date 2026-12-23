package platform

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"

	"salescompel/internal/mail"
	"salescompel/internal/mail/outbox"
	"salescompel/internal/policy"
)

// OpenMailWorker opens a separate records pool for n workers that send the
// email flows queued, send large single emails, and prepare and send list email. Each worker borrows at
// most one connection at a time.
func OpenMailWorker(ctx context.Context, recordsURL string, n int, m mail.Sender) (*Store, error) {
	if recordsURL == "" {
		return nil, errors.New("DATABASE_URL required")
	}
	if n < 1 || n > math.MaxInt32 {
		return nil, fmt.Errorf("invalid mail worker count: %d", n)
	}
	if m == nil || !m.Enabled() {
		return nil, errors.New("mail workers need email turned on")
	}
	pool, err := checkedPoolSized(ctx, recordsURL, "salescompel_records", int32(n))
	if err != nil {
		return nil, err
	}
	return &Store{sidePool: new(sidePool), pool: pool, perms: &policy.Cache{}, mailer: m}, nil
}

// mailWorker is worker i. It also prepares list email and gives list mail the
// return address of the store's bounce settings (SetBounceBase).
func (s *Store) mailWorker(i int) *outbox.Worker {
	return &outbox.Worker{Pool: s.pool, Sender: s.mailer, Name: fmt.Sprintf("mail-%d", i), Bounces: s.bounces, Prepare: s, Undelivered: s.markUndelivered}
}

// RunMailWorkers runs n workers until ctx ends.
func (s *Store) RunMailWorkers(ctx context.Context, n int) error {
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { s.mailWorker(i).Run(ctx) })
	}
	wg.Wait()
	return nil
}
