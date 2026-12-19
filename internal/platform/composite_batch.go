package platform

import (
	"context"
	"errors"
	"salescompel/internal/records"
	"time"

	"github.com/jackc/pgx/v5"
)

// batchHalted is the result of a subrequest that was not run because an
// earlier one failed under haltOnError. spec: Plan 51
func batchHalted() CompositeBatchResult {
	return CompositeBatchResult{StatusCode: 412, Result: []*APIError{{Status: 412, Code: "BATCH_PROCESSING_HALTED", Message: "Batch processing halted"}}}
}

// CompositeBatch runs a Composite Batch request in the caller's tenant scope.
func (s *Store) CompositeBatch(ctx context.Context, p Principal, req CompositeBatchRequest) (CompositeBatchResponse, error) {
	var out CompositeBatchResponse
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		var e error
		out, e = executeBatch(ctx, s, p, req, func(ctx context.Context) (pgx.Tx, error) { return s.begin(ctx) })
		return e
	})
	return out, e
}

// executeBatch runs every subrequest in one request transaction, each inside
// its own savepoint, so a failed subrequest undoes only its own writes. A
// request error is returned before any transaction; a storage failure rolls
// back every subrequest. spec: Plan 51, Decisions 4 to 9
func executeBatch(ctx context.Context, s *Store, p Principal, req CompositeBatchRequest, begin func(context.Context) (pgx.Tx, error)) (CompositeBatchResponse, error) {
	empty := CompositeBatchResponse{}
	if p.Catalog == nil {
		return empty, compositeUnavailable(nil)
	}
	plans, err := planSubrequests(req.BatchRequests, batchLimits)
	if err != nil {
		return empty, err
	}
	tx, err := begin(ctx)
	if err != nil {
		return empty, compositeUnavailable(err)
	}
	closed := false
	defer func() {
		if !closed {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = tx.Rollback(cleanup)
		}
	}()
	st := *s
	st.tx = tx
	out := CompositeBatchResponse{Results: make([]CompositeBatchResult, len(req.BatchRequests))}
	halted := false
	for i, sub := range req.BatchRequests {
		if halted {
			out.Results[i] = batchHalted()
			out.HasErrors = true
			continue
		}
		// Batch has no references: an empty map, and literal plans never read it.
		status, body, api, err := runInSavepoint(records.BeginUnit(ctx), &st, p, sub, plans[i], map[string]any{})
		if err != nil || ctx.Err() != nil {
			return empty, compositeUnavailable(errors.Join(err, ctx.Err()))
		}
		entry := CompositeBatchResult{StatusCode: status, Result: body}
		if api != nil {
			entry.Result = api.List()
		}
		if status >= 400 {
			out.HasErrors = true
			halted = req.HaltOnError
		}
		out.Results[i] = entry
	}
	if ctx.Err() != nil {
		return empty, compositeUnavailable(ctx.Err())
	}
	if err := tx.Commit(ctx); err != nil {
		return empty, compositeUnavailable(err)
	}
	closed = true
	return out, nil
}
