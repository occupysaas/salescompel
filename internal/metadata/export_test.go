package metadata

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// RollupsIndexed exposes, to this package's external tests, whether s
// answers RollupsOver from the index LoadSnapshot builds.
func RollupsIndexed(s Snapshot) bool { return s.rollupsIndexed }

// IndexRollups exposes indexRollups to this package's external tests.
func IndexRollups(s *Snapshot) { indexRollups(s) }

// WatchExternalServiceSeams wraps fetchDocument and logBuildFailure for this
// package's external tests: fetched and failed hear of each call first, and
// the wrapped seams still run. The returned func restores both. A test that
// calls it must not run in parallel.
func WatchExternalServiceSeams(fetched func(tenant, id string), failed func(tenant, id string, revision int64)) (restore func()) {
	fetch, fail := fetchDocument, logBuildFailure
	fetchDocument = func(ctx context.Context, tx pgx.Tx, tenant, id string, revision, row int64) ([]byte, error) {
		fetched(tenant, id)
		return fetch(ctx, tx, tenant, id, revision, row)
	}
	logBuildFailure = func(tenant, id string, revision int64) {
		failed(tenant, id, revision)
		fail(tenant, id, revision)
	}
	return func() { fetchDocument, logBuildFailure = fetch, fail }
}
