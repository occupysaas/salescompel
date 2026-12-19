package platform

import (
	"context"
	"errors"

	"salescompel/internal/bulk"
	"salescompel/internal/files"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// OpenBulkWorker opens the records login alone, with serve's checks, as the
// pool of n Bulk API workers: serve's workers and bulk worker both use it. The pool is
// raised to bulk.PoolConns(n) connections when the URL allows fewer.
func OpenBulkWorker(ctx context.Context, recordsURL string, n int) (*Store, error) {
	if recordsURL == "" {
		return nil, errors.New("DATABASE_URL required")
	}
	r, e := checkedPoolSized(ctx, recordsURL, "salescompel_records", bulk.PoolConns(n))
	if e != nil {
		return nil, e
	}
	// File bodies: a standalone worker needs a store; under serve the request
	// pool's store stays, so downloads never borrow worker connections.
	records.SetBlobStoreIfUnset(files.NewPostgres(r))
	return &Store{sidePool: new(sidePool), pool: r, passwordWork: make(chan struct{}, 4), perms: &policy.Cache{}}, nil
}

// RunBulkWorkers runs n Bulk API workers on the records pool until ctx
// ends (bulk.RunPool).
func (s *Store) RunBulkWorkers(ctx context.Context, n int) error {
	return bulk.RunPool(ctx, s.Bulk(), n)
}
